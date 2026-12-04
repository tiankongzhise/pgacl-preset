// ghsetup 一次性工具：用 Windows 凭据管理器中的 github-tk token 调用 GitHub API。
// token 从凭据读取直接用于请求，永不打印。支持 UTF-8/UTF-16LE 两种 blob 解码自动探测。
//
// 用法：
//   ghsetup create-repo <owner/repo> [--public]   创建仓库（默认私有）
//   ghsetup whoami                                 验证 token 并打印登录名
//go:build windows

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"unicode/utf16"

	"github.com/danieljoos/wincred"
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
	// 逐个解码变体验证，返回首个可用的
	for _, tok := range decodeVariants(cred.CredentialBlob) {
		if _, status, err := ghAPI(tok, "GET", "/user", nil); err == nil && status == 200 {
			return tok, nil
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

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: ghsetup <create-repo|whoami> ...")
		os.Exit(2)
	}
	token, err := getToken()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	switch os.Args[1] {
	case "whoami":
		data, status, err := ghAPI(token, "GET", "/user", nil)
		if err != nil || status != 200 {
			fmt.Fprintf(os.Stderr, "whoami 失败 status=%d err=%v\n", status, err)
			os.Exit(1)
		}
		var u struct {
			Login string `json:"login"`
		}
		json.Unmarshal(data, &u)
		fmt.Println("token 有效，登录名:", u.Login)
	case "api":
		// api <GET路径> 通用只读查询，原样输出响应体（仅用于本机脚本消费）
		if len(os.Args) < 3 {
			fmt.Fprintln(os.Stderr, "用法: ghsetup api <路径，如 /repos/o/r/actions/runs>")
			os.Exit(2)
		}
		data, status, err := ghAPI(token, "GET", os.Args[2], nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, "api 失败 err=%v\n", err)
			os.Exit(1)
		}
		if status >= 300 {
			fmt.Fprintf(os.Stderr, "api status=%d body=%s\n", status, data)
			os.Exit(1)
		}
		fmt.Println(string(data))

	case "create-repo":
		if len(os.Args) < 3 {
			fmt.Fprintln(os.Stderr, "usage: ghsetup create-repo <owner/repo> [--public]")
			os.Exit(2)
		}
		parts := strings.SplitN(os.Args[2], "/", 2)
		if len(parts) != 2 {
			fmt.Fprintln(os.Stderr, "仓库名须为 owner/repo 形态")
			os.Exit(2)
		}
		private := true
		for _, a := range os.Args[3:] {
			if a == "--public" {
				private = false
			}
		}
		payload := map[string]any{
			"name":        parts[1],
			"private":     private,
			"description": "PostgreSQL 项目数据库权限自助管理工具（正向授权，一个项目一个库）",
			"has_issues":  true,
			"has_wiki":    false,
		}
		// 先查是否已存在
		_, status, _ := ghAPI(token, "GET", "/repos/"+os.Args[2], nil)
		if status == 200 {
			fmt.Println("仓库已存在，跳过创建:", os.Args[2])
			return
		}
		visibility := "private"
		if !private {
			visibility = "public"
		}
		data, status, err := ghAPI(token, "POST", "/user/repos", payload)
		if err != nil {
			fmt.Fprintln(os.Stderr, "创建请求失败:", err)
			os.Exit(1)
		}
		if status == 201 {
			fmt.Printf("仓库创建成功（%s）: %s\n", visibility, os.Args[2])
			return
		}
		var e struct {
			Message string `json:"message"`
		}
		json.Unmarshal(data, &e)
		fmt.Fprintf(os.Stderr, "创建失败 status=%d: %s\n", status, e.Message)
		os.Exit(1)

	default:
		fmt.Fprintln(os.Stderr, "unknown command")
		os.Exit(2)
	}
}
