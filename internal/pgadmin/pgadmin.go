// Package pgadmin 实现 PostgreSQL 正向授权引擎。
//
// 红线：本包一切变更操作只针对带预设前缀、由本工具创建的对象。
// 所有 DDL/DCL 的标识符经 pq.QuoteIdentifier、字面值经 pq.QuoteLiteral 处理。
package pgadmin

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/lib/pq"
)

var ErrBoundary = errors.New("边界违例：目标对象不在本工具管理范围内（无前缀）")

// logOp 记录一次云端 PG 操作耗时——区分本地慢与云端慢的直接证据。
func logOp(start time.Time, op string, kv ...any) {
	args := append([]any{"op", op, "ms", time.Since(start).Milliseconds()}, kv...)
	slog.Info("pg 操作", args...)
}

var (
	nameRe   = regexp.MustCompile(`^[a-z][a-z0-9_]{1,40}$`)
	labelRe  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,30}$`)
	prefixRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,20}$`)
)

// ConnInfo 一组超管连接参数（即"预设"的运行时形态）。
type ConnInfo struct {
	Host          string
	Port          int
	User          string
	Password      string
	MaintenanceDB string
	SSLMode       string
	SSLRootCert   string
}

var connInfoEscaper = strings.NewReplacer(`'`, `\'`, `\`, `\\`)

// quoteConnInfoValue 按 PostgreSQL keyword=value 连接串语法转义值。
// 它不是 SQL 字面值转义；这里不能用 pq.QuoteLiteral（反斜杠会生成 PostgreSQL E-prefix literal 形式）。
func quoteConnInfoValue(v string) string {
	return "'" + connInfoEscaper.Replace(v) + "'"
}

func (c ConnInfo) dsn(dbname string) string {
	// 注意：该 DSN 含密码，仅供 sql.Open 使用，永不入日志。
	dsn := fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=%s sslmode=%s connect_timeout=10",
		quoteConnInfoValue(c.Host), c.Port, quoteConnInfoValue(c.User), quoteConnInfoValue(c.Password),
		quoteConnInfoValue(dbname), quoteConnInfoValue(c.SSLMode))
	if c.SSLRootCert != "" {
		dsn += " sslrootcert=" + quoteConnInfoValue(c.SSLRootCert)
	}
	return dsn
}

// connect 打开到指定库的连接并 ping。调用方负责 Close。
func connect(ctx context.Context, c ConnInfo, dbname string) (*sql.DB, error) {
	db, err := sql.Open("postgres", c.dsn(dbname))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(2)
	db.SetConnMaxLifetime(2 * time.Minute)
	pctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := db.PingContext(pctx); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// TestConnection 实测连接，返回服务器版本串。
func TestConnection(ctx context.Context, c ConnInfo) (string, error) {
	db, err := connect(ctx, c, c.MaintenanceDB)
	if err != nil {
		return "", err
	}
	defer db.Close()
	var version string
	if err := db.QueryRowContext(ctx, `SHOW server_version`).Scan(&version); err != nil {
		return "", err
	}
	return version, nil
}

// ---- 校验 ----

func ValidateProjectName(name string) error {
	if !nameRe.MatchString(name) {
		return fmt.Errorf("项目名须为小写字母开头的字母/数字/下划线组合，长度 2-41（实际 %q）", name)
	}
	return nil
}

func ValidateLabel(label string) error {
	if !labelRe.MatchString(label) {
		return fmt.Errorf("账号标识须为小写字母开头的字母/数字/下划线组合，最长 31（实际 %q）", label)
	}
	return nil
}

func ValidatePrefix(prefix string) error {
	if !prefixRe.MatchString(prefix) {
		return fmt.Errorf("前缀须为小写字母开头的字母/数字/下划线组合，最长 21（实际 %q）", prefix)
	}
	return nil
}

// requirePrefix 边界校验：任何变更对象必须带前缀。
func requirePrefix(prefix string, idents ...string) error {
	if prefix == "" {
		return fmt.Errorf("%w：空前缀不参与校验", ErrBoundary)
	}
	for _, id := range idents {
		if !strings.HasPrefix(id, prefix) {
			return fmt.Errorf("%w：%q 不以 %q 开头", ErrBoundary, id, prefix)
		}
	}
	return nil
}

// AdminRole / ReadonlyRole / CustomRole 角色命名。
func AdminRole(dbName string) string    { return dbName + "_admin" }
func ReadonlyRole(dbName string) string { return dbName + "_ro" }
func CustomRole(dbName, label string) string {
	return dbName + "_" + label
}

// GenPassword 生成 20 位随机密码（大小写字母+数字，免引号歧义）。
func GenPassword() (string, error) {
	const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	buf := make([]byte, 20)
	rnd := make([]byte, 20)
	if _, err := rand.Read(rnd); err != nil {
		return "", err
	}
	for i := range buf {
		buf[i] = alphabet[int(rnd[i])%len(alphabet)]
	}
	return string(buf), nil
}

// ---- 项目生命周期 ----

// CreateProject 建角色+库+收口授权。失败时尽力逆序回滚。
// superuser 参数用于把 admin 角色成员资格授回超管，使 ALTER DEFAULT PRIVILEGES FOR ROLE 可用。
func CreateProject(ctx context.Context, c ConnInfo, prefix, dbName, adminPass, roPass string) error {
	defer func(t time.Time) { logOp(t, "create_project", "db", dbName) }(time.Now())
	if err := requirePrefix(prefix, dbName); err != nil {
		return err
	}
	admin, ro := AdminRole(dbName), ReadonlyRole(dbName)
	if len(admin) > 63 || len(ro) > 63 {
		return fmt.Errorf("库名 %q 过长，角色名超出 PG 63 字节上限", dbName)
	}

	maint, err := connect(ctx, c, c.MaintenanceDB)
	if err != nil {
		return fmt.Errorf("连接 maintenance 库失败: %w", err)
	}
	defer maint.Close()

	createdRoles := []string{}
	dbCreated := false
	rollback := func() {
		rctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if dbCreated {
			terminateBackends(rctx, maint, dbName)
			maint.ExecContext(rctx, `DROP DATABASE IF EXISTS `+pq.QuoteIdentifier(dbName))
		}
		for i := len(createdRoles) - 1; i >= 0; i-- {
			maint.ExecContext(rctx, `DROP ROLE IF EXISTS `+pq.QuoteIdentifier(createdRoles[i]))
		}
	}
	fail := func(err error) error {
		rollback()
		return err
	}

	step := func(query string) error {
		_, err := maint.ExecContext(ctx, query)
		return err
	}

	if err := step(`CREATE ROLE ` + pq.QuoteIdentifier(admin) + ` LOGIN PASSWORD ` + pq.QuoteLiteral(adminPass)); err != nil {
		return fail(fmt.Errorf("创建管理员角色失败: %w", err))
	}
	createdRoles = append(createdRoles, admin)
	if err := step(`CREATE ROLE ` + pq.QuoteIdentifier(ro) + ` LOGIN PASSWORD ` + pq.QuoteLiteral(roPass)); err != nil {
		return fail(fmt.Errorf("创建只读角色失败: %w", err))
	}
	createdRoles = append(createdRoles, ro)

	// 成员资格授回超管：ALTER DEFAULT PRIVILEGES FOR ROLE 的前提。
	if err := step(`GRANT ` + pq.QuoteIdentifier(admin) + ` TO ` + pq.QuoteIdentifier(c.User)); err != nil {
		return fail(fmt.Errorf("授予超管成员资格失败: %w", err))
	}

	if err := step(`CREATE DATABASE ` + pq.QuoteIdentifier(dbName) + ` OWNER ` + pq.QuoteIdentifier(admin)); err != nil {
		return fail(fmt.Errorf("创建数据库失败: %w", err))
	}
	dbCreated = true

	// 库级收口：PUBLIC 不得连接本库；只显式授予本项目的两个角色。
	if err := step(`REVOKE ALL ON DATABASE ` + pq.QuoteIdentifier(dbName) + ` FROM PUBLIC`); err != nil {
		return fail(fmt.Errorf("回收数据库 PUBLIC 权限失败: %w", err))
	}
	for _, r := range []string{admin, ro} {
		if err := step(`GRANT CONNECT ON DATABASE ` + pq.QuoteIdentifier(dbName) + ` TO ` + pq.QuoteIdentifier(r)); err != nil {
			return fail(fmt.Errorf("授予 CONNECT 失败: %w", err))
		}
	}

	// 库内收口与授权：连到项目库执行。
	proj, err := connect(ctx, c, dbName)
	if err != nil {
		return fail(fmt.Errorf("连接新项目库失败: %w", err))
	}
	defer proj.Close()
	pstep := func(query string) error {
		_, err := proj.ExecContext(ctx, query)
		return err
	}
	stmts := []string{
		`REVOKE ALL ON SCHEMA public FROM PUBLIC`,
		`GRANT CREATE, USAGE ON SCHEMA public TO ` + pq.QuoteIdentifier(admin),
		`GRANT USAGE ON SCHEMA public TO ` + pq.QuoteIdentifier(ro),
		`GRANT SELECT ON ALL TABLES IN SCHEMA public TO ` + pq.QuoteIdentifier(ro),
		`ALTER DEFAULT PRIVILEGES FOR ROLE ` + pq.QuoteIdentifier(admin) +
			` IN SCHEMA public GRANT SELECT ON TABLES TO ` + pq.QuoteIdentifier(ro),
	}
	for _, q := range stmts {
		if err := pstep(q); err != nil {
			return fail(fmt.Errorf("库内授权失败 [%s]: %w", summarizeSQL(q), err))
		}
	}
	return nil
}

func summarizeSQL(q string) string {
	fields := strings.Fields(q)
	if len(fields) > 6 {
		fields = fields[:6]
	}
	return strings.Join(fields, " ")
}

func terminateBackends(ctx context.Context, db *sql.DB, dbName string) {
	db.ExecContext(ctx, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname=$1 AND pid<>pg_backend_pid()`, dbName)
}

