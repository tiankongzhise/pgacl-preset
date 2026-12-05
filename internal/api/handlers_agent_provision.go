package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/tiankongzhise/pgacl-preset/internal/pgadmin"
	"github.com/tiankongzhise/pgacl-preset/internal/store"
)

type grantRequest struct {
	Select bool `json:"select"`
	Insert bool `json:"insert"`
	Update bool `json:"update"`
	Delete bool `json:"delete"`
}

type customAccountRequest struct {
	Label         string        `json:"label"`
	DefaultGrants *grantRequest `json:"default_grants"`
}

type accessRequest struct {
	Admin          bool                   `json:"admin"`
	Readonly       bool                   `json:"readonly"`
	CustomAccounts []customAccountRequest `json:"custom_accounts"`
}

type provisionAccountOut struct {
	Type          string        `json:"type"`
	Label         string        `json:"label,omitempty"`
	Username      string        `json:"username"`
	Password      string        `json:"password"`
	DefaultGrants *grantRequest `json:"default_grants,omitempty"`
}

func pgDefaultGrants(g grantRequest) pgadmin.DefaultGrants {
	return pgadmin.DefaultGrants{CanSelect: g.Select, CanInsert: g.Insert, CanUpdate: g.Update, CanDelete: g.Delete}
}

func validateAccessRequest(ar *accessRequest, dbName string) string {
	if ar == nil {
		return "access_request 必填"
	}
	if !ar.Admin && !ar.Readonly && len(ar.CustomAccounts) == 0 {
		return "access_request 至少申请 admin、readonly 或一个 custom account"
	}
	if len(ar.CustomAccounts) > 5 {
		return "custom_accounts 最多 5 个"
	}
	seen := map[string]bool{}
	for _, c := range ar.CustomAccounts {
		if c.DefaultGrants == nil {
			return "custom_accounts.default_grants 必填"
		}
		if err := pgadmin.ValidateLabel(c.Label); err != nil {
			return err.Error()
		}
		if seen[c.Label] {
			return "custom_accounts 存在重复 label: " + c.Label
		}
		seen[c.Label] = true
		if dbName != "" && len(pgadmin.CustomRole(dbName, c.Label)) > 63 {
			return fmt.Sprintf("自定义账号 %s 的角色名超出 PG 63 字节上限", c.Label)
		}
	}
	return ""
}

func accessSummary(ar *accessRequest) string {
	parts := []string{}
	if ar.Admin {
		parts = append(parts, "admin")
	}
	if ar.Readonly {
		parts = append(parts, "readonly")
	}
	for _, c := range ar.CustomAccounts {
		parts = append(parts, "custom:"+c.Label)
	}
	return strings.Join(parts, ",")
}

func (s *Server) provisionCustomAccounts(r *http.Request, actor string, core *projectCore, specs []customAccountRequest) ([]provisionAccountOut, error) {
	out := make([]provisionAccountOut, 0, len(specs))
	for _, spec := range specs {
		role := pgadmin.CustomRole(core.DBName, spec.Label)
		pw, err := pgadmin.GenPassword()
		if err != nil {
			return out, fmt.Errorf("生成自定义账号密码失败: %w", err)
		}
		if err := pgadmin.CreateCustomRole(r.Context(), core.ConnInfo, core.Preset.DBPrefix, core.DBName, role, pw); err != nil {
			return out, fmt.Errorf("创建自定义角色 %s 失败: %w", role, err)
		}
		pgDef := pgDefaultGrants(*spec.DefaultGrants)
		if err := pgadmin.ApplyGrants(r.Context(), core.ConnInfo, core.Preset.DBPrefix, core.DBName,
			pgadmin.AdminRole(core.DBName), role, nil, pgDef); err != nil {
			_ = pgadmin.DropRole(r.Context(), core.ConnInfo, core.Preset.DBPrefix, role)
			return out, fmt.Errorf("应用自定义角色 %s 默认权限失败: %w", role, err)
		}
		enc, err := s.cipher.Encrypt(pw)
		if err != nil {
			_ = pgadmin.DropRole(r.Context(), core.ConnInfo, core.Preset.DBPrefix, role)
			return out, fmt.Errorf("加密自定义账号密码失败: %w", err)
		}
		accountID, err := s.st.CreateAccount(&store.Account{
			ProjectID: core.ID, Username: role, Kind: "custom", Label: spec.Label, PasswordEnc: enc,
		})
		if err != nil {
			_ = pgadmin.DropRole(r.Context(), core.ConnInfo, core.Preset.DBPrefix, role)
			return out, fmt.Errorf("保存自定义账号 %s 失败: %w", role, err)
		}
		def := store.DefaultGrants{CanSelect: pgDef.CanSelect, CanInsert: pgDef.CanInsert, CanUpdate: pgDef.CanUpdate, CanDelete: pgDef.CanDelete}
		if err := s.st.ReplaceGrants(accountID, []store.TableGrant{}, def); err != nil {
			_ = s.st.DeleteAccount(accountID)
			_ = pgadmin.DropRole(r.Context(), core.ConnInfo, core.Preset.DBPrefix, role)
			return out, fmt.Errorf("保存自定义账号 %s 授权配置失败: %w", role, err)
		}
		g := *spec.DefaultGrants
		out = append(out, provisionAccountOut{
			Type: "custom", Label: spec.Label, Username: role, Password: pw, DefaultGrants: &g,
		})
		s.st.Audit(actor, "create_agent_custom_account", role)
	}
	return out, nil
}

