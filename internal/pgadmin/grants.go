package pgadmin

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/lib/pq"
)

// TableGrant 一张表上的四类权限。
type TableGrant struct {
	SchemaName string
	TableName  string
	CanSelect  bool
	CanInsert  bool
	CanUpdate  bool
	CanDelete  bool
}

// DefaultGrants 未来新表的默认权限。
type DefaultGrants struct {
	CanSelect bool
	CanInsert bool
	CanUpdate bool
	CanDelete bool
}

func privsOf(selectP, insert, update, deleteP bool) []string {
	var out []string
	if selectP {
		out = append(out, "SELECT")
	}
	if insert {
		out = append(out, "INSERT")
	}
	if update {
		out = append(out, "UPDATE")
	}
	if deleteP {
		out = append(out, "DELETE")
	}
	return out
}

// ApplyGrants 对单个自定义账号全量重放授权（收敛式：先清后授）。
// adminRole 是项目管理员角色——未来表默认权限必须挂靠在它的 FOR ROLE 下。
// 序列连带：含写权限（INSERT/UPDATE/DELETE 任一）的表，其属列序列授予 USAGE, SELECT。
func ApplyGrants(ctx context.Context, c ConnInfo, prefix, dbName, adminRole, role string,
	grants []TableGrant, def DefaultGrants) error {
	defer func(t time.Time) { logOp(t, "apply_grants", "db", dbName, "role", role, "tables", len(grants)) }(time.Now())
	if err := requirePrefix(prefix, dbName, adminRole, role); err != nil {
		return err
	}
	proj, err := connect(ctx, c, dbName)
	if err != nil {
		return fmt.Errorf("连接项目库失败: %w", err)
	}
	defer proj.Close()

	qrole := pq.QuoteIdentifier(role)
	qadmin := pq.QuoteIdentifier(adminRole)

	exec := func(query string) error {
		_, err := proj.ExecContext(ctx, query)
		return err
	}

	// 1. 清场：既有表/序列/默认权限全部收回
	cleanup := []string{
		`REVOKE ALL PRIVILEGES ON ALL TABLES IN SCHEMA public FROM ` + qrole,
		`REVOKE ALL PRIVILEGES ON ALL SEQUENCES IN SCHEMA public FROM ` + qrole,
		`ALTER DEFAULT PRIVILEGES FOR ROLE ` + qadmin + ` IN SCHEMA public REVOKE ALL ON TABLES FROM ` + qrole,
		`ALTER DEFAULT PRIVILEGES FOR ROLE ` + qadmin + ` IN SCHEMA public REVOKE ALL ON SEQUENCES FROM ` + qrole,
	}
	for _, q := range cleanup {
		if err := exec(q); err != nil {
			return fmt.Errorf("授权清场失败: %w", err)
		}
	}

	// 2. 逐表授权（按表名排序保证可重放性）
	sorted := append([]TableGrant(nil), grants...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].SchemaName != sorted[j].SchemaName {
			return sorted[i].SchemaName < sorted[j].SchemaName
		}
		return sorted[i].TableName < sorted[j].TableName
	})
	for _, g := range sorted {
		schema := g.SchemaName
		if schema == "" {
			schema = "public"
		}
		if schema != "public" {
			return fmt.Errorf("v1 仅支持 public schema，收到 %q", schema)
		}
		privs := privsOf(g.CanSelect, g.CanInsert, g.CanUpdate, g.CanDelete)
		if len(privs) == 0 {
			continue
		}
		qtbl := pq.QuoteIdentifier(schema) + "." + pq.QuoteIdentifier(g.TableName)
		if err := exec(`GRANT ` + strings.Join(privs, ",") + ` ON TABLE ` + qtbl + ` TO ` + qrole); err != nil {
			return fmt.Errorf("授权表 %s 失败: %w", g.TableName, err)
		}
		// 序列连带
		if g.CanInsert || g.CanUpdate || g.CanDelete {
			seqs, err := sequencesOfTable(ctx, proj, schema, g.TableName)
			if err != nil {
				return fmt.Errorf("查询表 %s 序列失败: %w", g.TableName, err)
			}
			for _, seq := range seqs {
				qseq := pq.QuoteIdentifier(schema) + "." + pq.QuoteIdentifier(seq)
				if err := exec(`GRANT USAGE, SELECT ON SEQUENCE ` + qseq + ` TO ` + qrole); err != nil {
					return fmt.Errorf("授权序列 %s 失败: %w", seq, err)
				}
			}
		}
	}

	// 3. 未来表默认权限
	if privs := privsOf(def.CanSelect, def.CanInsert, def.CanUpdate, def.CanDelete); len(privs) > 0 {
		q := `ALTER DEFAULT PRIVILEGES FOR ROLE ` + qadmin + ` IN SCHEMA public GRANT ` +
			strings.Join(privs, ",") + ` ON TABLES TO ` + qrole
		if err := exec(q); err != nil {
			return fmt.Errorf("设置默认表权限失败: %w", err)
		}
	}
	if def.CanInsert || def.CanUpdate || def.CanDelete {
		q := `ALTER DEFAULT PRIVILEGES FOR ROLE ` + qadmin + ` IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO ` + qrole
		if err := exec(q); err != nil {
			return fmt.Errorf("设置默认序列权限失败: %w", err)
		}
	}
	return nil
}

