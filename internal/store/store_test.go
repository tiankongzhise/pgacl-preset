package store

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

func openTemp(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestMigrationIdempotent(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "test.db")
	s1, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	s1.Close()
	// 二次打开：migration 应幂等无错
	s2, err := Open(p)
	if err != nil {
		t.Fatalf("二次打开 migration 非幂等: %v", err)
	}
	s2.Close()
}

func TestSSLRootCertMigrationFromPreviousSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	sslRootCertMigration := -1
	for i, migration := range migrations {
		if strings.Contains(migration, "sslrootcert") {
			sslRootCertMigration = i
		}
	}
	if sslRootCertMigration < 0 {
		t.Fatal("未找到 sslrootcert migration")
	}
	for i, migration := range migrations[:sslRootCertMigration] {
		if _, err := db.Exec(migration); err != nil {
			t.Fatalf("构造旧 schema migration %d 失败: %v", i, err)
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations(version) VALUES(?)`, i); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := Open(path)
	if err != nil {
		t.Fatalf("旧 schema 自动迁移失败: %v", err)
	}
	defer s.Close()
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('presets') WHERE name='sslrootcert'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("sslrootcert 列未迁移出来，count=%d", n)
	}
	id, err := s.CreatePreset(&Preset{Name: "old", Host: "h", Port: 5432, Superuser: "u", PasswordEnc: "x"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.GetPreset(id)
	if err != nil {
		t.Fatal(err)
	}
	if p.SSLRootCert != "" {
		t.Fatalf("旧数据 sslrootcert 默认应为空，实际 %q", p.SSLRootCert)
	}
}

func TestPresetCRUD(t *testing.T) {
	s := openTemp(t)
	id, err := s.CreatePreset(&Preset{
		Name: "测试", Host: "h", Port: 5432, Superuser: "postgres",
		PasswordEnc: "v1:x", MaintenanceDB: "postgres", SSLMode: "prefer", SSLRootCert: "/opt/pgacl-preset/aliyun-rds-ca.pem", DBPrefix: "pgacl_",
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.GetPreset(id)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "测试" || p.Port != 5432 || p.SSLRootCert != "/opt/pgacl-preset/aliyun-rds-ca.pem" || p.DBPrefix != "pgacl_" {
		t.Fatalf("回读不一致: %+v", p)
	}
	// 重名拒绝
	if _, err := s.CreatePreset(&Preset{Name: "测试", Host: "h2", Port: 1, Superuser: "x", PasswordEnc: "x"}); err == nil {
		t.Fatal("重名预设未被拒绝")
	}
	// 保持密码更新
	p.Host = "newhost"
	p.SSLRootCert = "C:\\certs\\aliyun root.crt"
	if err := s.UpdatePreset(p, true); err != nil {
		t.Fatal(err)
	}
	np, _ := s.GetPreset(id)
	if np.Host != "newhost" || np.PasswordEnc != "v1:x" || np.SSLRootCert != "C:\\certs\\aliyun root.crt" {
		t.Fatalf("keepPassword 更新异常: %+v", np)
	}
	// 改密码更新
	p.PasswordEnc = "v1:y"
	if err := s.UpdatePreset(p, false); err != nil {
		t.Fatal(err)
	}
	np, _ = s.GetPreset(id)
	if np.PasswordEnc != "v1:y" {
		t.Fatal("密码未更新")
	}
	if err := s.DeletePreset(id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetPreset(id); err != ErrNotFound {
		t.Fatal("删除后仍可查到")
	}
}

func TestProjectUniqueActiveOnly(t *testing.T) {
	s := openTemp(t)
	pid, _ := s.CreatePreset(&Preset{Name: "p", Host: "h", Port: 1, Superuser: "u", PasswordEnc: "x", DBPrefix: "pgacl_"})
	mk := func() (int64, error) {
		return s.CreateProject(&Project{PresetID: pid, Name: "demo", DBName: "pgacl_demo", Status: "active"})
	}
	id1, err := mk()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mk(); err == nil {
		t.Fatal("active 同名项目未被拒绝")
	}
	if err := s.SetProjectStatus(id1, "deleted"); err != nil {
		t.Fatal(err)
	}
	if _, err := mk(); err != nil {
		t.Fatalf("deleted 后应可复用名称: %v", err)
	}
}

func TestGrantsRoundtrip(t *testing.T) {
	s := openTemp(t)
	pid, _ := s.CreatePreset(&Preset{Name: "p", Host: "h", Port: 1, Superuser: "u", PasswordEnc: "x", DBPrefix: "pgacl_"})
	projID, _ := s.CreateProject(&Project{PresetID: pid, Name: "demo", DBName: "pgacl_demo", Status: "active"})
	accID, err := s.CreateAccount(&Account{ProjectID: projID, Username: "pgacl_demo_u1", Kind: "custom", Label: "u1", PasswordEnc: "x"})
	if err != nil {
		t.Fatal(err)
	}
	grants := []TableGrant{
		{SchemaName: "public", TableName: "t1", CanSelect: true, CanInsert: true},
		{SchemaName: "public", TableName: "t2", CanSelect: true, CanDelete: true},
	}
	def := DefaultGrants{CanSelect: true}
	if err := s.ReplaceGrants(accID, grants, def); err != nil {
		t.Fatal(err)
	}
	got, gotDef, err := s.GetGrants(accID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("授权行数 %d != 2", len(got))
	}
	if !got[0].CanSelect || got[0].CanUpdate {
		t.Fatalf("t1 权限异常: %+v", got[0])
	}
	if !gotDef.CanSelect || gotDef.CanInsert {
		t.Fatalf("默认权限异常: %+v", gotDef)
	}
	// 替换语义：清空后只剩新的
	if err := s.ReplaceGrants(accID, []TableGrant{{SchemaName: "public", TableName: "t3", CanUpdate: true}}, DefaultGrants{}); err != nil {
		t.Fatal(err)
	}
	got, gotDef, _ = s.GetGrants(accID)
	if len(got) != 1 || got[0].TableName != "t3" || !got[0].CanUpdate {
		t.Fatalf("替换语义异常: %+v", got)
	}
	if gotDef.CanSelect {
		t.Fatal("默认权限未重置")
	}
}

func TestUserFlow(t *testing.T) {
	s := openTemp(t)
	has, _ := s.HasAnyUser()
	if has {
		t.Fatal("新库不应有用户")
	}
	if err := s.CreateUser("admin", "hash1"); err != nil {
		t.Fatal(err)
	}
	u, err := s.GetUser("admin")
	if err != nil || u.PasswordHash != "hash1" {
		t.Fatal("用户回读失败")
	}
	if err := s.UpdateUserPassword("admin", "hash2"); err != nil {
		t.Fatal(err)
	}
	u, _ = s.GetUser("admin")
	if u.PasswordHash != "hash2" {
		t.Fatal("密码更新失败")
	}
}
