package keymgr

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGenerateAndReload(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "k.pem")

	key, generated, err := LoadOrCreate(path)
	if err != nil {
		t.Fatal(err)
	}
	if !generated {
		t.Fatal("首次加载应生成新密钥")
	}
	if len(key) != KeyLen {
		t.Fatalf("密钥长度 %d != %d", len(key), KeyLen)
	}
	// 文件权限检查（Windows 上权限语义不同，仅验证存在与非空）
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		t.Fatalf("密钥文件不可读或为空: %v", err)
	}

	key2, generated2, err := LoadOrCreate(path)
	if err != nil {
		t.Fatal(err)
	}
	if generated2 {
		t.Fatal("二次加载不应重新生成")
	}
	if string(key) != string(key2) {
		t.Fatal("重载密钥与首次不一致")
	}
}

func TestParseRejectsBadInput(t *testing.T) {
	for _, bad := range [][]byte{
		[]byte("not a pem"),
		[]byte("-----BEGIN OTHER-----\nAAAA\n-----END OTHER-----"),
	} {
		if _, err := Parse(bad); err == nil {
			t.Fatalf("坏输入 %q 未报错", bad)
		}
	}
	// 长度不对的合法 PEM
	bad := []byte("-----BEGIN PGACL AES256 KEY-----\nAAAA\n-----END PGACL AES256 KEY-----")
	if _, err := Parse(bad); err == nil {
		t.Fatal("短密钥未报错")
	}
}
