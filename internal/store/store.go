// Package store 提供 SQLite 持久化。所有密码字段在进出本包前已完成加解密。
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("记录不存在")

type Store struct {
	db                *sql.DB
	auditFallbackPath string
	auditMu           sync.Mutex // 串行化降级文件与导入操作
}

type User struct {
	ID           int64
	Username     string
	PasswordHash string
}

type Preset struct {
	ID            int64
	Name          string
	Host          string
	Port          int
	Superuser     string
	PasswordEnc   string
	MaintenanceDB string
	SSLMode       string
	SSLRootCert   string
	DBPrefix      string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type Project struct {
	ID        int64
	PresetID  int64
	Name      string
	DBName    string
	Status    string // active / deleted / error
	CreatedAt time.Time
	UpdatedAt time.Time
}

type Account struct {
	ID          int64
	ProjectID   int64
	Username    string
	Kind        string // admin / readonly / custom
	Label       string
	PasswordEnc string
	CreatedAt   time.Time
}

type TableGrant struct {
	SchemaName string
	TableName  string
	CanSelect  bool
	CanInsert  bool
	CanUpdate  bool
	CanDelete  bool
}

type DefaultGrants struct {
	CanSelect bool
	CanInsert bool
	CanUpdate bool
	CanDelete bool
}

var migrations = []string{
	`CREATE TABLE users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		username TEXT UNIQUE NOT NULL,
		password_hash TEXT NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	)`,
	`CREATE TABLE presets (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT UNIQUE NOT NULL,
		host TEXT NOT NULL,
		port INTEGER NOT NULL DEFAULT 5432,
		superuser TEXT NOT NULL,
		password_enc TEXT NOT NULL,
		maintenance_db TEXT NOT NULL DEFAULT 'postgres',
		sslmode TEXT NOT NULL DEFAULT 'prefer',
		db_prefix TEXT NOT NULL DEFAULT 'pgacl_',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	)`,
	`CREATE TABLE projects (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		preset_id INTEGER NOT NULL REFERENCES presets(id),
		name TEXT NOT NULL,
		db_name TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'active',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	)`,
	// 同名复用规则：仅 active 项目要求 (preset_id, db_name) 唯一；deleted 后可重建同名项目。
	`CREATE UNIQUE INDEX idx_projects_active_dbname ON projects(preset_id, db_name) WHERE status IN ('active','error')`,
	`CREATE TABLE accounts (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		project_id INTEGER NOT NULL REFERENCES projects(id),
		username TEXT NOT NULL,
		kind TEXT NOT NULL,
		label TEXT NOT NULL DEFAULT '',
		password_enc TEXT NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		UNIQUE(project_id, username)
	)`,
	`CREATE TABLE table_grants (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
		schema_name TEXT NOT NULL DEFAULT 'public',
		table_name TEXT NOT NULL,
		can_select INTEGER NOT NULL DEFAULT 0,
		can_insert INTEGER NOT NULL DEFAULT 0,
		can_update INTEGER NOT NULL DEFAULT 0,
		can_delete INTEGER NOT NULL DEFAULT 0,
		UNIQUE(account_id, schema_name, table_name)
	)`,
	`CREATE TABLE default_grants (
		account_id INTEGER PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
		can_select INTEGER NOT NULL DEFAULT 0,
		can_insert INTEGER NOT NULL DEFAULT 0,
		can_update INTEGER NOT NULL DEFAULT 0,
		can_delete INTEGER NOT NULL DEFAULT 0
	)`,
	`CREATE TABLE audit_log (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		at DATETIME DEFAULT CURRENT_TIMESTAMP,
		actor TEXT NOT NULL DEFAULT '',
		action TEXT NOT NULL,
		detail TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE TABLE agent_tokens (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		preset_id INTEGER NOT NULL,
		preset_name TEXT NOT NULL DEFAULT '',
		token_hash TEXT UNIQUE NOT NULL,
		project_name TEXT NOT NULL DEFAULT '',
		note TEXT NOT NULL DEFAULT '',
		created_by TEXT NOT NULL DEFAULT '',
		expires_at DATETIME NOT NULL,
		used_at DATETIME,
		revoked_at DATETIME,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	)`,
	`CREATE TABLE agent_feedback (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		token_id INTEGER NOT NULL REFERENCES agent_tokens(id),
		requester TEXT NOT NULL DEFAULT '',
		missing_capability TEXT NOT NULL,
		need TEXT NOT NULL,
		context TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT 'pending',
		resolution_reason TEXT NOT NULL DEFAULT '',
		resolved_by TEXT NOT NULL DEFAULT '',
		resolved_at DATETIME,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	)`,
	`ALTER TABLE presets ADD COLUMN sslrootcert TEXT NOT NULL DEFAULT ''`,
}

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	s := &Store{db: db, auditFallbackPath: strings.TrimSuffix(path, ".db") + "-audit-fallback.jsonl"}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	if _, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY)`); err != nil {
		return err
	}
	var applied int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&applied); err != nil {
		return err
	}
	for i := applied; i < len(migrations); i++ {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d 失败: %w", i, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations(version) VALUES(?)`, i); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// ---- users ----