// sequencesOfTable 返回属于指定表列的序列（serial 的 'a' 依赖与 identity 的 'i' 依赖）。
func sequencesOfTable(ctx context.Context, db *sql.DB, schema, table string) ([]string, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT DISTINCT s.relname
		FROM pg_class s
		JOIN pg_depend d ON d.objid = s.oid AND d.deptype IN ('a','i')
		JOIN pg_class t ON t.oid = d.refobjid
		JOIN pg_namespace n ON n.oid = t.relnamespace
		WHERE s.relkind = 'S' AND n.nspname = $1 AND t.relname = $2`, schema, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// ReapplyReadonly 重放只读角色的固定授权（创建时授权的重放版，用于漂移收敛）。
func ReapplyReadonly(ctx context.Context, c ConnInfo, prefix, dbName, adminRole, roRole string) error {
	if err := requirePrefix(prefix, dbName, adminRole, roRole); err != nil {
		return err
	}
	proj, err := connect(ctx, c, dbName)
	if err != nil {
		return fmt.Errorf("连接项目库失败: %w", err)
	}
	defer proj.Close()
	qro := pq.QuoteIdentifier(roRole)
	stmts := []string{
		`GRANT USAGE ON SCHEMA public TO ` + qro,
		`GRANT SELECT ON ALL TABLES IN SCHEMA public TO ` + qro,
		`ALTER DEFAULT PRIVILEGES FOR ROLE ` + pq.QuoteIdentifier(adminRole) +
			` IN SCHEMA public GRANT SELECT ON TABLES TO ` + qro,
	}
	for _, q := range stmts {
		if _, err := proj.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("重放只读授权失败: %w", err)
		}
	}
	return nil
}

// TableInfo 项目库内一张表及其列。
type TableInfo struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
}

// ListTables 实时列出项目库 public schema 的表与列。
func ListTables(ctx context.Context, c ConnInfo, prefix, dbName string) ([]TableInfo, error) {
	defer func(t time.Time) { logOp(t, "list_tables", "db", dbName) }(time.Now())
	if err := requirePrefix(prefix, dbName); err != nil {
		return nil, err
	}
	proj, err := connect(ctx, c, dbName)
	if err != nil {
		return nil, fmt.Errorf("连接项目库失败: %w", err)
	}
	defer proj.Close()
	rows, err := proj.QueryContext(ctx, `
		SELECT table_name, column_name
		FROM information_schema.columns
		WHERE table_schema='public'
		ORDER BY table_name, ordinal_position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byName := map[string]*TableInfo{}
	var order []string
	for rows.Next() {
		var t, col string
		if err := rows.Scan(&t, &col); err != nil {
			return nil, err
		}
		ti, ok := byName[t]
		if !ok {
			ti = &TableInfo{Name: t}
			byName[t] = ti
			order = append(order, t)
		}
		ti.Columns = append(ti.Columns, col)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]TableInfo, 0, len(order))
	for _, name := range order {
		out = append(out, *byName[name])
	}
	return out, nil
}

// DatabaseExists 只读核查库是否存在（用于状态标注，非变更）。
func DatabaseExists(ctx context.Context, c ConnInfo, prefix, dbName string) (bool, error) {
	defer func(t time.Time) { logOp(t, "database_exists", "db", dbName) }(time.Now())
	if err := requirePrefix(prefix, dbName); err != nil {
		return false, err
	}
	maint, err := connect(ctx, c, c.MaintenanceDB)
	if err != nil {
		return false, err
	}
	defer maint.Close()
	var n int
	if err := maint.QueryRowContext(ctx, `SELECT COUNT(*) FROM pg_database WHERE datname=$1`, dbName).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}
