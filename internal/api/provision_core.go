package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/tiankongzhise/pgacl-preset/internal/pgadmin"
	"github.com/tiankongzhise/pgacl-preset/internal/store"
)

type projectCore struct {
	ID               int64
	Name             string
	DBName           string
	Preset           *store.Preset
	ConnInfo         pgadmin.ConnInfo
	AdminPassword    string
	ReadonlyPassword string
}

type provisionError struct {
	status int
	public string
	cause  error
}

func (e *provisionError) Error() string {
	if e.cause != nil {
		return e.public + ": " + e.cause.Error()
	}
	return e.public
}

func newProvisionError(status int, public string, cause error) *provisionError {
	return &provisionError{status: status, public: public, cause: cause}
}

func writeProvisionError(w http.ResponseWriter, err error) {
	var pe *provisionError
	if errors.As(err, &pe) {
		if pe.status >= 500 && pe.cause != nil {
			slog.Error("provisioning 失败", "error", pe.cause, "msg", pe.public)
			writeErr(w, pe.status, pe.public+": "+oneLine(pe.cause))
			return
		}
		writeErr(w, pe.status, pe.public)
		return
	}
	writeErr(w, http.StatusInternalServerError, "provisioning 失败")
}

// createProjectCore 是 WebUI 与 agent provisioning 共用的新项目创建核心。
// 输入校验、SQLite 记录、PG 角色/库/基础授权、内置账号落库都在此完成。
func (s *Server) createProjectCore(ctx context.Context, actor string, presetID int64, name string) (*projectCore, error) {
	if err := pgadmin.ValidateProjectName(name); err != nil {
		return nil, newProvisionError(http.StatusBadRequest, err.Error(), nil)
	}
	preset, err := s.st.GetPreset(presetID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, newProvisionError(http.StatusNotFound, "记录不存在", nil)
		}
		return nil, newProvisionError(http.StatusInternalServerError, "查询预设失败", err)
	}
	dbName := preset.DBPrefix + name
	if len(dbName)+6 > 63 {
		return nil, newProvisionError(http.StatusBadRequest, "前缀+项目名过长，角色名将超出 PG 63 字节上限", nil)
	}
	ci, err := s.connInfoOf(preset)
	if err != nil {
		return nil, newProvisionError(http.StatusInternalServerError, "解密连接密码失败", err)
	}
	if exists, err := pgadmin.DatabaseExists(ctx, ci, preset.DBPrefix, dbName); err == nil && exists {
		return nil, newProvisionError(http.StatusConflict,
			fmt.Sprintf("数据库 %s 已存在于服务器。若是本工具历史残留请先删除对应项目记录；若是外部数据库，本工具不会接管，请换名", dbName), nil)
	}

	adminPass, err := pgadmin.GenPassword()
	if err != nil {
		return nil, newProvisionError(http.StatusInternalServerError, "生成密码失败", err)
	}
	roPass, err := pgadmin.GenPassword()
	if err != nil {
		return nil, newProvisionError(http.StatusInternalServerError, "生成密码失败", err)
	}
	pid, err := s.st.CreateProject(&store.Project{PresetID: presetID, Name: name, DBName: dbName, Status: "active"})
	if err != nil {
		return nil, newProvisionError(http.StatusInternalServerError, "创建项目记录失败（可能同名项目已存在）", err)
	}
	if err := pgadmin.CreateProject(ctx, ci, preset.DBPrefix, dbName, adminPass, roPass); err != nil {
		s.st.SetProjectStatus(pid, "error")
		s.st.Audit(actor, "create_project_error", dbName)
		return nil, newProvisionError(http.StatusInternalServerError, "PG 侧创建失败，已回滚；项目记录标记为 error，可删除后重试", err)
	}

	encAdmin, err := s.cipher.Encrypt(adminPass)
	if err != nil {
		return nil, newProvisionError(http.StatusInternalServerError, "密码加密失败", err)
	}
	encRO, err := s.cipher.Encrypt(roPass)
	if err != nil {
		return nil, newProvisionError(http.StatusInternalServerError, "密码加密失败", err)
	}
	if _, err := s.st.CreateAccount(&store.Account{
		ProjectID: pid, Username: pgadmin.AdminRole(dbName), Kind: "admin", Label: "管理员", PasswordEnc: encAdmin,
	}); err != nil {
		return nil, newProvisionError(http.StatusInternalServerError, "账号记录失败", err)
	}
	if _, err := s.st.CreateAccount(&store.Account{
		ProjectID: pid, Username: pgadmin.ReadonlyRole(dbName), Kind: "readonly", Label: "只读", PasswordEnc: encRO,
	}); err != nil {
		return nil, newProvisionError(http.StatusInternalServerError, "账号记录失败", err)
	}
	s.st.Audit(actor, "create_project", dbName)
	return &projectCore{
		ID: pid, Name: name, DBName: dbName, Preset: preset, ConnInfo: ci,
		AdminPassword: adminPass, ReadonlyPassword: roPass,
	}, nil
}