// DropProject 删库+删全部指定角色。幂等，IF EXISTS。roles 必须全部带前缀。
func DropProject(ctx context.Context, c ConnInfo, prefix, dbName string, roles []string) error {
	defer func(t time.Time) { logOp(t, "drop_project", "db", dbName) }(time.Now())
	if err := requirePrefix(prefix, dbName); err != nil {
		return err
	}
	if err := requirePrefix(prefix, roles...); err != nil {
		return err
	}
	maint, err := connect(ctx, c, c.MaintenanceDB)
	if err != nil {
		return fmt.Errorf("连接 maintenance 库失败: %w", err)
	}
	defer maint.Close()

	terminateBackends(ctx, maint, dbName)
	if _, err := maint.ExecContext(ctx, `DROP DATABASE IF EXISTS `+pq.QuoteIdentifier(dbName)); err != nil {
		// 低版本/竞态兜底：再 terminate 后尝试 FORCE（PG13+）
		terminateBackends(ctx, maint, dbName)
		if _, err2 := maint.ExecContext(ctx, `DROP DATABASE IF EXISTS `+pq.QuoteIdentifier(dbName)+` WITH (FORCE)`); err2 != nil {
			return fmt.Errorf("删除数据库失败: %w（FORCE 重试: %v）", err, err2)
		}
	}
	var dropErrs []string
	for _, r := range roles {
		if _, err := maint.ExecContext(ctx, `DROP ROLE IF EXISTS `+pq.QuoteIdentifier(r)); err != nil {
			dropErrs = append(dropErrs, fmt.Sprintf("%s: %v", r, err))
		}
	}
	if len(dropErrs) > 0 {
		return fmt.Errorf("部分角色删除失败: %s", strings.Join(dropErrs, "; "))
	}
	return nil
}

