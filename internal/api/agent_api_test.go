package api

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tiankongzhise/pgacl-preset/internal/store"
)

func loginAdmin(t *testing.T, srvURL string, c *http.Client) {
	t.Helper()
	res, err := c.Post(srvURL+"/api/login", "application/json",
		strings.NewReader(`{"username":"admin","password":"testpass123"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("登录失败: %d", res.StatusCode)
	}
}

func createPresetForAgentTest(t *testing.T, srvURL string, c *http.Client) int64 {
	t.Helper()
	res, err := c.Post(srvURL+"/api/presets", "application/json", strings.NewReader(
		`{"name":"agent-test","host":"127.0.0.1","port":1,"superuser":"postgres","password":"secretpw"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("创建 preset 失败: %d %s", res.StatusCode, b)
	}
	var out struct {
		ID int64 `json:"id"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out.ID
}

func createAgentTokenAPI(t *testing.T, srvURL string, c *http.Client, presetID int64, minutes int, project string) (int64, string) {
	t.Helper()
	body := `{"preset_id":` + jsonNumber(presetID) + `,"expires_in_minutes":` + jsonNumber(int64(minutes)) +
		`,"project_name":` + jsonString(project) + `,"note":"test"}`
	res, err := c.Post(srvURL+"/api/agent-tokens", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("创建 token 失败: %d %s", res.StatusCode, b)
	}
	var out struct {
		ID    int64  `json:"id"`
		Token string `json:"token"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.Token, "pgacl_at_") {
		t.Fatalf("token 前缀异常: %q", out.Token)
	}
	return out.ID, out.Token
}

func jsonNumber(v int64) string  { return strconv.FormatInt(v, 10) }
func jsonString(s string) string { b, _ := json.Marshal(s); return string(b) }

func postWithBearer(srvURL, path, token, body string) (*http.Response, error) {
	req, err := http.NewRequest("POST", srvURL+path, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return http.DefaultClient.Do(req)
}

func TestAgentContractPublicAndNoInternalState(t *testing.T) {
	srv, _ := setup(t)
	c := client(t)
	loginAdmin(t, srv.URL, c)
	createPresetForAgentTest(t, srv.URL, c)

	res, err := http.Get(srv.URL + "/api/agent/contract")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("公开契约应 200，实际 %d", res.StatusCode)
	}
	text := string(b)
	for _, leaked := range []string{"agent-test", "127.0.0.1", "secretpw"} {
		if strings.Contains(text, leaked) {
			t.Fatalf("契约泄露内部状态 %q", leaked)
		}
	}
	for _, want := range []string{"contract_version", "/api/agent/provision", "/api/agent/feedback", "custom_accounts"} {
		if !strings.Contains(text, want) {
			t.Fatalf("契约缺少 %q", want)
		}
	}
}

func TestAgentTokenAdminAPI(t *testing.T) {
	srv, st := setup(t)
	c := client(t)
	res, err := c.Get(srv.URL + "/api/agent-tokens")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("token 管理未登录应 401，实际 %d", res.StatusCode)
	}
	loginAdmin(t, srv.URL, c)
	presetID := createPresetForAgentTest(t, srv.URL, c)

	for _, minutes := range []int{9, 121} {
		res, err = c.Post(srv.URL+"/api/agent-tokens", "application/json", strings.NewReader(
			`{"preset_id":1,"expires_in_minutes":`+jsonNumber(int64(minutes))+`}`))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Fatalf("有效期 %d 应 400，实际 %d", minutes, res.StatusCode)
		}
	}

	id, plaintext := createAgentTokenAPI(t, srv.URL, c, presetID, 10, "demo")
	res, err = c.Get(srv.URL + "/api/agent-tokens")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("列表应 200，实际 %d", res.StatusCode)
	}
	if strings.Contains(string(b), plaintext) || strings.Contains(string(b), "token_hash") {
		t.Fatal("token 列表泄露明文或 hash")
	}
	var tokenList []struct {
		ID             int64  `json:"id"`
		Status         string `json:"status"`
		UsageStatus    string `json:"usage_status"`
		ValidityStatus string `json:"validity_status"`
	}
	if err := json.Unmarshal(b, &tokenList); err != nil {
		t.Fatal(err)
	}
	if len(tokenList) != 1 || tokenList[0].ID != id {
		t.Fatalf("token 列表内容异常: %+v", tokenList)
	}
	if tokenList[0].Status != "active" || tokenList[0].UsageStatus != "unused" || tokenList[0].ValidityStatus != "valid" {
		t.Fatalf("active token 状态维度异常: %+v", tokenList[0])
	}
	tok, err := st.GetAgentToken(id)
	if err != nil {
		t.Fatal(err)
	}
	if tok.TokenHash == plaintext || !strings.HasPrefix(tok.TokenHash, "") || len(tok.TokenHash) != 64 {
		t.Fatal("SQLite 未按 SHA-256 hash 保存 token")
	}

	res, err = c.Post(srv.URL+"/api/agent-tokens/"+jsonNumber(id)+"/revoke", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("吊销 active token 应 200，实际 %d", res.StatusCode)
	}
	res, err = c.Get(srv.URL + "/api/agent-tokens")
	if err != nil {
		t.Fatal(err)
	}
	b, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("吊销后列表应 200，实际 %d", res.StatusCode)
	}
	if err := json.Unmarshal(b, &tokenList); err != nil {
		t.Fatal(err)
	}
	if len(tokenList) != 1 || tokenList[0].UsageStatus != "unused" || tokenList[0].ValidityStatus != "revoked" {
		t.Fatalf("revoked token 状态维度异常: %+v", tokenList)
	}
	res, err = c.Post(srv.URL+"/api/agent-tokens/"+jsonNumber(id)+"/revoke", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusConflict {
		t.Fatalf("重复吊销应 409，实际 %d", res.StatusCode)
	}
}

