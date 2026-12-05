// ghprotect 核验/应用 pgacl-preset 的 GitHub main branch protection。
// token 只从 Windows 凭据管理器 github-tk 读取，永不打印。
//go:build windows

package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"unicode/utf16"

	"github.com/danieljoos/wincred"
)

const (
	defaultOwner  = "tiankongzhise"
	defaultRepo   = "pgacl-preset"
	defaultBranch = "main"
	requiredCheck = "verify"
)

func decodeVariants(blob []byte) []string {
	out := []string{}
	seen := map[string]bool{}
	add := func(s string) {
		s = strings.TrimRight(s, "\x00")
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	add(string(blob))
	if len(blob)%2 == 0 && len(blob) >= 2 {
		u16 := make([]uint16, len(blob)/2)
		for i := 0; i < len(blob); i += 2 {
			u16[i/2] = uint16(blob[i]) | uint16(blob[i+1])<<8
		}
		add(string(utf16.Decode(u16)))
	}
	return out
}

func getToken() (string, error) {
	cred, err := wincred.GetGenericCredential("github-tk")
	if err != nil {
		return "", fmt.Errorf("读取 github-tk 凭据失败: %w", err)
	}
	for _, tok := range decodeVariants(cred.CredentialBlob) {
		req, _ := http.NewRequest("GET", "https://api.github.com/user", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Accept", "application/vnd.github+json")
		res, err := http.DefaultClient.Do(req)
		if err == nil {
			res.Body.Close()
			if res.StatusCode == 200 {
				return tok, nil
			}
		}
	}
	return "", fmt.Errorf("github-tk 凭据所有解码变体均无法通过 /user 验证")
}

func ghAPI(token, method, path string, payload any) ([]byte, int, error) {
	var body io.Reader
	if payload != nil {
		b, _ := json.Marshal(payload)
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, "https://api.github.com"+path, body)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return data, res.StatusCode, nil
}

func desiredProtection() map[string]any {
	return map[string]any{
		"required_status_checks": map[string]any{
			"strict": true,
			"checks": []map[string]any{{"context": requiredCheck}},
		},
		"enforce_admins": true,
		"required_pull_request_reviews": map[string]any{
			"dismiss_stale_reviews":           true,
			"require_code_owner_reviews":      false,
			"required_approving_review_count": 0,
		},
		"restrictions":                     nil,
		"required_linear_history":          true,
		"allow_force_pushes":               false,
		"allow_deletions":                  false,
		"block_creations":                  false,
		"required_conversation_resolution": true,
		"lock_branch":                      false,
		"allow_fork_syncing":               false,
		"required_deployments":             nil,
		"required_signatures":              false,
	}
}

func enabled(v any) bool {
	m, ok := v.(map[string]any)
	return ok && m["enabled"] == true
}

func checkProtection(doc map[string]any) []string {
	var failures []string
	rsc, ok := doc["required_status_checks"].(map[string]any)
	if !ok {
		failures = append(failures, "缺少 required_status_checks")
	} else {
		if rsc["strict"] != true {
			failures = append(failures, "required_status_checks.strict != true")
		}
		found := false
		if checks, ok := rsc["checks"].([]any); ok {
			for _, item := range checks {
				if m, ok := item.(map[string]any); ok && m["context"] == requiredCheck {
					found = true
				}
			}
		}
		if !found {
			failures = append(failures, "required_status_checks 缺少 verify")
		}
	}
	if !enabled(doc["enforce_admins"]) {
		failures = append(failures, "enforce_admins 未启用")
	}
	pr, ok := doc["required_pull_request_reviews"].(map[string]any)
	if !ok {
		failures = append(failures, "缺少 required_pull_request_reviews")
	} else {
		if n, ok := pr["required_approving_review_count"].(float64); !ok || int(n) != 0 {
			failures = append(failures, "required_approving_review_count != 0")
		}
		if pr["require_code_owner_reviews"] != false {
			failures = append(failures, "require_code_owner_reviews != false")
		}
	}
	for _, key := range []string{"required_linear_history", "required_conversation_resolution"} {
		if !enabled(doc[key]) {
			failures = append(failures, key+" 未启用")
		}
	}
	for _, key := range []string{"allow_force_pushes", "allow_deletions", "lock_branch", "required_signatures"} {
		if enabled(doc[key]) {
			failures = append(failures, key+" 不应启用")
		}
	}
	return failures
}

func main() {
	check := flag.Bool("check", false, "核验 main branch protection")
	apply := flag.Bool("apply", false, "应用期望的 main branch protection")
	owner := flag.String("owner", defaultOwner, "GitHub owner")
	repo := flag.String("repo", defaultRepo, "GitHub repo")
	branch := flag.String("branch", defaultBranch, "protected branch")
	flag.Parse()
	if !*check && !*apply {
		*check = true
	}
	if *check && *apply {
		fmt.Fprintln(os.Stderr, "-check 与 -apply 只能单选；apply 成功后会自动复核")
		os.Exit(2)
	}
	tok, err := getToken()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	path := fmt.Sprintf("/repos/%s/%s/branches/%s/protection", *owner, *repo, *branch)
	if *apply {
		data, status, err := ghAPI(tok, "PUT", path, desiredProtection())
		if err != nil || status >= 300 {
			fmt.Fprintf(os.Stderr, "apply branch protection 失败 status=%d err=%v body=%s\n", status, err, data)
			os.Exit(1)
		}
		fmt.Println("branch protection 应用请求成功；开始复核")
	}
	data, status, err := ghAPI(tok, "GET", path, nil)
	if err != nil || status != 200 {
		fmt.Fprintf(os.Stderr, "读取 branch protection 失败 status=%d err=%v body=%s\n", status, err, data)
		os.Exit(1)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		fmt.Fprintln(os.Stderr, "解析 branch protection 响应失败:", err)
		os.Exit(1)
	}
	failures := checkProtection(doc)
	if len(failures) > 0 {
		fmt.Println("branch protection 不符合预期：")
		for _, f := range failures {
			fmt.Println("-", f)
		}
		os.Exit(1)
	}
	fmt.Printf("branch protection 符合预期：%s/%s %s required_check=%s approvals=0 enforce_admins=true linear_history=true force_push/deletion disabled\n",
		*owner, *repo, *branch, requiredCheck)
}
