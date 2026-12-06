package pgadmin

import (
	"strings"
	"testing"

	"github.com/lib/pq"
)

func TestValidateProjectName(t *testing.T) {
	valid := []string{"myapp", "a1", "proj_2024", strings.Repeat("a", 41)}
	for _, v := range valid {
		if err := ValidateProjectName(v); err != nil {
			t.Fatalf("合法名 %q 被拒: %v", v, err)
		}
	}
	invalid := []string{"", "Abc", "1abc", "-a", "a b", "a;DROP", "中文名", strings.Repeat("a", 42), "x"}
	for _, v := range invalid {
		if err := ValidateProjectName(v); err == nil {
			t.Fatalf("非法名 %q 被放行", v)
		}
	}
}

func TestValidateLabel(t *testing.T) {
	if err := ValidateLabel("etl"); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"", "A", "1x", "a-b", strings.Repeat("a", 32)} {
		if err := ValidateLabel(v); err == nil {
			t.Fatalf("非法标识 %q 被放行", v)
		}
	}
}

func TestValidatePrefix(t *testing.T) {
	if err := ValidatePrefix("pgacl_"); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"", "1x", "A_", strings.Repeat("a", 22)} {
		if err := ValidatePrefix(v); err == nil {
			t.Fatalf("非法前缀 %q 被放行", v)
		}
	}
}

func TestRequirePrefix(t *testing.T) {
	if err := requirePrefix("pgacl_", "pgacl_demo", "pgacl_demo_admin"); err != nil {
		t.Fatalf("带前缀对象被拒: %v", err)
	}
	if err := requirePrefix("pgacl_", "pgacl_demo", "postgres"); err == nil {
		t.Fatal("无前缀对象未触发边界违例")
	} else if !strings.Contains(err.Error(), "边界") {
		t.Fatalf("错误类型异常: %v", err)
	}
	if err := requirePrefix("", "anything"); err == nil {
		t.Fatal("空前缀未拒绝")
	}
}

func TestRoleNaming(t *testing.T) {
	if got := AdminRole("pgacl_demo"); got != "pgacl_demo_admin" {
		t.Fatal(got)
	}
	if got := ReadonlyRole("pgacl_demo"); got != "pgacl_demo_ro" {
		t.Fatal(got)
	}
	if got := CustomRole("pgacl_demo", "etl"); got != "pgacl_demo_etl" {
		t.Fatal(got)
	}
}

func TestDSNSSLRootCert(t *testing.T) {
	base := ConnInfo{Host: "h", Port: 5432, User: "u", Password: "p", MaintenanceDB: "postgres", SSLMode: "verify-full"}
	withCA := base
	withCA.SSLRootCert = "/opt/pgacl-preset/aliyun root.crt"
	dsn := withCA.dsn("postgres")
	if !strings.Contains(dsn, "sslrootcert='/opt/pgacl-preset/aliyun root.crt'") {
		t.Fatalf("DSN 未包含 quote 后 sslrootcert: %q", dsn)
	}
	if strings.Contains(base.dsn("postgres"), "sslrootcert=") {
		t.Fatal("空 SSLRootCert 不应生成 sslrootcert 参数")
	}
	caPath := "C:\\certs\\it's ca.pem"
	quoted := ConnInfo{SSLMode: "verify-full", SSLRootCert: caPath}.dsn("postgres")
	cfg, err := pq.NewConfig(quoted)
	if err != nil {
		t.Fatalf("含 Windows 路径/引号的 DSN 解析失败: %v; dsn=%q", err, quoted)
	}
	if cfg.SSLRootCert != caPath {
		t.Fatalf("sslrootcert 解析不一致: got %q want %q", cfg.SSLRootCert, caPath)
	}

	password := "back\\slash'quote"
	cfg, err = pq.NewConfig(ConnInfo{User: "u", Password: password, SSLMode: "require"}.dsn("postgres"))
	if err != nil {
		t.Fatalf("含反斜杠/引号密码的 DSN 解析失败: %v", err)
	}
	if cfg.Password != password {
		t.Fatalf("password 解析不一致: got %q want %q", cfg.Password, password)
	}
}

func TestGenPassword(t *testing.T) {
	pw, err := GenPassword()
	if err != nil {
		t.Fatal(err)
	}
	if len(pw) != 20 {
		t.Fatalf("密码长度 %d != 20", len(pw))
	}
	for _, c := range pw {
		if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789", c) {
			t.Fatalf("密码含非法字符 %q", c)
		}
	}
	pw2, _ := GenPassword()
	if pw == pw2 {
		t.Fatal("两次生成相同密码")
	}
}
