// pgprobe 一次性诊断：按凭据名称组合尝试连接，输出哪个凭据的哪个字段组合可用。
// 永不输出密码内容，只用「凭据名.字段.编码」指代。
//go:build windows

package main

import (
	"database/sql"
	"fmt"
	"strings"
	"unicode/utf16"

	"github.com/danieljoos/wincred"
	_ "github.com/lib/pq"
)

// decodeVariants 给出凭据 blob 的多种可能解码（Windows 凭据常见 UTF-8/UTF-16LE 两种写法）。
func decodeVariants(blob []byte) map[string]string {
	out := map[string]string{}
	out["utf8"] = strings.TrimRight(string(blob), "\x00")
	// UTF-16LE：偶数字节且奇数位多为 0（ASCII 范围密码的典型特征）
	if len(blob)%2 == 0 && len(blob) >= 2 {
		u16 := make([]uint16, len(blob)/2)
		asciiLike := true
		for i := 0; i < len(blob); i += 2 {
			u16[i/2] = uint16(blob[i]) | uint16(blob[i+1])<<8
		}
		s := string(utf16.Decode(u16))
		s = strings.TrimRight(s, "\x00")
		for _, r := range s {
			if r > 127 {
				asciiLike = false
				break
			}
		}
		if asciiLike && s != out["utf8"] {
			out["utf16le"] = s
		}
	}
	return out
}

func blobStructure(blob []byte) string {
	nul := 0
	for _, b := range blob {
		if b == 0 {
			nul++
		}
	}
	return fmt.Sprintf("len=%d nul字节=%d", len(blob), nul)
}

func main() {
	names := []string{"aliyun-pgsql", "aliyun_mysql"}
	type entry struct {
		name string
		user string
		blob []byte
	}
	var entries []entry
	for _, n := range names {
		c, err := wincred.GetGenericCredential(n)
		if err != nil {
			fmt.Printf("凭据 %s 读取失败: %v\n", n, err)
			continue
		}
		entries = append(entries, entry{n, c.UserName, c.CredentialBlob})
		fmt.Printf("凭据 %s: username(len=%d) blob(%s)\n", n, len(c.UserName), blobStructure(c.CredentialBlob))
	}
	if len(entries) == 0 {
		fmt.Println("无可用凭据")
		return
	}

	var hosts []string
	for _, e := range entries {
		if strings.Contains(e.user, ".") {
			hosts = append(hosts, e.user)
		}
	}
	if len(hosts) == 0 {
		fmt.Println("没有 username 字段像主机名")
		return
	}
	host := hosts[0]
	fmt.Printf("主机: %s\n", host)

	// 密码候选：凭据名+编码去重
	type pwCand struct {
		label string
		val   string
	}
	var pws []pwCand
	seen := map[string]bool{}
	for _, e := range entries {
		for enc, pw := range decodeVariants(e.blob) {
			if seen[pw] || pw == "" {
				continue
			}
			seen[pw] = true
			pws = append(pws, pwCand{e.name + "." + enc, pw})
		}
	}
	fmt.Printf("密码候选 %d 种（按 凭据.编码 指代）\n", len(pws))

	users := []string{"postgres"}
	for _, e := range entries {
		if !strings.Contains(e.user, ".") && e.user != "postgres" {
			users = append(users, e.user)
		}
	}

	fmt.Println("开始组合探测：")
	found := false
	for _, u := range users {
		for _, p := range pws {
			dsn := fmt.Sprintf("host=%s port=5432 user=%s password=%s dbname=postgres sslmode=prefer connect_timeout=8",
				host, u, p.val)
			db, err := sql.Open("postgres", dsn)
			if err != nil {
				continue
			}
			err = db.Ping()
			if err == nil {
				var version string
				db.QueryRow(`SHOW server_version`).Scan(&version)
				fmt.Printf("  ✔ 成功: user=%s + %s（PostgreSQL %s）\n", u, p.label, version)
				found = true
				db.Close()
			} else {
				msg := err.Error()
				if i := strings.IndexByte(msg, '\n'); i >= 0 {
					msg = msg[:i]
				}
				fmt.Printf("  ✘ user=%s + %s: %s\n", u, p.label, msg)
			}
			db.Close()
		}
	}
	if !found {
		fmt.Println("所有组合均失败。")
	}
}