func (s *Server) cleanupFailedAgentProject(r *http.Request, actor string, core *projectCore, extraRoles ...string) {
	roles := []string{pgadmin.AdminRole(core.DBName), pgadmin.ReadonlyRole(core.DBName)}
	if accounts, err := s.st.ListAccounts(core.ID); err == nil {
		roles = roles[:0]
		for _, a := range accounts {
			roles = append(roles, a.Username)
		}
	}
	roles = append(roles, extraRoles...)
	seen := map[string]bool{}
	unique := roles[:0]
	for _, role := range roles {
		if role != "" && !seen[role] {
			seen[role] = true
			unique = append(unique, role)
		}
	}
	if err := pgadmin.DropProject(r.Context(), core.ConnInfo, core.Preset.DBPrefix, core.DBName, unique); err != nil {
		s.st.Audit(actor, "agent_provision_cleanup_error", core.DBName+": "+oneLine(err))
	}
	_ = s.st.DeleteAccountsOfProject(core.ID)
	_ = s.st.SetProjectStatus(core.ID, "error")
}

func (s *Server) agentProvision(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ProjectName   string         `json:"project_name"`
		Requester     string         `json:"requester"`
		Reason        string         `json:"reason"`
		AccessRequest *accessRequest `json:"access_request"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	req.ProjectName = strings.TrimSpace(req.ProjectName)
	req.Requester = strings.TrimSpace(req.Requester)
	req.Reason = strings.TrimSpace(req.Reason)
	if len(req.Requester) > 80 || len(req.Reason) > 200 {
		writeErr(w, http.StatusBadRequest, "requester 最长 80 字，reason 最长 200 字")
		return
	}
	if msg := validateAccessRequest(req.AccessRequest, ""); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}

	tok, rejection := s.agentTokenFromRequest(r, "provision", false)
	if rejection != nil {
		writeErr(w, rejection.status, rejection.msg)
		return
	}
	if tok.ProjectName != "" {
		if req.ProjectName != "" && req.ProjectName != tok.ProjectName {
			writeErr(w, http.StatusBadRequest, "project_name 与 token 固定项目名不一致")
			return
		}
		req.ProjectName = tok.ProjectName
	}
	if req.ProjectName == "" {
		writeErr(w, http.StatusBadRequest, "project_name 必填")
		return
	}
	if err := pgadmin.ValidateProjectName(req.ProjectName); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	preset, err := s.st.GetPreset(tok.PresetID)
	if err != nil {
		writeErr(w, http.StatusConflict, "token 绑定的 preset 不可用")
		return
	}
	dbName := preset.DBPrefix + req.ProjectName
	if len(dbName)+6 > 63 {
		writeErr(w, http.StatusBadRequest, "前缀+项目名过长，角色名将超出 PG 63 字节上限")
		return
	}
	if msg := validateAccessRequest(req.AccessRequest, dbName); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}

	consumed, err := s.st.ConsumeAgentToken(tok.ID, time.Now().UTC())
	if err != nil {
		s.fail(w, err, "消费 token 失败")
		return
	}
	if !consumed {
		writeErr(w, http.StatusGone, "access token 已过期或已使用")
		return
	}
	actor := fmt.Sprintf("agent-token:%d", tok.ID)
	core, err := s.createProjectCore(r.Context(), actor, tok.PresetID, req.ProjectName)
	if err != nil {
		s.st.Audit(actor, "agent_provision_error", req.ProjectName+": provisioning core failed")
		writeProvisionError(w, err)
		return
	}
	customAccounts, err := s.provisionCustomAccounts(r, actor, core, req.AccessRequest.CustomAccounts)
	if err != nil {
		possibleRoles := make([]string, 0, len(req.AccessRequest.CustomAccounts))
		for _, spec := range req.AccessRequest.CustomAccounts {
			possibleRoles = append(possibleRoles, pgadmin.CustomRole(core.DBName, spec.Label))
		}
		s.cleanupFailedAgentProject(r, actor, core, possibleRoles...)
		s.st.Audit(actor, "agent_provision_error", core.DBName+": "+oneLine(err))
		writeErr(w, http.StatusInternalServerError, "自定义账号 provisioning 失败，已尽力清理新项目: "+oneLine(err))
		return
	}

	accounts := []provisionAccountOut{}
	if req.AccessRequest.Admin {
		accounts = append(accounts, provisionAccountOut{Type: "admin", Username: pgadmin.AdminRole(core.DBName), Password: core.AdminPassword})
	}
	if req.AccessRequest.Readonly {
		accounts = append(accounts, provisionAccountOut{Type: "readonly", Username: pgadmin.ReadonlyRole(core.DBName), Password: core.ReadonlyPassword})
	}
	accounts = append(accounts, customAccounts...)
	detail, _ := json.Marshal(map[string]string{
		"db": core.DBName, "requester": req.Requester, "reason": req.Reason, "accounts": accessSummary(req.AccessRequest),
	})
	s.st.Audit(actor, "agent_provision_success", string(detail))
	writeJSON(w, http.StatusCreated, map[string]any{
		"project_id": core.ID, "project_name": core.Name, "db_name": core.DBName,
		"host": core.Preset.Host, "port": core.Preset.Port, "sslmode": core.Preset.SSLMode,
		"accounts": accounts,
	})
}