func (s *Store) CreateUser(username, passwordHash string) error {
	_, err := s.db.Exec(`INSERT INTO users(username, password_hash) VALUES(?,?)`, username, passwordHash)
	return err
}

func (s *Store) GetUser(username string) (*User, error) {
	u := &User{}
	err := s.db.QueryRow(`SELECT id, username, password_hash FROM users WHERE username=?`, username).
		Scan(&u.ID, &u.Username, &u.PasswordHash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return u, nil
}

func (s *Store) UpdateUserPassword(username, passwordHash string) error {
	res, err := s.db.Exec(`UPDATE users SET password_hash=? WHERE username=?`, passwordHash, username)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) HasAnyUser() (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	return n > 0, err
}

// ---- presets ----

func (s *Store) CreatePreset(p *Preset) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO presets(name,host,port,superuser,password_enc,maintenance_db,sslmode,sslrootcert,db_prefix)
		VALUES(?,?,?,?,?,?,?,?,?)`,
		p.Name, p.Host, p.Port, p.Superuser, p.PasswordEnc, p.MaintenanceDB, p.SSLMode, p.SSLRootCert, p.DBPrefix)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func scanPreset(row interface{ Scan(...any) error }) (*Preset, error) {
	p := &Preset{}
	err := row.Scan(&p.ID, &p.Name, &p.Host, &p.Port, &p.Superuser, &p.PasswordEnc,
		&p.MaintenanceDB, &p.SSLMode, &p.SSLRootCert, &p.DBPrefix, &p.CreatedAt, &p.UpdatedAt)
	return p, err
}

const presetCols = `id,name,host,port,superuser,password_enc,maintenance_db,sslmode,sslrootcert,db_prefix,created_at,updated_at`

func (s *Store) GetPreset(id int64) (*Preset, error) {
	p, err := scanPreset(s.db.QueryRow(`SELECT `+presetCols+` FROM presets WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

func (s *Store) ListPresets() ([]*Preset, error) {
	rows, err := s.db.Query(`SELECT ` + presetCols + ` FROM presets ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Preset
	for rows.Next() {
		p, err := scanPreset(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// UpdatePreset 更新预设；passwordEnc 为空串表示保持原密码不变。
func (s *Store) UpdatePreset(p *Preset, keepPassword bool) error {
	var res sql.Result
	var err error
	if keepPassword {
		res, err = s.db.Exec(`UPDATE presets SET name=?,host=?,port=?,superuser=?,maintenance_db=?,sslmode=?,sslrootcert=?,db_prefix=?,updated_at=CURRENT_TIMESTAMP WHERE id=?`,
			p.Name, p.Host, p.Port, p.Superuser, p.MaintenanceDB, p.SSLMode, p.SSLRootCert, p.DBPrefix, p.ID)
	} else {
		res, err = s.db.Exec(`UPDATE presets SET name=?,host=?,port=?,superuser=?,password_enc=?,maintenance_db=?,sslmode=?,sslrootcert=?,db_prefix=?,updated_at=CURRENT_TIMESTAMP WHERE id=?`,
			p.Name, p.Host, p.Port, p.Superuser, p.PasswordEnc, p.MaintenanceDB, p.SSLMode, p.SSLRootCert, p.DBPrefix, p.ID)
	}
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeletePreset(id int64) error {
	res, err := s.db.Exec(`DELETE FROM presets WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- projects ----

func (s *Store) CreateProject(p *Project) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO projects(preset_id,name,db_name,status) VALUES(?,?,?,?)`,
		p.PresetID, p.Name, p.DBName, p.Status)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

const projectCols = `id,preset_id,name,db_name,status,created_at,updated_at`

func scanProject(row interface{ Scan(...any) error }) (*Project, error) {
	p := &Project{}
	err := row.Scan(&p.ID, &p.PresetID, &p.Name, &p.DBName, &p.Status, &p.CreatedAt, &p.UpdatedAt)
	return p, err
}

func (s *Store) GetProject(id int64) (*Project, error) {
	p, err := scanProject(s.db.QueryRow(`SELECT `+projectCols+` FROM projects WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

func (s *Store) ListProjects(presetID int64) ([]*Project, error) {
	rows, err := s.db.Query(`SELECT `+projectCols+` FROM projects WHERE preset_id=? ORDER BY id`, presetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) SetProjectStatus(id int64, status string) error {
	_, err := s.db.Exec(`UPDATE projects SET status=?,updated_at=CURRENT_TIMESTAMP WHERE id=?`, status, id)
	return err
}

func (s *Store) CountActiveProjects(presetID int64) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM projects WHERE preset_id=? AND status='active'`, presetID).Scan(&n)
	return n, err
}

// ---- accounts ----

func (s *Store) CreateAccount(a *Account) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO accounts(project_id,username,kind,label,password_enc) VALUES(?,?,?,?,?)`,
		a.ProjectID, a.Username, a.Kind, a.Label, a.PasswordEnc)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

const accountCols = `id,project_id,username,kind,label,password_enc,created_at`

func scanAccount(row interface{ Scan(...any) error }) (*Account, error) {
	a := &Account{}
	err := row.Scan(&a.ID, &a.ProjectID, &a.Username, &a.Kind, &a.Label, &a.PasswordEnc, &a.CreatedAt)
	return a, err
}

func (s *Store) GetAccount(id int64) (*Account, error) {
	a, err := scanAccount(s.db.QueryRow(`SELECT `+accountCols+` FROM accounts WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return a, err
}

func (s *Store) ListAccounts(projectID int64) ([]*Account, error) {
	rows, err := s.db.Query(`SELECT `+accountCols+` FROM accounts WHERE project_id=? ORDER BY id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Account
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) UpdateAccountPassword(id int64, passwordEnc string) error {
	_, err := s.db.Exec(`UPDATE accounts SET password_enc=? WHERE id=?`, passwordEnc, id)
	return err
}

func (s *Store) DeleteAccount(id int64) error {
	res, err := s.db.Exec(`DELETE FROM accounts WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteAccountsOfProject(projectID int64) error {
	_, err := s.db.Exec(`DELETE FROM accounts WHERE project_id=?`, projectID)
	return err
}

// ---- grants ----

// ReplaceGrants 全量替换某账号的表授权与默认授权（在事务内先清后写）。
func (s *Store) ReplaceGrants(accountID int64, grants []TableGrant, def DefaultGrants) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM table_grants WHERE account_id=?`, accountID); err != nil {
		return err
	}
	for _, g := range grants {
		if _, err := tx.Exec(`INSERT INTO table_grants(account_id,schema_name,table_name,can_select,can_insert,can_update,can_delete)
			VALUES(?,?,?,?,?,?,?)`,
			accountID, g.SchemaName, g.TableName, b2i(g.CanSelect), b2i(g.CanInsert), b2i(g.CanUpdate), b2i(g.CanDelete)); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`INSERT INTO default_grants(account_id,can_select,can_insert,can_update,can_delete) VALUES(?,?,?,?,?)
		ON CONFLICT(account_id) DO UPDATE SET can_select=excluded.can_select,can_insert=excluded.can_insert,can_update=excluded.can_update,can_delete=excluded.can_delete`,
		accountID, b2i(def.CanSelect), b2i(def.CanInsert), b2i(def.CanUpdate), b2i(def.CanDelete)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) GetGrants(accountID int64) ([]TableGrant, DefaultGrants, error) {
	rows, err := s.db.Query(`SELECT schema_name,table_name,can_select,can_insert,can_update,can_delete FROM table_grants WHERE account_id=? ORDER BY table_name`, accountID)
	if err != nil {
		return nil, DefaultGrants{}, err
	}
	defer rows.Close()
	var out []TableGrant
	for rows.Next() {
		var g TableGrant
		var sel, ins, upd, del int
		if err := rows.Scan(&g.SchemaName, &g.TableName, &sel, &ins, &upd, &del); err != nil {
			return nil, DefaultGrants{}, err
		}
		g.CanSelect, g.CanInsert, g.CanUpdate, g.CanDelete = sel != 0, ins != 0, upd != 0, del != 0
		out = append(out, g)
	}
	var d DefaultGrants
	var sel, ins, upd, del int
	err = s.db.QueryRow(`SELECT can_select,can_insert,can_update,can_delete FROM default_grants WHERE account_id=?`, accountID).
		Scan(&sel, &ins, &upd, &del)
	if err == nil {
		d = DefaultGrants{sel != 0, ins != 0, upd != 0, del != 0}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, DefaultGrants{}, err
	}
	return out, d, rows.Err()
}

// ---- audit ----

// Audit 写审计；失败不阻断业务，降级追加到本地 jsonl 文件（可在 UI 一键导回）。
func (s *Store) Audit(actor, action, detail string) {
	if _, err := s.db.Exec(`INSERT INTO audit_log(actor,action,detail) VALUES(?,?,?)`, actor, action, detail); err != nil {
		slog.Error("audit_log 写入失败，降级到本地文件", "error", err, "fallback", s.auditFallbackPath)
		s.writeAuditFallback(time.Now().UTC().Format("2006-01-02 15:04:05"), actor, action, detail)
	}
}

func (s *Store) writeAuditFallback(at, actor, action, detail string) {
	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	line, _ := json.Marshal(map[string]string{"at": at, "actor": actor, "action": action, "detail": detail})
	f, err := os.OpenFile(s.auditFallbackPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		slog.Error("降级审计文件也无法写入，该条审计丢失", "error", err, "action", action)
		return
	}
	defer f.Close()
	if _, err := f.Write(append(line, '\n')); err != nil {
		slog.Error("降级审计文件写入失败", "error", err)
	}
}

// AuditRow 审计日志行。
type AuditRow struct {
	ID     int64  `json:"id"`
	At     string `json:"at"`
	Actor  string `json:"actor"`
	Action string `json:"action"`
	Detail string `json:"detail"`
}

// ListAudit 按时间倒序查询，action/actor 非空时做包含过滤。
func (s *Store) ListAudit(limit int, action, actor string) ([]AuditRow, error) {
	q := `SELECT id, at, actor, action, detail FROM audit_log`
	var conds []string
	var args []any
	if action != "" {
		conds = append(conds, `action LIKE ?`)
		args = append(args, "%"+action+"%")
	}
	if actor != "" {
		conds = append(conds, `actor LIKE ?`)
		args = append(args, "%"+actor+"%")
	}
	if len(conds) > 0 {
		q += " WHERE " + strings.Join(conds, " AND ")
	}
	q += " ORDER BY id DESC LIMIT ?"
	args = append(args, limit)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditRow{}
	for rows.Next() {
		var r AuditRow
		if err := rows.Scan(&r.ID, &r.At, &r.Actor, &r.Action, &r.Detail); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// AuditFallbackCount 返回降级文件中待导回的条数。
func (s *Store) AuditFallbackCount() (int, error) {
	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	data, err := os.ReadFile(s.auditFallbackPath)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	n := 0
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) != "" {
			n++
		}
	}
	return n, nil
}

// ImportAuditFallback 把降级文件条目事务性导回 audit_log，成功后删除文件。
func (s *Store) ImportAuditFallback() (int, error) {
	s.auditMu.Lock()
	data, err := os.ReadFile(s.auditFallbackPath)
	if os.IsNotExist(err) {
		s.auditMu.Unlock()
		return 0, nil
	}
	if err != nil {
		s.auditMu.Unlock()
		return 0, err
	}
	// 持锁期间完成导入与删除，防止导入期间新降级写入被误删
	defer s.auditMu.Unlock()
	type entry struct {
		At, Actor, Action, Detail string
	}
	var entries []entry
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var e entry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			return 0, fmt.Errorf("降级文件存在损坏行，未导入任何条目（请人工检查 %s）: %w", s.auditFallbackPath, err)
		}
		entries = append(entries, e)
	}
	if len(entries) == 0 {
		os.Remove(s.auditFallbackPath)
		return 0, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	for _, e := range entries {
		if _, err := tx.Exec(`INSERT INTO audit_log(at,actor,action,detail) VALUES(?,?,?,?)`, e.At, e.Actor, e.Action, e.Detail); err != nil {
			tx.Rollback()
			return 0, fmt.Errorf("导回失败（文件保留，可重试）: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if err := os.Remove(s.auditFallbackPath); err != nil {
		return len(entries), fmt.Errorf("已导回 %d 条但删除降级文件失败（可能重复导入，请人工删除）: %w", len(entries), err)
	}
	return len(entries), nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
