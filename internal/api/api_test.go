package api

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strconv"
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

func TestPresetSSLRootCertRoundTripAndValidation(t *testing.T) {
	srv, _ := setup(t)
	c := client(t)
	res, _ := c.Post(srv.URL+"/api/login", "application/json",
		strings.NewReader(`{"username":"admin","password":"testpass123"}`))
	res.Body.Close()

	doJSON := func(method, url string, payload map[string]any) *http.Response {
		t.Helper()
		b, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(method, url, strings.NewReader(string(b)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	path1 := "C:\\certs\\aliyun root.crt"
	payload := map[string]any{
		"name": "sslca", "host": "127.0.0.1", "port": 5432, "superuser": "postgres",
		"password": "secretpw", "maintenance_db": "postgres", "sslmode": "verify-full",
		"sslrootcert": path1, "db_prefix": "pgacl_",
	}
	res = doJSON(http.MethodPost, srv.URL+"/api/presets", payload)
	var created map[string]any
	if err := json.NewDecoder(res.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("创建应 201，实际 %d", res.StatusCode)
	}
	if created["sslrootcert"] != path1 {
		t.Fatalf("创建响应 sslrootcert 异常: %#v", created["sslrootcert"])
	}
	if _, ok := created["password"]; ok {
		t.Fatal("创建响应泄露 password 字段")
	}
	id := int(created["id"].(float64))

	path2 := "/opt/pgacl-preset/aliyun-rds-ca.pem"
	payload["password"] = ""
	payload["sslrootcert"] = path2
	res = doJSON(http.MethodPut, srv.URL+"/api/presets/"+strconv.Itoa(id), payload)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("更新应 200，实际 %d", res.StatusCode)
	}

	res, err := c.Get(srv.URL + "/api/presets/" + strconv.Itoa(id))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if got["sslrootcert"] != path2 {
		t.Fatalf("回读 sslrootcert 异常: %#v", got["sslrootcert"])
	}

	payload["sslrootcert"] = ""
	res = doJSON(http.MethodPut, srv.URL+"/api/presets/"+strconv.Itoa(id), payload)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("清空更新应 200，实际 %d", res.StatusCode)
	}
	res, err = c.Get(srv.URL + "/api/presets/" + strconv.Itoa(id))
	if err != nil {
		t.Fatal(err)
	}
	got = map[string]any{}
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if got["sslrootcert"] != "" {
		t.Fatalf("清空后回读 sslrootcert 异常: %#v", got["sslrootcert"])
	}

	for _, bad := range []string{"bad\npath", strings.Repeat("x", 513)} {
		payload["name"] = "badca"
		payload["password"] = "secretpw"
		payload["sslrootcert"] = bad
		res = doJSON(http.MethodPost, srv.URL+"/api/presets", payload)
		res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Fatalf("非法 sslrootcert 应 400，实际 %d", res.StatusCode)
		}
	}
}
