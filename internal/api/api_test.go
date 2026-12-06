package api

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tiankongzhise/pgacl-preset/internal/auth"
	"github.com/tiankongzhise/pgacl-preset/internal/secrets"
	"github.com/tiankongzhise/pgacl-preset/internal/store"
)

func setup(t *testing.T) (*httptest.Server, *store.Store) {
	t.Helper()
	srv, st, _ := setupCA(t)
	return srv, st
}

func setupCA(t *testing.T) (*httptest.Server, *store.Store, string) {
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
	caDir := t.TempDir() + "/ca"
	srv := httptest.NewServer(NewServer(st, cipher, t.TempDir(), caDir).Handler())
	t.Cleanup(func() { srv.Close(); st.Close() })
	return srv, st, caDir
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

func testCAPEM(t *testing.T, cn string) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(time.Now().UnixNano()),
		Subject:               pkix.Name{CommonName: cn},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func loginTestClient(t *testing.T, srv *httptest.Server) *http.Client {
	t.Helper()
	c := client(t)
	res, err := c.Post(srv.URL+"/api/login", "application/json",
		strings.NewReader(`{"username":"admin","password":"testpass123"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("登录应 200，实际 %d", res.StatusCode)
	}
	return c
}

func doJSONReq(t *testing.T, c *http.Client, method, url string, payload map[string]any) (*http.Response, map[string]any) {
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
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res, out
}

func basePresetPayload(pemText string) map[string]any {
	payload := map[string]any{
		"name": "caup", "host": "127.0.0.1", "port": 5432, "superuser": "postgres",
		"password": "secretpw", "maintenance_db": "postgres", "sslmode": "verify-full",
		"sslrootcert": "", "db_prefix": "pgacl_",
	}
	if pemText != "" {
		payload["sslrootcert_pem"] = pemText
	}
	return payload
}

func TestPresetCAUploadLifecycle(t *testing.T) {
	srv, st, caDir := setupCA(t)
	c := loginTestClient(t, srv)
	pem1 := testCAPEM(t, "one")
	pem2 := testCAPEM(t, "two")

	payload := basePresetPayload(pem1)
	payload["sslrootcert"] = "/tmp/manual-ca.pem" // 上传内容应优先于手动路径
	res, created := doJSONReq(t, c, http.MethodPost, srv.URL+"/api/presets", payload)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("上传创建应 201，实际 %d: %#v", res.StatusCode, created)
	}
	if _, ok := created["sslrootcert_pem"]; ok {
		t.Fatal("响应回显 sslrootcert_pem")
	}
	if _, ok := created["password"]; ok {
		t.Fatal("响应泄露 password")
	}
	path1, _ := created["sslrootcert"].(string)
	if path1 == "" || filepath.Dir(path1) != filepath.Clean(caDir) {
		t.Fatalf("受管路径异常: %q, caDir %q", path1, caDir)
	}
	b, err := os.ReadFile(path1)
	if err != nil || string(b) != pem1 {
		t.Fatalf("受管文件内容与上传不一致 err=%v", err)
	}
	audits, err := st.ListAudit(20, "", "")
	if err != nil {
		t.Fatal(err)
	}
	foundUpload := false
	for _, row := range audits {
		if strings.Contains(row.Detail, "BEGIN CERTIFICATE") {
			t.Fatal("审计详情泄露 PEM 内容")
		}
		if row.Action == "upload_preset_ca" {
			foundUpload = true
		}
	}
	if !foundUpload {
		t.Fatal("缺少 upload_preset_ca 审计")
	}
	id := int(created["id"].(float64))

	// 替换上传：新路径生效，旧受管文件删除。
	payload["password"] = ""
	payload["sslrootcert"] = path1
	payload["sslrootcert_pem"] = pem2
	res, updated := doJSONReq(t, c, http.MethodPut, srv.URL+"/api/presets/"+strconv.Itoa(id), payload)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("替换上传应 200，实际 %d: %#v", res.StatusCode, updated)
	}
	path2, _ := updated["sslrootcert"].(string)
	if path2 == "" || path2 == path1 {
		t.Fatalf("替换后应生成新受管路径 path1=%q path2=%q", path1, path2)
	}
	if _, err := os.Stat(path1); !os.IsNotExist(err) {
		t.Fatalf("旧受管文件应删除，stat err=%v", err)
	}
	b, err = os.ReadFile(path2)
	if err != nil || string(b) != pem2 {
		t.Fatalf("替换文件内容与上传不一致 err=%v", err)
	}

	// 清空路径：受管文件删除。
	delete(payload, "sslrootcert_pem")
	payload["sslrootcert"] = ""
	res, cleared := doJSONReq(t, c, http.MethodPut, srv.URL+"/api/presets/"+strconv.Itoa(id), payload)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("清空应 200，实际 %d: %#v", res.StatusCode, cleared)
	}
	if cleared["sslrootcert"] != "" {
		t.Fatalf("清空后路径应为空: %#v", cleared["sslrootcert"])
	}
	if _, err := os.Stat(path2); !os.IsNotExist(err) {
		t.Fatalf("清空后受管文件应删除，stat err=%v", err)
	}

	// 删除预设：受管文件也删除。
	payload["sslrootcert_pem"] = pem1
	res, recreated := doJSONReq(t, c, http.MethodPut, srv.URL+"/api/presets/"+strconv.Itoa(id), payload)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("重新上传应 200，实际 %d: %#v", res.StatusCode, recreated)
	}
	path3, _ := recreated["sslrootcert"].(string)
	req, err := http.NewRequest(http.MethodDelete, srv.URL+"/api/presets/"+strconv.Itoa(id), nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err = c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("删除预设应 200，实际 %d", res.StatusCode)
	}
	if _, err := os.Stat(path3); !os.IsNotExist(err) {
		t.Fatalf("删除预设后受管文件应删除，stat err=%v", err)
	}
}

func TestPresetCAUploadValidation(t *testing.T) {
	srv, _, caDir := setupCA(t)
	c := loginTestClient(t, srv)
	valid := testCAPEM(t, "valid")
	badDER := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("bad der")}))
	privateKey := "-----BEGIN " + "PRIVATE KEY-----\nabc\n-----END " + "PRIVATE KEY-----\n"
	cases := []struct {
		name string
		pem  string
	}{
		{"empty", ""},
		{"not pem", "hello"},
		{"trailing junk", valid + "junk"},
		{"private key", privateKey},
		{"bad x509", badDER},
		{"oversize", strings.Repeat("A", 1<<20+1)},
	}
	for i, tc := range cases {
		payload := basePresetPayload("")
		payload["name"] = "bad" + strconv.Itoa(i)
		payload["sslrootcert_pem"] = tc.pem
		res, body := doJSONReq(t, c, http.MethodPost, srv.URL+"/api/presets", payload)
		if res.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s 应 400，实际 %d: %#v", tc.name, res.StatusCode, body)
		}
	}

	// 手动路径不能指向受管目录。
	payload := basePresetPayload("")
	payload["name"] = "manual-in-managed"
	payload["sslrootcert"] = filepath.Join(caDir, "manual.pem")
	res, body := doJSONReq(t, c, http.MethodPost, srv.URL+"/api/presets", payload)
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("受管目录内手动路径应 400，实际 %d: %#v", res.StatusCode, body)
	}

	// CRLF 行尾归一化后可接受。
	payload = basePresetPayload(strings.ReplaceAll(valid, "\n", "\r\n"))

	payload["name"] = "crlf"
	res, body = doJSONReq(t, c, http.MethodPost, srv.URL+"/api/presets", payload)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("CRLF PEM 应 201，实际 %d: %#v", res.StatusCode, body)
	}
	crlfPath, _ := body["sslrootcert"].(string)
	crlfBytes, err := os.ReadFile(crlfPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(crlfBytes), "\r") {
		t.Fatal("受管 PEM 未归一化 CRLF")
	}

	// 合法证书链（两个 CERTIFICATE block）可接受。
	payload = basePresetPayload(valid + testCAPEM(t, "second"))
	payload["name"] = "chain"
	res, body = doJSONReq(t, c, http.MethodPost, srv.URL+"/api/presets", payload)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("证书链应 201，实际 %d: %#v", res.StatusCode, body)
	}
}

func TestPresetCAManualPathNotDeleted(t *testing.T) {
	srv, _, _ := setupCA(t)
	c := loginTestClient(t, srv)
	manual := filepath.Join(t.TempDir(), "manual-ca.pem")
	if err := os.WriteFile(manual, []byte(testCAPEM(t, "manual")), 0600); err != nil {
		t.Fatal(err)
	}
	payload := basePresetPayload("")
	payload["sslrootcert"] = manual
	res, created := doJSONReq(t, c, http.MethodPost, srv.URL+"/api/presets", payload)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("手动路径创建应 201，实际 %d: %#v", res.StatusCode, created)
	}
	id := int(created["id"].(float64))
	payload["password"] = ""
	payload["sslrootcert"] = ""
	res, body := doJSONReq(t, c, http.MethodPut, srv.URL+"/api/presets/"+strconv.Itoa(id), payload)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("清空手动路径应 200，实际 %d: %#v", res.StatusCode, body)
	}
	if _, err := os.Stat(manual); err != nil {
		t.Fatalf("受管目录外手动文件不得删除: %v", err)
	}
}