func TestAgentTokenStatusDimensions(t *testing.T) {
	now := time.Now().UTC()
	future := now.Add(time.Hour)
	past := now.Add(-time.Hour)
	nullTime := func(tm time.Time) sql.NullTime {
		return sql.NullTime{Time: tm, Valid: true}
	}
	cases := []struct {
		name         string
		token        store.AgentToken
		wantStatus   string
		wantUsage    string
		wantValidity string
	}{
		{name: "active unused", token: store.AgentToken{ExpiresAt: future}, wantStatus: "active", wantUsage: "unused", wantValidity: "valid"},
		{name: "used still valid", token: store.AgentToken{ExpiresAt: future, UsedAt: nullTime(now)}, wantStatus: "used", wantUsage: "used", wantValidity: "valid"},
		{name: "expired unused", token: store.AgentToken{ExpiresAt: past}, wantStatus: "expired", wantUsage: "unused", wantValidity: "expired"},
		{name: "used expired", token: store.AgentToken{ExpiresAt: past, UsedAt: nullTime(now.Add(-2 * time.Hour))}, wantStatus: "used", wantUsage: "used", wantValidity: "expired"},
		{name: "revoked expired", token: store.AgentToken{ExpiresAt: past, RevokedAt: nullTime(now)}, wantStatus: "revoked", wantUsage: "unused", wantValidity: "revoked"},
		{name: "used revoked", token: store.AgentToken{ExpiresAt: future, UsedAt: nullTime(now), RevokedAt: nullTime(now)}, wantStatus: "revoked", wantUsage: "used", wantValidity: "revoked"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := toAgentTokenOut(&tc.token)
			if out.Status != tc.wantStatus || out.UsageStatus != tc.wantUsage || out.ValidityStatus != tc.wantValidity {
				t.Fatalf("状态维度错误: got status=%s usage=%s validity=%s, want %s/%s/%s",
					out.Status, out.UsageStatus, out.ValidityStatus, tc.wantStatus, tc.wantUsage, tc.wantValidity)
			}
		})
	}
}

func TestAgentProvisionValidationDoesNotConsumeToken(t *testing.T) {
	srv, st := setup(t)
	c := client(t)
	loginAdmin(t, srv.URL, c)
	presetID := createPresetForAgentTest(t, srv.URL, c)
	tokenID, plaintext := createAgentTokenAPI(t, srv.URL, c, presetID, 30, "fixeddemo")

	res, err := postWithBearer(srv.URL, "/api/agent/provision", plaintext,
		`{"project_name":"other","access_request":{"admin":true}}`)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("固定项目名不一致应 400，实际 %d", res.StatusCode)
	}
	tok, err := st.GetAgentToken(tokenID)
	if err != nil {
		t.Fatal(err)
	}
	if tok.UsedAt.Valid {
		t.Fatal("请求校验失败不应消耗 token")
	}

	res, err = postWithBearer(srv.URL, "/api/agent/provision", plaintext,
		`{"project_name":"fixeddemo","access_request":{"custom_accounts":[{"label":"app"}]}}`)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("custom account 缺少 default_grants 应 400，实际 %d", res.StatusCode)
	}
	tok, err = st.GetAgentToken(tokenID)
	if err != nil {
		t.Fatal(err)
	}
	if tok.UsedAt.Valid {
		t.Fatal("access_request 校验失败不应消耗 token")
	}

	res, err = postWithBearer(srv.URL, "/api/agent/provision", plaintext,
		`{"project_name":"fixeddemo","access_request":{"admin":true}}`)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusInternalServerError {
		t.Fatalf("PG 不可用时应 500，实际 %d", res.StatusCode)
	}
	tok, err = st.GetAgentToken(tokenID)
	if err != nil {
		t.Fatal(err)
	}
	if !tok.UsedAt.Valid {
		t.Fatal("通过校验的首次 provisioning 即使 PG 失败也应消耗 token")
	}

	res, err = postWithBearer(srv.URL, "/api/agent/provision", plaintext,
		`{"project_name":"fixeddemo","access_request":{"admin":true}}`)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusGone {
		t.Fatalf("重复使用 token 应 410，实际 %d", res.StatusCode)
	}
}

