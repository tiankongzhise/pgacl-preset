package api

import (
	"crypto/rand"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tiankongzhise/pgacl-preset/internal/auth"
	"github.com/tiankongzhise/pgacl-preset/internal/secrets"
	"github.com/tiankongzhise/pgacl-preset/internal/store"
)

func setup(t *testing.T) (*httptest.Server, *store.Store) {
	t.Helper()
	st, err := store.Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	rand.Read(key)
	cipher, err := secrets.New(key)
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := auth.HashPassword("testpass123")
	if err := st.CreateUser("admin", hash); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewServer(st, cipher, t.TempDir()).Handler())
	t.Cleanup(func() { srv.Close(); st.Close() })
	return srv, st
}

func client(t *testing.T) *http.Client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar}
}

func TestLoginRequired(t *testing.T) {
	srv, _ := setup(t)
	res, err := client(t).Get(srv.URL + "/api/presets")
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("未登录访问应 401，实际 %d", res.StatusCode)
	}
	res.Body.Close()
}

func TestLoginFlow(t *testing.T) {
	srv, _ := setup(t)
	c := client(t)

	// 错误密码
	res, err := c.Post(srv.URL+"/api/login", "application/json",
		strings.NewReader(`{"username":"admin","password":"wrong"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("错误密码应 401，实际 %d", res.StatusCode)
	}

	// 正确密码
	res, err = c.Post(srv.URL+"/api/login", "application/json",
		strings.NewReader(`{"username":"admin","password":"testpass123"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("登录应 200，实际 %d", res.StatusCode)
	}

	// me
	res, err = c.Get(srv.URL + "/api/me")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("me 应 200，实际 %d", res.StatusCode)
	}

	// logout 后失效
	res, _ = c.Post(srv.URL+"/api/logout", "", nil)
	res.Body.Close()
	res, _ = c.Get(srv.URL + "/api/me")
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("logout 后应 401，实际 %d", res.StatusCode)
	}
}

func TestChangePassword(t *testing.T) {
	srv, _ := setup(t)
	c := client(t)
	res, _ := c.Post(srv.URL+"/api/login", "application/json",
		strings.NewReader(`{"username":"admin","password":"testpass123"}`))
	res.Body.Close()

	// 旧密码错误
	res, err := c.Post(srv.URL+"/api/change-password", "application/json",
		strings.NewReader(`{"old_password":"nope","new_password":"newpass12345"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("旧密码错误应 400，实际 %d", res.StatusCode)
	}

	// 正确修改
	res, _ = c.Post(srv.URL+"/api/change-password", "application/json",
		strings.NewReader(`{"old_password":"testpass123","new_password":"newpass12345"}`))
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("修改应 200，实际 %d", res.StatusCode)
	}

	// 新密码可登录
	c2 := client(t)
	res, _ = c2.Post(srv.URL+"/api/login", "application/json",
		strings.NewReader(`{"username":"admin","password":"newpass12345"}`))
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatal("新密码登录失败")
	}
}

func TestPresetCRUDNoPasswordLeak(t *testing.T) {
	srv, _ := setup(t)
	c := client(t)
	res, _ := c.Post(srv.URL+"/api/login", "application/json",
		strings.NewReader(`{"username":"admin","password":"testpass123"}`))
	res.Body.Close()

	// 创建
	res, err := c.Post(srv.URL+"/api/presets", "application/json",
		strings.NewReader(`{"name":"t1","host":"127.0.0.1","superuser":"postgres","password":"secretpw"}`))
	if err != nil {
		t.Fatal(err)
	}
	body := make([]byte, 4096)
	n, _ := res.Body.Read(body)
	res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("创建预设应 201，实际 %d: %s", res.StatusCode, body[:n])
	}
	if strings.Contains(string(body[:n]), "secretpw") {
		t.Fatal("创建响应泄露密码明文")
	}

	// 列表不含密码
	res, _ = c.Get(srv.URL + "/api/presets")
	body = make([]byte, 8192)
	n, _ = res.Body.Read(body)
	res.Body.Close()
	if strings.Contains(string(body[:n]), "secretpw") {
		t.Fatal("列表响应泄露密码明文")
	}

	// 非法输入
	res, _ = c.Post(srv.URL+"/api/presets", "application/json",
		strings.NewReader(`{"name":"t2","host":"127.0.0.1","superuser":"postgres","password":"x","sslmode":"bogus"}`))
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("非法 sslmode 应 400，实际 %d", res.StatusCode)
	}
}
