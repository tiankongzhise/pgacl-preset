// Package keymgr 管理 AES-256 密钥的 PEM 文件：加载、生成、环境变量尽力持久化。
// 密钥内容永不打印、永不入日志。
package keymgr

import (
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

const (
	pemBlockType = "PGACL AES256 KEY"
	KeyLen       = 32
	EnvVar       = "PGACL_KEY_PATH"
)

// LoadOrCreate 按 path 加载密钥；文件不存在时生成并写入（0600）。
// 返回 32 字节密钥。generated 表示本次是否新生成。
func LoadOrCreate(path string) (key []byte, generated bool, err error) {
	data, err := os.ReadFile(path)
	if err == nil {
		key, err := Parse(data)
		if err != nil {
			return nil, false, fmt.Errorf("密钥文件 %s 内容无效: %w", path, err)
		}
		return key, false, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, false, fmt.Errorf("读取密钥文件失败: %w", err)
	}
	key = make([]byte, KeyLen)
	if _, err := rand.Read(key); err != nil {
		return nil, false, fmt.Errorf("生成随机密钥失败: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, false, fmt.Errorf("创建密钥目录失败: %w", err)
	}
	block := &pem.Block{Type: pemBlockType, Bytes: key}
	if err := os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
		return nil, false, fmt.Errorf("写入密钥文件失败: %w", err)
	}
	return key, true, nil
}

// Parse 解析 PEM 编码的 32 字节密钥。
func Parse(data []byte) ([]byte, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("不是有效的 PEM 文件")
	}
	if block.Type != pemBlockType {
		return nil, fmt.Errorf("PEM block 类型 %q 非预期 %q", block.Type, pemBlockType)
	}
	if len(block.Bytes) != KeyLen {
		return nil, fmt.Errorf("密钥长度 %d 非 %d 字节", len(block.Bytes), KeyLen)
	}
	return block.Bytes, nil
}

// EnsureEnv 把密钥路径设置进当前进程环境变量，并在 Windows 上用 setx 尽力持久化
// （用户级，对以后的 shell/服务生效）。持久化失败仅警告，不阻断启动——
// 因为默认路径回退机制保证下次启动仍能找到密钥。
func EnsureEnv(path string, persist bool) {
	_ = os.Setenv(EnvVar, path) // 进程内总是设置，便于子进程/排障一致
	if !persist {
		return
	}
	if runtime.GOOS == "windows" {
		abs, err := filepath.Abs(path)
		if err != nil {
			abs = path
		}
		cmd := exec.Command("setx", EnvVar, abs)
		if out, err := cmd.CombinedOutput(); err != nil {
			slog.Warn("setx 持久化环境变量失败（不影响本次运行）", "error", err, "output", string(out))
		} else {
			slog.Info("已将密钥路径持久化到用户环境变量", "var", EnvVar)
		}
	} else {
		slog.Info("请自行持久化环境变量（如写入 systemd unit 或 shell profile）",
			"var", EnvVar, "path", path)
	}
}
