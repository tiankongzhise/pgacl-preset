package api

import (
	"fmt"
	"net/http"

	"github.com/tiankongzhise/pgacl-preset/internal/pgadmin"
	"github.com/tiankongzhise/pgacl-preset/internal/store"
)

type projectOut struct {
	ID        int64  `json:"id"`
	PresetID  int64  `json:"preset_id"`
	Name      string `json:"name"`
	DBName    string `json:"db_name"`
	Status    string `json:"status"`
	DBExists  *bool  `json:"db_exists"` // nil=未知（连接失败等）
	CreatedAt string `json:"created_at"`
}

type accountOut struct {
	ID        int64  `json:"id"`
	ProjectID int64  `json:"project_id"`
	Username  string `json:"username"`
	Kind      string `json:"kind"`
	Label     string `json:"label"`
	Password  string `json:"password"` // 解密后的明文——本工具定位即密码保管箱
}

func (s *Server) toAccountOut(a *store.Account) (accountOut, error) {
	pw, err := s.cipher.Decrypt(a.PasswordEnc)
	if err != nil {
		return accountOut{}, err
	}
	return accountOut{a.ID, a.ProjectID, a.Username, a.Kind, a.Label, pw}, nil
}

func (s *Server) listProjects(w http.ResponseWriter, r *http.Request, user string) {
	presetID, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "id 非法")
		return
	}
	preset, err := s.st.GetPreset(presetID)
	if err != nil {
		s.fail(w, err, "查询预设失败")
		return
	}
	ps, err := s.st.ListProjects(presetID)
	if err != nil {
		s.fail(w, err, "查询项目失败")
		return
	}
	ci, ciErr := s.connInfoOf(preset)
	out := make([]projectOut, 0, len(ps))
	for _, p := range ps {
		po := projectOut{
			ID: p.ID, PresetID: p.PresetID, Name: p.Name, DBName: p.DBName,
			Status: p.Status, CreatedAt: p.CreatedAt.Format("2006-01-02 15:04:05"),
		}
		// 存在性标注为尽力而为的只读核查
		if ciErr == nil && p.Status == "active" {
			if exists, err := pgadmin.DatabaseExists(r.Context(), ci, preset.DBPrefix, p.DBName); err == nil {
				po.DBExists = &exists
			}
		}
		out = append(out, po)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createProject(w http.ResponseWriter, r *http.Request, user string) {
	presetID, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "id 非法")
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if err := pgadmin.ValidateProjectName(req.Name); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	preset, err := s.st.GetPreset(presetID)
	if err != nil {
		s.fail(w, err, "查询预设失败")
		return
	}
	dbName := preset.DBPrefix + req.Name
	if len(dbName)+6 > 63 { // 预留 _admin 后缀
		writeErr(w, http.StatusBadRequest, "前缀+项目名过长，角色名将超出 PG 63 字节上限")
		return
	}
	ci, err := s.connInfoOf(preset)
	if err != nil {
		s.fail(w, err, "解密连接密码失败")
		return
	}

	// 预检查：库名若已存在于服务器（非本工具创建），拒绝接管——CREATE 本身也会失败，这里给出更清晰的中文错误
	if exists, err := pgadmin.DatabaseExists(r.Context(), ci, preset.DBPrefix, dbName); err == nil && exists {
		writeErr(w, http.StatusConflict, fmt.Sprintf("数据库 %s 已存在于服务器。若是本工具历史残留请先删除对应项目记录；若是外部数据库，本工具不会接管，请换名", dbName))
		return
	}

	adminPass, err := pgadmin.GenPassword()
	if err != nil {
		s.fail(w, err, "生成密码失败")
		return
	}
	roPass, err := pgadmin.GenPassword()
	if err != nil {
		s.fail(w, err, "生成密码失败")
		return
	}

	// 先落项目行（active）；PG 失败则降级 error 留痕，用户可删除重试
	pid, err := s.st.CreateProject(&store.Project{
		PresetID: presetID, Name: req.Name, DBName: dbName, Status: "active",
	})
	if err != nil {
		s.fail(w, err, "创建项目记录失败（可能同名项目已存在）")
		return
	}

	if err := pgadmin.CreateProject(r.Context(), ci, preset.DBPrefix, dbName, adminPass, roPass); err != nil {
		s.st.SetProjectStatus(pid, "error")
		s.st.Audit(user, "create_project_error", dbName)
		s.fail(w, err, "PG 侧创建失败，已回滚；项目记录标记为 error，可删除后重试")
		return
	}

	// 账号落库
	encAdmin, err := s.cipher.Encrypt(adminPass)
	if err != nil {
		s.fail(w, err, "密码加密失败")
		return
	}
	encRO, err := s.cipher.Encrypt(roPass)
	if err != nil {
		s.fail(w, err, "密码加密失败")
		return
	}
	if _, err := s.st.CreateAccount(&store.Account{
		ProjectID: pid, Username: pgadmin.AdminRole(dbName), Kind: "admin", Label: "管理员", PasswordEnc: encAdmin,
	}); err != nil {
		s.fail(w, err, "账号记录失败")
		return
	}
	if _, err := s.st.CreateAccount(&store.Account{
		ProjectID: pid, Username: pgadmin.ReadonlyRole(dbName), Kind: "readonly", Label: "只读", PasswordEnc: encRO,
	}); err != nil {
		s.fail(w, err, "账号记录失败")
		return
	}
	s.st.Audit(user, "create_project", dbName)
	writeJSON(w, http.StatusCreated, map[string]any{"id": pid, "db_name": dbName})
}

