package secrets

import (
	"crypto/rand"
	"strings"
	"testing"
)

func testKey(t *testing.T) []byte {
	t.Helper()
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		t.Fatal(err)
	}
	return k
}

func TestRoundtrip(t *testing.T) {
	c, err := New(testKey(t))
	if err != nil {
		t.Fatal(err)
	}
	cases := []string{"", "简单密码", "P@ssw0rd!#$%^&*()", strings.Repeat("长", 500)}
	for _, plain := range cases {
		enc, err := c.Encrypt(plain)
		if err != nil {
			t.Fatalf("加密失败: %v", err)
		}
		if !strings.HasPrefix(enc, "v1:") {
			t.Fatalf("密文缺 v1 前缀: %q", enc)
		}
		if strings.Contains(enc, plain) && plain != "" {
			t.Fatalf("密文包含明文")
		}
		dec, err := c.Decrypt(enc)
		if err != nil {
			t.Fatalf("解密失败: %v", err)
		}
		if dec != plain {
			t.Fatalf("roundtrip 不一致: %q != %q", dec, plain)
		}
	}
}

func TestWrongKey(t *testing.T) {
	c1, _ := New(testKey(t))
	c2, _ := New(testKey(t))
	enc, _ := c1.Encrypt("secret")
	if _, err := c2.Decrypt(enc); err == nil {
		t.Fatal("错误密钥竟能解密")
	}
}

func TestTampered(t *testing.T) {
	c, _ := New(testKey(t))
	enc, _ := c.Encrypt("secret")
	// 篡改密文主体一个字符（保持 base64 合法）
	body := strings.TrimPrefix(enc, "v1:")
	tampered := "v1:" + string(body[0]^1) + body[1:]
	// 异或可能产生非法 base64 字符，两种情形都不允许解出明文
	if dec, err := c.Decrypt(tampered); err == nil && dec == "secret" {
		t.Fatal("篡改的密文竟能解密")
	}
}

func TestBadFormat(t *testing.T) {
	c, _ := New(testKey(t))
	for _, bad := range []string{"", "abc", "v1:", "v1:!!!", "v2:AAAA"} {
		if _, err := c.Decrypt(bad); err == nil {
			t.Fatalf("坏格式 %q 未报错", bad)
		}
	}
}