func TestAgentFeedbackAPI(t *testing.T) {
	srv, st := setup(t)
	c := client(t)
	loginAdmin(t, srv.URL, c)
	presetID := createPresetForAgentTest(t, srv.URL, c)
	tokenID, plaintext := createAgentTokenAPI(t, srv.URL, c, presetID, 30, "")

	res, err := postWithBearer(srv.URL, "/api/agent/feedback", plaintext,
		`{"requester":"devin","missing_capability":"existing_table_grants","need":"需要既有表授权","context":"contract 不支持"}`)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("active token feedback 应 201，实际 %d: %s", res.StatusCode, b)
	}

	if _, err := st.ConsumeAgentToken(tokenID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	res, err = postWithBearer(srv.URL, "/api/agent/feedback", plaintext,
		`{"missing_capability":"x","need":"used token 仍可反馈"}`)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("已用于 provisioning 但未过期 token 应可 feedback，实际 %d", res.StatusCode)
	}

	res, err = c.Get(srv.URL + "/api/agent-feedback")
	if err != nil {
		t.Fatal(err)
	}
	b, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.Contains(string(b), "existing_table_grants") {
		t.Fatalf("feedback 列表异常 %d %s", res.StatusCode, b)
	}

	res, err = c.Post(srv.URL+"/api/agent-feedback/1/status", "application/json", strings.NewReader(`{"status":"rejected"}`))
	if err == nil {
		res.Body.Close()
	}
	if res == nil || res.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST status 不应可用，实际 %v", res.StatusCode)
	}
	req, _ := http.NewRequest("PUT", srv.URL+"/api/agent-feedback/1/status", strings.NewReader(`{"status":"rejected"}`))
	req.Header.Set("Content-Type", "application/json")
	res, err = c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("rejected 无理由应 400，实际 %d", res.StatusCode)
	}
	req, _ = http.NewRequest("PUT", srv.URL+"/api/agent-feedback/1/status", strings.NewReader(`{"status":"rejected","rejection_reason":"暂不支持"}`))
	req.Header.Set("Content-Type", "application/json")
	res, err = c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("rejected 有理由应 200，实际 %d", res.StatusCode)
	}
	items, err := st.ListAgentFeedback(10)
	if err != nil {
		t.Fatal(err)
	}
	var first *store.AgentFeedback
	for _, item := range items {
		if item.ID == 1 {
			first = item
		}
	}
	if first == nil || first.Status != "rejected" || first.ResolutionReason != "暂不支持" || first.ResolvedBy != "admin" || !first.ResolvedAt.Valid {
		t.Fatalf("feedback 处理结果异常: %+v", first)
	}

	req, _ = http.NewRequest("PUT", srv.URL+"/api/agent-feedback/2/status", strings.NewReader(`{"status":"valid"}`))
	req.Header.Set("Content-Type", "application/json")
	res, err = c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("pending feedback 标记 valid 应 200，实际 %d", res.StatusCode)
	}
	req, _ = http.NewRequest("PUT", srv.URL+"/api/agent-feedback/2/status", strings.NewReader(`{"status":"valid"}`))
	req.Header.Set("Content-Type", "application/json")
	res, err = c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusConflict {
		t.Fatalf("重复处理 feedback 应 409，实际 %d", res.StatusCode)
	}
}

func TestAgentProvisionAuthFailuresAndRateLimit(t *testing.T) {
	srv, st := setup(t)
	c := client(t)
	loginAdmin(t, srv.URL, c)
	presetID := createPresetForAgentTest(t, srv.URL, c)
	_, revokedToken := createAgentTokenAPI(t, srv.URL, c, presetID, 30, "")
	tokens, err := st.ListAgentTokens()
	if err != nil || len(tokens) == 0 {
		t.Fatal(err)
	}
	if err := st.RevokeAgentToken(tokens[0].ID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	res, err := postWithBearer(srv.URL, "/api/agent/provision", revokedToken,
		`{"project_name":"demo","access_request":{"admin":true}}`)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("吊销 token provisioning 应 403，实际 %d", res.StatusCode)
	}

	expiredPlain := "pgacl_at_expired-test"
	_, err = st.CreateAgentToken(&store.AgentToken{
		PresetID: presetID, PresetName: "agent-test", TokenHash: hashAgentToken(expiredPlain),
		CreatedBy: "admin", ExpiresAt: time.Now().UTC().Add(-time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err = postWithBearer(srv.URL, "/api/agent/provision", expiredPlain,
		`{"project_name":"demo","access_request":{"admin":true}}`)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusGone {
		t.Fatalf("过期 token provisioning 应 410，实际 %d", res.StatusCode)
	}
}

func TestAgentAuthFailureRateLimit(t *testing.T) {
	srv, _ := setup(t)
	body := `{"project_name":"demo","access_request":{"admin":true}}`
	for i := 1; i <= 11; i++ {
		res, err := postWithBearer(srv.URL, "/api/agent/provision", "pgacl_at_unknown", body)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		want := http.StatusUnauthorized
		if i == 11 {
			want = http.StatusTooManyRequests
		}
		if res.StatusCode != want {
			t.Fatalf("第 %d 次失败应 %d，实际 %d", i, want, res.StatusCode)
		}
	}
}