func (s *Server) getProject(w http.ResponseWriter, r *http.Request, user string) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "id 非法")
		return
	}
	proj, preset, _, err := s.projectContext(id)
	if err != nil {
		s.fail(w, err, "查询项目失败")
		return
	}
	accounts, err := s.st.ListAccounts(id)
	if err != nil {
		s.fail(w, err, "查询账号失败")
		return
	}
	outAccounts := make([]accountOut, 0, len(accounts))
	for _, a := range accounts {
		ao, err := s.toAccountOut(a)
		if err != nil {
			s.fail(w, err, "解密账号密码失败")
			return
		}
		outAccounts = append(outAccounts, ao)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"project": projectOut{
			ID: proj.ID, PresetID: proj.PresetID, Name: proj.Name, DBName: proj.DBName,
			Status: proj.Status, CreatedAt: proj.CreatedAt.Format("2006-01-02 15:04:05"),
		},
		"preset":   toPresetOut(preset),
		"accounts": outAccounts,
	})
}

func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request, user string) {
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
	roles := make([]string, 0, len(accounts))
	for _, a := range accounts {
		roles = append(roles, a.Username)
	}
	// 兜底：即使 sqlite 账号行缺失，也按命名规则带上两个内置角色
	if len(roles) == 0 {
		roles = []string{pgadmin.AdminRole(proj.DBName), pgadmin.ReadonlyRole(proj.DBName)}
	}
	if err := pgadmin.DropProject(r.Context(), ci, preset.DBPrefix, proj.DBName, roles); err != nil {
		s.fail(w, err, "删除 PG 资源失败")
		return
	}
	if err := s.st.DeleteAccountsOfProject(id); err != nil {
		s.fail(w, err, "清理账号记录失败")
		return
	}
	if err := s.st.SetProjectStatus(id, "deleted"); err != nil {
		s.fail(w, err, "更新项目状态失败")
		return
	}
	s.st.Audit(user, "delete_project", proj.DBName)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) listTables(w http.ResponseWriter, r *http.Request, user string) {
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
	tables, err := pgadmin.ListTables(r.Context(), ci, preset.DBPrefix, proj.DBName)
	if err != nil {
		s.fail(w, err, "查询表清单失败")
		return
	}
	writeJSON(w, http.StatusOK, tables)
}
