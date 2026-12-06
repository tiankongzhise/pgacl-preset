// pgacl-preset：PostgreSQL 项目数据库权限自助管理工具。
package main

import (
	"crypto/rand"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"

	"github.com/tiankongzhise/pgacl-preset/internal/api"
	"github.com/tiankongzhise/pgacl-preset/internal/auth"
	"github.com/tiankongzhise/pgacl-preset/internal/config"
	"github.com/tiankongzhise/pgacl-preset/internal/keymgr"
	"github.com/tiankongzhise/pgacl-preset/internal/secrets"
	"github.com/tiankongzhise/pgacl-preset/internal/store"
)

func main() {
	// 运行日志双写 stderr + 本地文件：systemd 下 stderr 进 journal，文件始终兜底；
	// 裸跑/双击无控制台时文件是唯一留存。PGACL_LOG_PATH 可覆盖位置。
	logPath := os.Getenv("PGACL_LOG_PATH")
	if logPath == "" {
		logPath = filepath.Join(config.ExeDir(), "pgacl.log")
	}
	var lw io.Writer = os.Stderr
	if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600); err == nil {
		defer f.Close()
		lw = io.MultiWriter(os.Stderr, f)
		slog.SetDefault(slog.New(slog.NewTextHandler(lw, &slog.HandlerOptions{Level: slog.LevelInfo})))
		slog.Info("运行日志文件已开启", "path", logPath)
	} else {
		slog.SetDefault(slog.New(slog.NewTextHandler(lw, &slog.HandlerOptions{Level: slog.LevelInfo})))
		slog.Error("日志文件打开失败，仅输出到控制台", "path", logPath, "error", err)
	}
	if err := run(); err != nil {
		slog.Error("启动失败", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg := config.Load()

	// 1. 加密密钥：env 指定/默认路径加载，缺失则生成并设置环境变量
	key, generated, err := keymgr.LoadOrCreate(cfg.KeyPath)
	if err != nil {
		return err
	}
	if generated {
		abs, _ := filepath.Abs(cfg.KeyPath)
		slog.Info("已生成新加密密钥（请妥善备份，丢失则已存密码不可恢复）", "path", abs)
		// 生成场景下尽力持久化；env 本就显式设置时无需处理
		keymgr.EnsureEnv(cfg.KeyPath, !cfg.KeyFromEnv)
	} else if !cfg.KeyFromEnv {
		// 默认路径回退命中：进程内设置，保持行为一致
		keymgr.EnsureEnv(cfg.KeyPath, false)
	}

	cipher, err := secrets.New(key)
	if err != nil {
		return fmt.Errorf("初始化加密组件失败: %w", err)
	}

	// 2. SQLite
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return fmt.Errorf("打开数据库失败: %w", err)
	}
	defer st.Close()

	// 3. 管理员账号：无存档则建；PGACL_ADMIN_PASSWORD 设置时视为重置
	if err := ensureAdmin(st, cfg); err != nil {
		return err
	}

	// 4. HTTP
	srv := api.NewServer(st, cipher, cfg.WebDir, cfg.CADir)
	slog.Info("启动 HTTP 服务", "addr", cfg.Addr, "web_dir", cfg.WebDir, "db", cfg.DBPath)
	return http.ListenAndServe(cfg.Addr, srv.Handler())
}

func ensureAdmin(st *store.Store, cfg config.Config) error {
	has, err := st.HasAnyUser()
	if err != nil {
		return err
	}
	if cfg.AdminPassword != "" {
		hash, err := auth.HashPassword(cfg.AdminPassword)
		if err != nil {
			return err
		}
		if has {
			if err := st.UpdateUserPassword(cfg.AdminUser, hash); err != nil {
				return fmt.Errorf("重置管理员密码失败: %w", err)
			}
			slog.Info("已按 PGACL_ADMIN_PASSWORD 重置管理员密码", "user", cfg.AdminUser)
		} else {
			if err := st.CreateUser(cfg.AdminUser, hash); err != nil {
				return fmt.Errorf("创建管理员失败: %w", err)
			}
			slog.Info("已按 PGACL_ADMIN_PASSWORD 创建管理员", "user", cfg.AdminUser)
		}
		return nil
	}
	if has {
		return nil
	}
	// 首次启动且无环境变量：生成随机密码，仅控制台打印一次
	pw, err := genInitialPassword()
	if err != nil {
		return err
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	if err := st.CreateUser(cfg.AdminUser, hash); err != nil {
		return fmt.Errorf("创建管理员失败: %w", err)
	}
	fmt.Fprintf(os.Stderr, "\n==================== 初始管理员凭据（仅显示一次） ====================\n"+
		"  用户名: %s\n  密码:   %s\n"+
		"  请立即登录并修改。遗忘后可用环境变量 PGACL_ADMIN_PASSWORD 重启重置。\n"+
		"====================================================================\n\n", cfg.AdminUser, pw)
	return nil
}

func genInitialPassword() (string, error) {
	const alphabet = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKMNPQRSTUVWXYZ23456789"
	buf := make([]byte, 16)
	rnd := make([]byte, 16)
	if _, err := rand.Read(rnd); err != nil {
		return "", err
	}
	for i := range buf {
		buf[i] = alphabet[int(rnd[i])%len(alphabet)]
	}
	return string(buf), nil
}
