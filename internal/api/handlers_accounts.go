package api

import (
	"net/http"

	"github.com/tiankongzhise/pgacl-preset/internal/pgadmin"
	"github.com/tiankongzhise/pgacl-preset/internal/store"
)

func (s *Server) createAccount(w http.ResponseWriter, r *http.Request, user string) {
	projectID, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "id 非法")
		return
	}
	var req struct {
		Label string `json:"label"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if err := pgadmin.ValidateLabel(req.Label); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	proj, preset, ci, err := s.projectContext(projectID)
	if err != nil {
		s.fail(w, err, "查询项目失败")
		return
	}
	if proj.Status != "active" {
		writeErr(w, http.StatusConflict, "项目非 active 状态，不能新增账号")
		return
	}
	role := pgadmin.CustomRole(proj.DBName, req.Label)
	if len(role) > 63 {
		writeErr(w, http.StatusBadRequest, "角色名超出 PG 63 字节上限，请缩短标识")
		return
	}
	pw, err := pgadmin.GenPassword()
	if err != nil {
		s.fail(w, err, "生成密码失败")
		return
	}
	if err := pgadmin.CreateCustomRole(r.Context(), ci, preset.DBPrefix, proj.DBName, role, pw); err != nil {
		s.fail(w, err, "创建 PG 角色失败")
		return
	}
	enc, err := s.cipher.Encrypt(pw)
	if err != nil {
		s.fail(w, err, "密码加密失败")
		return
	}
	id, err := s.st.CreateAccount(&store.Account{
		ProjectID: projectID, Username: role, Kind: "custom", Label: req.Label, PasswordEnc: enc,
	})
	if err != nil {
		// PG 侧已建，sqlite 失败需回滚 PG，避免无主角色
		_ = pgadmin.DropRole(r.Context(), ci, preset.DBPrefix, role)
		s.fail(w, err, "保存账号记录失败（可能同名标识已存在）")
		return
	}
	s.st.Audit(user, "create_account", role)
	writeJSON(w, http.StatusCreated, accountOut{
		ID: id, ProjectID: projectID, Username: role, Kind: "custom", Label: req.Label, Password: pw,
	})
}

func (s *Server) deleteAccount(w http.ResponseWriter, r *http.Request, user string) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "id 非法")
		return
	}
	a, err := s.st.GetAccount(id)
	if err != nil {
		s.fail(w, err, "查询账号失败")
		return
	}
	if a.Kind != "custom" {
		writeErr(w, http.StatusBadRequest, "管理员/只读账号不可单独删除，随项目删除")
		return
	}
	_, preset, ci, err := s.projectContext(a.ProjectID)
	if err != nil {
		s.fail(w, err, "查询项目失败")
		return
	}
	if err := pgadmin.DropRole(r.Context(), ci, preset.DBPrefix, a.Username); err != nil {
		s.fail(w, err, "删除 PG 角色失败")
		return
	}
	if err := s.st.DeleteAccount(id); err != nil {
		s.fail(w, err, "删除账号记录失败")
		return
	}
	s.st.Audit(user, "delete_account", a.Username)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) resetAccountPassword(w http.ResponseWriter, r *http.Request, user string) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "id 非法")
		return
	}
	a, err := s.st.GetAccount(id)
	if err != nil {
		s.fail(w, err, "查询账号失败")
		return
	}
	_, preset, ci, err := s.projectContext(a.ProjectID)
	if err != nil {
		s.fail(w, err, "查询项目失败")
		return
	}
	pw, err := pgadmin.GenPassword()
	if err != nil {
		s.fail(w, err, "生成密码失败")
		return
	}
	if err := pgadmin.ResetRolePassword(r.Context(), ci, preset.DBPrefix, a.Username, pw); err != nil {
		s.fail(w, err, "重置 PG 密码失败")
		return
	}
	enc, err := s.cipher.Encrypt(pw)
	if err != nil {
		s.fail(w, err, "密码加密失败")
		return
	}
	if err := s.st.UpdateAccountPassword(id, enc); err != nil {
		s.fail(w, err, "更新密码记录失败")
		return
	}
	s.st.Audit(user, "reset_account_password", a.Username)
	writeJSON(w, http.StatusOK, map[string]string{"password": pw})
}

// ---- 授权矩阵 ----

type grantRow struct {
	TableName string `json:"table_name"`
	CanSelect bool   `json:"can_select"`
	CanInsert bool   `json:"can_insert"`
	CanUpdate bool   `json:"can_update"`
	CanDelete bool   `json:"can_delete"`
}

type grantsPayload struct {
	Tables   []grantRow `json:"tables"`
	Defaults grantRow   `json:"defaults"` // TableName 字段忽略
}

func (s *Server) getGrants(w http.ResponseWriter, r *http.Request, user string) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "id 非法")
		return
	}
	a, err := s.st.GetAccount(id)
	if err != nil {
		s.fail(w, err, "查询账号失败")
		return
	}
	if a.Kind != "custom" {
		writeErr(w, http.StatusBadRequest, "仅自定义账号有授权矩阵；管理员/只读权限由系统固定")
		return
	}
	grants, def, err := s.st.GetGrants(id)
	if err != nil {
		s.fail(w, err, "查询授权失败")
		return
	}
	out := grantsPayload{Tables: []grantRow{}}
	for _, g := range grants {
		out.Tables = append(out.Tables, grantRow{g.TableName, g.CanSelect, g.CanInsert, g.CanUpdate, g.CanDelete})
	}
	out.Defaults = grantRow{"", def.CanSelect, def.CanInsert, def.CanUpdate, def.CanDelete}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) putGrants(w http.ResponseWriter, r *http.Request, user string) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "id 非法")
		return
	}
	var req grantsPayload
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	a, err := s.st.GetAccount(id)
	if err != nil {
		s.fail(w, err, "查询账号失败")
		return
	}
	if a.Kind != "custom" {
		writeErr(w, http.StatusBadRequest, "仅自定义账号有授权矩阵")
		return
	}
	proj, preset, ci, err := s.projectContext(a.ProjectID)
	if err != nil {
		s.fail(w, err, "查询项目失败")
		return
	}
	pgGrants := make([]pgadmin.TableGrant, 0, len(req.Tables))
	for _, t := range req.Tables {
		if t.TableName == "" {
			writeErr(w, http.StatusBadRequest, "存在空表名")
			return
		}
		pgGrants = append(pgGrants, pgadmin.TableGrant{
			SchemaName: "public", TableName: t.TableName,
			CanSelect: t.CanSelect, CanInsert: t.CanInsert, CanUpdate: t.CanUpdate, CanDelete: t.CanDelete,
		})
	}
	pgDef := pgadmin.DefaultGrants{
		CanSelect: req.Defaults.CanSelect, CanInsert: req.Defaults.CanInsert,
		CanUpdate: req.Defaults.CanUpdate, CanDelete: req.Defaults.CanDelete,
	}
	// 先应用 PG，后落库：PG 失败则整体视为失败
	if err := pgadmin.ApplyGrants(r.Context(), ci, preset.DBPrefix, proj.DBName,
		pgadmin.AdminRole(proj.DBName), a.Username, pgGrants, pgDef); err != nil {
		s.fail(w, err, "应用 PG 授权失败")
		return
	}
	storeGrants := make([]store.TableGrant, 0, len(pgGrants))
	for _, g := range pgGrants {
		storeGrants = append(storeGrants, store.TableGrant{
			SchemaName: g.SchemaName, TableName: g.TableName,
			CanSelect: g.CanSelect, CanInsert: g.CanInsert, CanUpdate: g.CanUpdate, CanDelete: g.CanDelete,
		})
	}
	if err := s.st.ReplaceGrants(id, storeGrants, store.DefaultGrants(pgDef)); err != nil {
		s.fail(w, err, "保存授权配置失败")
		return
	}
	s.st.Audit(user, "put_grants", a.Username)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) refreshGrants(w http.ResponseWriter, r *http.Request, user string) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "id 非法")
		return
	}
	proj, preset, ci, err := s.projectContext(id)
	if err != nil {
		s.fail(w, err, "查询项目失败")
		return
	}
	accounts, err := s.st.ListAccounts(id)
	if err != nil {
		s.fail(w, err, "查询账号失败")
		return
	}
	applied := 0
	for _, a := range accounts {
		if a.Kind != "custom" {
			continue
		}
		grants, def, err := s.st.GetGrants(a.ID)
		if err != nil {
			s.fail(w, err, "查询授权配置失败")
			return
		}
		pgGrants := make([]pgadmin.TableGrant, 0, len(grants))
		for _, g := range grants {
			pgGrants = append(pgGrants, pgadmin.TableGrant{
				SchemaName: g.SchemaName, TableName: g.TableName,
				CanSelect: g.CanSelect, CanInsert: g.CanInsert, CanUpdate: g.CanUpdate, CanDelete: g.CanDelete,
			})
		}
		if err := pgadmin.ApplyGrants(r.Context(), ci, preset.DBPrefix, proj.DBName,
			pgadmin.AdminRole(proj.DBName), a.Username, pgGrants, pgadmin.DefaultGrants(def)); err != nil {
			s.fail(w, err, "重放账号 "+a.Username+" 授权失败")
			return
		}
		applied++
	}
	// 只读账号的授权收敛：重放固定授权（被外部误改时恢复）
	if err := reapplyReadonly(r, ci, preset.DBPrefix, proj.DBName); err != nil {
		s.fail(w, err, "重放只读账号授权失败")
		return
	}
	s.st.Audit(user, "refresh_grants", proj.DBName)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "custom_accounts_applied": applied})
}

// reapplyReadonly 重放只读角色的固定授权。
func reapplyReadonly(r *http.Request, ci pgadmin.ConnInfo, prefix, dbName string) error {
	return pgadmin.ReapplyReadonly(r.Context(), ci, prefix, dbName, pgadmin.AdminRole(dbName), pgadmin.ReadonlyRole(dbName))
}
