// Package config 加载 PGACL_* 环境变量配置。
package config

import (
	"os"
	"path/filepath"
)

type Config struct {
	Addr          string // 监听地址
	DBPath        string // SQLite 路径
	WebDir        string // 前端目录
	CADir         string // 受管 CA 文件目录
	KeyPath       string // PEM 密钥路径（可能尚不存在，由 keymgr 处理）
	KeyFromEnv    bool   // PGACL_KEY_PATH 是否显式设置
	AdminUser     string
	AdminPassword string // 非空则启动时创建/重置管理员密码
}

// ExeDir 返回可执行文件所在目录；失败时退回当前工作目录。
func ExeDir() string {
	exe, err := os.Executable()
	if err != nil {
		wd, werr := os.Getwd()
		if werr != nil {
			return "."
		}
		return wd
	}
	return filepath.Dir(exe)
}

func Load() Config {
	exeDir := ExeDir()
	keyPath := os.Getenv("PGACL_KEY_PATH")
	keyFromEnv := keyPath != ""
	if keyPath == "" {
		keyPath = filepath.Join(exeDir, "pgacl.pem")
	}
	dbPath := os.Getenv("PGACL_DB_PATH")
	if dbPath == "" {
		dbPath = filepath.Join(exeDir, "pgacl.db")
	}
	caDir := os.Getenv("PGACL_CA_DIR")
	if caDir == "" {
		caDir = filepath.Join(exeDir, "ca")
	}
	if abs, err := filepath.Abs(caDir); err == nil {
		caDir = abs
	}
	webDir := os.Getenv("PGACL_WEB_DIR")
	if webDir == "" {
		candidate := filepath.Join(exeDir, "web")
		if st, err := os.Stat(candidate); err == nil && st.IsDir() {
			webDir = candidate
		} else {
			webDir = "web" // 开发期 go run 退回工作目录
		}
	}
	addr := os.Getenv("PGACL_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	adminUser := os.Getenv("PGACL_ADMIN_USER")
	if adminUser == "" {
		adminUser = "admin"
	}
	return Config{
		Addr:          addr,
		DBPath:        dbPath,
		WebDir:        webDir,
		CADir:         caDir,
		KeyPath:       keyPath,
		KeyFromEnv:    keyFromEnv,
		AdminUser:     adminUser,
		AdminPassword: os.Getenv("PGACL_ADMIN_PASSWORD"),
	}
}
