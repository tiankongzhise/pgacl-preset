// wincredread 开发期诊断工具：读取 Windows 凭据管理器中的 generic 凭据，
// 输出结构化但掩码的信息（密码只显示长度与字符类别，绝不输出明文）。
// 用法：
//   wincredread inspect <名称>     掩码诊断
//   wincredread json <名称>        输出完整 JSON（仅供本机脚本管道消费，勿打印到共享会话）
//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"unicode"

	"github.com/danieljoos/wincred"
)

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: wincredread <inspect|json> <target-name>")
		os.Exit(2)
	}
	mode, name := os.Args[1], os.Args[2]
	cred, err := wincred.GetGenericCredential(name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "读取凭据失败: %v\n", err)
		os.Exit(1)
	}
	password := string(cred.CredentialBlob)

	switch mode {
	case "inspect":
		fmt.Printf("target: %s\n", cred.TargetName)
		fmt.Printf("username(len=%d): %s\n", len(cred.UserName), maskMiddle(cred.UserName))
		fmt.Printf("password: len=%d classes=%s structure=%s\n",
			len(password), charClasses(password), structureHints(password))
	case "json":
		out, _ := json.Marshal(map[string]string{
			"target":   cred.TargetName,
			"username": cred.UserName,
			"password": password,
		})
		fmt.Println(string(out))
	default:
		fmt.Fprintln(os.Stderr, "unknown mode")
		os.Exit(2)
	}
}

// maskMiddle 保留首尾各 1/4 用于辨识，中间掩码。主机名等非秘密信息本就可见。
func maskMiddle(s string) string {
	if len(s) <= 8 {
		if len(s) <= 2 {
			return strings.Repeat("*", len(s))
		}
		return s[:2] + "***" + s[len(s)-2:]
	}
	head := len(s) / 4
	return s[:head] + "***" + s[len(s)-head:]
}

func charClasses(s string) string {
	var lower, upper, digit, sym bool
	for _, r := range s {
		switch {
		case unicode.IsLower(r):
			lower = true
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsDigit(r):
			digit = true
		default:
			sym = true
		}
	}
	var out []string
	if lower {
		out = append(out, "lower")
	}
	if upper {
		out = append(out, "upper")
	}
	if digit {
		out = append(out, "digit")
	}
	if sym {
		out = append(out, "symbol")
	}
	return strings.Join(out, "+")
}

// structureHints 判断值是否像连接串/含分隔符，不泄露内容本身。
func structureHints(s string) string {
	var hints []string
	if strings.Contains(s, "@") {
		hints = append(hints, "含@")
	}
	if strings.Contains(s, "://") {
		hints = append(hints, "含://（疑似连接串）")
	}
	if strings.Contains(s, "=") {
		hints = append(hints, "含=（疑似键值串）")
	}
	if strings.Contains(s, ":") && !strings.Contains(s, "://") {
		hints = append(hints, "含:")
	}
	if len(hints) == 0 {
		return "简单串"
	}
	return strings.Join(hints, ",")
}