// CreateCustomRole 建自定义角色并授予最低限度连接/模式权限。
func CreateCustomRole(ctx context.Context, c ConnInfo, prefix, dbName, role, password string) error {
	defer func(t time.Time) { logOp(t, "create_custom_role", "db", dbName) }(time.Now())
	if err := requirePrefix(prefix, dbName, role); err != nil {
		return err
	}
	maint, err := connect(ctx, c, c.MaintenanceDB)
	if err != nil {
		return err
	}
	defer maint.Close()
	if _, err := maint.ExecContext(ctx, `CREATE ROLE `+pq.QuoteIdentifier(role)+` LOGIN PASSWORD `+pq.QuoteLiteral(password)); err != nil {
		return fmt.Errorf("创建角色失败: %w", err)
	}
	if _, err := maint.ExecContext(ctx, `GRANT CONNECT ON DATABASE `+pq.QuoteIdentifier(dbName)+` TO `+pq.QuoteIdentifier(role)); err != nil {
		maint.ExecContext(context.Background(), `DROP ROLE IF EXISTS `+pq.QuoteIdentifier(role))
		return fmt.Errorf("授予 CONNECT 失败: %w", err)
	}
	proj, err := connect(ctx, c, dbName)
	if err != nil {
		maint.ExecContext(context.Background(), `DROP ROLE IF EXISTS `+pq.QuoteIdentifier(role))
		return fmt.Errorf("连接项目库失败: %w", err)
	}
	defer proj.Close()
	if _, err := proj.ExecContext(ctx, `GRANT USAGE ON SCHEMA public TO `+pq.QuoteIdentifier(role)); err != nil {
		maint.ExecContext(context.Background(), `DROP ROLE IF EXISTS `+pq.QuoteIdentifier(role))
		return fmt.Errorf("授予 schema USAGE 失败: %w", err)
	}
	return nil
}

// DropRole 删除角色（幂等）。调用方保证角色不拥有对象（本工具的角色设计上无 owned 对象）。
func DropRole(ctx context.Context, c ConnInfo, prefix, role string) error {
	if err := requirePrefix(prefix, role); err != nil {
		return err
	}
	maint, err := connect(ctx, c, c.MaintenanceDB)
	if err != nil {
		return err
	}
	defer maint.Close()
	if _, err := maint.ExecContext(ctx, `DROP ROLE IF EXISTS `+pq.QuoteIdentifier(role)); err != nil {
		return fmt.Errorf("删除角色失败: %w", err)
	}
	return nil
}

// ResetRolePassword 重置角色密码。
func ResetRolePassword(ctx context.Context, c ConnInfo, prefix, role, newPassword string) error {
	if err := requirePrefix(prefix, role); err != nil {
		return err
	}
	maint, err := connect(ctx, c, c.MaintenanceDB)
	if err != nil {
		return err
	}
	defer maint.Close()
	if _, err := maint.ExecContext(ctx, `ALTER ROLE `+pq.QuoteIdentifier(role)+` PASSWORD `+pq.QuoteLiteral(newPassword)); err != nil {
		return fmt.Errorf("重置密码失败: %w", err)
	}
	return nil
}
