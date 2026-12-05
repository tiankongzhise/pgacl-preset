// smokeclean smoke 沙箱清理工具：读取 .smoke 中的 SQLite/PEM 账本，
// 只清理其中登记的 active/error 项目对应、且带预设前缀的 PG 数据库与角色。
// 密码与密钥内容永不打印。默认只检查；显式 -clean 才执行 PG 清理。
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tiankongzhise/pgacl-preset/internal/keymgr"
	"github.com/tiankongzhise/pgacl-preset/internal/pgadmin"
	"github.com/tiankongzhise/pgacl-preset/internal/secrets"
	"github.com/tiankongzhise/pgacl-preset/internal/store"
)

type target struct {
	preset  *store.Preset
	project *store.Project
	roles   []string
}

func usage() {
	fmt.Fprintf(os.Stderr, `用法：
  smokeclean [-dir .smoke]                 只检查 smoke 账本，不做修改
  smokeclean -clean                        清理账本登记的 active/error PG 项目
  smokeclean -clean -remove-dir            PG 清理成功后删除 .smoke 目录

安全边界：-remove-dir 只允许目录名为 .smoke；缺少 pgacl.db/pgacl.pem 时拒绝自动删除。
`)
}

func main() {
	dir := flag.String("dir", ".smoke", "smoke 沙箱目录")
	clean := flag.Bool("clean", false, "执行真实 PG 清理")
	removeDir := flag.Bool("remove-dir", false, "清理成功后删除 smoke 目录")
	flag.Usage = usage
	flag.Parse()

	if *removeDir && !*clean {
		fatal("-remove-dir 必须与 -clean 同用，避免绕过 PG 清理直接删除账本")
	}
	abs, err := filepath.Abs(*dir)
	if err != nil {
		fatal("解析目录失败: %v", err)
	}
	if *removeDir && filepath.Base(abs) != ".smoke" {
		fatal("-remove-dir 只允许目录名为 .smoke，当前: %s", abs)
	}
	stInfo, err := os.Stat(abs)
	if err != nil || !stInfo.IsDir() {
		fatal("smoke 目录不存在或不是目录: %s", abs)
	}
	dbPath := filepath.Join(abs, "pgacl.db")
	keyPath := filepath.Join(abs, "pgacl.pem")
	if _, err := os.Stat(dbPath); err != nil {
		fatal("缺少 SQLite 账本 %s；无法证明 PG 对象已清理，拒绝自动删除", dbPath)
	}
	if _, err := os.Stat(keyPath); err != nil {
		fatal("缺少密钥文件 %s；无法解密 preset 凭据，拒绝自动删除", keyPath)
	}

	keyData, err := os.ReadFile(keyPath)
	if err != nil {
		fatal("读取密钥失败: %v", err)
	}
	key, err := keymgr.Parse(keyData)
	if err != nil {
		fatal("解析密钥失败: %v", err)
	}
	cipher, err := secrets.New(key)
	if err != nil {
		fatal("初始化加密器失败: %v", err)
	}
	st, err := store.Open(dbPath)
	if err != nil {
		fatal("打开 SQLite 账本失败: %v", err)
	}
	defer st.Close()

	targets, err := collectTargets(st)
	if err != nil {
		fatal("读取 smoke 账本失败: %v", err)
	}
	if len(targets) == 0 {
		fmt.Println("smoke 账本无 active/error 项目；无真实 PG 对象需要清理")
	} else {
		fmt.Printf("smoke 账本登记 %d 个待清理项目：\n", len(targets))
		for _, t := range targets {
			fmt.Printf("- project=%s db=%s status=%s roles=%s\n",
				t.project.Name, t.project.DBName, t.project.Status, strings.Join(t.roles, ","))
		}
	}
	if !*clean {
		fmt.Println("检查模式：未修改 PG、未删除目录；确需清理请显式加 -clean")
		return
	}

	failures := 0
	for _, t := range targets {
		if err := cleanupTarget(st, cipher, t); err != nil {
			failures++
			fmt.Printf("✘ 清理失败 db=%s: %v\n", t.project.DBName, oneLine(err.Error()))
		} else {
			fmt.Printf("✔ 已清理 db=%s roles=%d\n", t.project.DBName, len(t.roles))
		}
	}
	if failures > 0 {
		fatal("%d 个项目清理失败；保留 %s 作为重试账本", failures, abs)
	}

	remaining, err := collectTargets(st)
	if err != nil {
		fatal("复核 smoke 账本失败: %v", err)
	}
	if len(remaining) != 0 {
		fatal("复核仍存在 active/error 项目；保留 %s 作为重试账本", abs)
	}
	fmt.Println("真实 PG 清理复核通过：smoke 账本无 active/error 项目")

	if *removeDir {
		// Windows 上 SQLite 文件句柄会阻止删除；先显式关闭账本。
		if err := st.Close(); err != nil {
			fatal("关闭 SQLite 账本失败: %v", err)
		}
		if err := os.RemoveAll(abs); err != nil {
			fatal("删除 smoke 目录失败: %v", err)
		}
		fmt.Println("已删除 smoke 目录:", abs)
	}
}

func collectTargets(st *store.Store) ([]target, error) {
	presets, err := st.ListPresets()
	if err != nil {
		return nil, err
	}
	var out []target
	for _, preset := range presets {
		projects, err := st.ListProjects(preset.ID)
		if err != nil {
			return nil, err
		}
		for _, project := range projects {
			if project.Status != "active" && project.Status != "error" {
				continue
			}
			accounts, err := st.ListAccounts(project.ID)
			if err != nil {
				return nil, err
			}
			roles := make([]string, 0, len(accounts))
			for _, a := range accounts {
				roles = append(roles, a.Username)
			}
			if len(roles) == 0 {
				roles = []string{pgadmin.AdminRole(project.DBName), pgadmin.ReadonlyRole(project.DBName)}
			}
			out = append(out, target{preset: preset, project: project, roles: roles})
		}
	}
	return out, nil
}

func cleanupTarget(st *store.Store, cipher *secrets.Cipher, t target) error {
	password, err := cipher.Decrypt(t.preset.PasswordEnc)
	if err != nil {
		return fmt.Errorf("解密 preset 凭据失败: %w", err)
	}
	ci := pgadmin.ConnInfo{
		Host: t.preset.Host, Port: t.preset.Port, User: t.preset.Superuser,
		Password: password, MaintenanceDB: t.preset.MaintenanceDB, SSLMode: t.preset.SSLMode,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := pgadmin.DropProject(ctx, ci, t.preset.DBPrefix, t.project.DBName, t.roles); err != nil {
		return err
	}
	if err := st.DeleteAccountsOfProject(t.project.ID); err != nil {
		return fmt.Errorf("清理账号记录失败: %w", err)
	}
	if err := st.SetProjectStatus(t.project.ID, "deleted"); err != nil {
		return fmt.Errorf("更新项目状态失败: %w", err)
	}
	st.Audit("smokeclean", "delete_project", t.project.DBName)
	return nil
}

func oneLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "smokeclean: "+format+"\n", args...)
	os.Exit(1)
}
