package api

import (
	"bytes"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const maxCAPEMBytes = 1 << 20 // 1 MiB

// normalizeCAPEM 把 CRLF/CR 行尾归一化为 LF，兼容 Windows 下载或编辑后的 PEM。
func normalizeCAPEM(data string) string {
	data = strings.ReplaceAll(data, "\r\n", "\n")
	return strings.ReplaceAll(data, "\r", "\n")
}

// validateCAPEM 校验上传内容是至少含一个可解析 X.509 证书的 PEM。
// CA 链文件通常含多个 CERTIFICATE block；出现私钥等其他 block 时拒绝，避免误传秘密材料。
func validateCAPEM(data string) error {
	if len(data) == 0 {
		return errors.New("CA PEM 不能为空")
	}
	if len(data) > maxCAPEMBytes {
		return errors.New("CA PEM 不能超过 1 MiB")
	}
	rest := bytes.TrimSpace([]byte(data))
	count := 0
	for len(rest) > 0 {
		if !bytes.HasPrefix(rest, []byte("-----BEGIN ")) {
			return errors.New("PEM 内容包含非 PEM 文本")
		}
		block, next := pem.Decode(rest)
		if block == nil {
			return errors.New("PEM block 格式不完整")
		}
		if block.Type != "CERTIFICATE" {
			return fmt.Errorf("PEM 包含非证书 block：%s", block.Type)
		}
		if _, err := x509.ParseCertificate(block.Bytes); err != nil {
			return fmt.Errorf("X.509 证书解析失败：%w", err)
		}
		count++
		rest = bytes.TrimSpace(next)
	}
	if count == 0 {
		return errors.New("PEM 中没有 CERTIFICATE block")
	}
	return nil
}

// writeManagedCA 在受管目录内用随机文件名原子落盘。用户原始文件名绝不参与路径拼接。
func writeManagedCA(caDir, data string) (string, error) {
	if err := os.MkdirAll(caDir, 0700); err != nil {
		return "", err
	}
	if err := os.Chmod(caDir, 0700); err != nil {
		return "", err
	}
	var rnd [16]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return "", err
	}
	finalPath := filepath.Join(caDir, fmt.Sprintf("ca-%x.pem", rnd[:]))
	tmp, err := os.CreateTemp(caDir, ".tmp-ca-*")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if _, err := tmp.WriteString(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return "", err
	}
	if err := os.Rename(tmpName, finalPath); err != nil {
		cleanup()
		return "", err
	}
	return finalPath, nil
}

// managedCAPath 判断 path 是否位于受管 CA 目录内。只做词法/绝对路径判断；
// caDir 本身由部署者控制，管理员不应把它指向含敏感文件的目录。
func managedCAPath(caDir, path string) bool {
	if path == "" {
		return false
	}
	absDir, err := filepath.Abs(caDir)
	if err != nil {
		return false
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	if runtime.GOOS == "windows" {
		absDir = strings.ToLower(absDir)
		absPath = strings.ToLower(absPath)
	}
	rel, err := filepath.Rel(absDir, absPath)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(absA), filepath.Clean(absB))
	}
	return filepath.Clean(absA) == filepath.Clean(absB)
}

func removeManagedCA(caDir, path string) {
	if !managedCAPath(caDir, path) {
		return
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("受管 CA 文件删除失败", "path", path, "error", err)
	}
}
