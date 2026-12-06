package api

import (
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/tiankongzhise/pgacl-preset/internal/pgadmin"
	"github.com/tiankongzhise/pgacl-preset/internal/store"
)

// presetOut 预设对外形态：永不含密码。
type presetOut struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	Host          string `json:"host"`
	Port          int    `json:"port"`
	Superuser     string `json:"superuser"`
	MaintenanceDB string `json:"maintenance_db"`
	SSLMode       string `json:"sslmode"`
	SSLRootCert   string `json:"sslrootcert"`
	DBPrefix      string `json:"db_prefix"`
}

func toPresetOut(p *store.Preset) presetOut {
	return presetOut{
		ID: p.ID, Name: p.Name, Host: p.Host, Port: p.Port, Superuser: p.Superuser,
		MaintenanceDB: p.MaintenanceDB, SSLMode: p.SSLMode, SSLRootCert: p.SSLRootCert, DBPrefix: p.DBPrefix,
	}
}

var validSSLModes = map[string]bool{"disable": true, "prefer": true, "require": true, "verify-ca": true, "verify-full": true}

type presetReq struct {
	Name           string  `json:"name"`
	Host           string  `json:"host"`
	Port           int     `json:"port"`
	Superuser      string  `json:"superuser"`
	Password       string  `json:"password"`
	MaintenanceDB  string  `json:"maintenance_db"`
	SSLMode        string  `json:"sslmode"`
	SSLRootCert    string  `json:"sslrootcert"`
	SSLRootCertPEM *string `json:"sslrootcert_pem,omitempty"`
	DBPrefix       string  `json:"db_prefix"`
}

func (r *presetReq) normalize() {
	r.Name = strings.TrimSpace(r.Name)
	r.Host = strings.TrimSpace(r.Host)
	r.SSLRootCert = strings.TrimSpace(r.SSLRootCert)
	if r.Port == 0 {
		r.Port = 5432
	}
	if r.MaintenanceDB == "" {
		r.MaintenanceDB = "postgres"
	}
	if r.SSLMode == "" {
		r.SSLMode = "prefer"
	}
	if r.DBPrefix == "" {
		r.DBPrefix = "pgacl_"
	}
}

func (r *presetReq) validate() string {
	if r.Name == "" || len(r.Name) > 64 {
		return "名称必填且不超过 64 字"
	}
	if r.Host == "" {
		return "主机地址必填"
	}
	if r.Port < 1 || r.Port > 65535 {
		return "端口须在 1-65535"
	}
	if r.Superuser == "" {
		return "超管用户名必填"
	}
	if !validSSLModes[r.SSLMode] {
		return "sslmode 仅支持 disable/prefer/require/verify-ca/verify-full"
	}
	if r.SSLRootCertPEM == nil {
		if len(r.SSLRootCert) > 512 {
			return "CA 根证书路径不能超过 512 字节"
		}
		for _, ch := range r.SSLRootCert {
			if unicode.IsControl(ch) {
				return "CA 根证书路径不能包含控制字符"
			}
		}
	}
	if err := pgadmin.ValidatePrefix(r.DBPrefix); err != nil {
		return err.Error()
	}
	return ""
}

func (s *Server) listPresets(w http.ResponseWriter, r *http.Request, user string) {
	ps, err := s.st.ListPresets()
	if err != nil {
		s.fail(w, err, "查询预设失败")
		return
	}
	out := make([]presetOut, 0, len(ps))
	for _, p := range ps {
		out = append(out, toPresetOut(p))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createPreset(w http.ResponseWriter, r *http.Request, user string) {
	r.Body = http.MaxBytesReader(w, r.Body, 2*maxCAPEMBytes+64*1024)
	var req presetReq
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	req.normalize()
	if msg := req.validate(); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	if req.Password == "" {
		writeErr(w, http.StatusBadRequest, "密码必填")
		return
	}
	managedPath := ""
	if req.SSLRootCertPEM != nil {
		pemText := normalizeCAPEM(*req.SSLRootCertPEM)
		if err := validateCAPEM(pemText); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		var err error
		managedPath, err = writeManagedCA(s.caDir, pemText)
		if err != nil {
			s.fail(w, err, "保存 CA 文件失败")
			return
		}
		if len(managedPath) > 512 {
			removeManagedCA(s.caDir, managedPath)
			writeErr(w, http.StatusBadRequest, "受管 CA 路径超过 512 字节，请检查 PGACL_CA_DIR")
			return
		}
		req.SSLRootCert = managedPath
	} else if managedCAPath(s.caDir, req.SSLRootCert) {
		writeErr(w, http.StatusBadRequest, "手动 CA 路径不能位于受管 CA 目录内")
		return
	}
	enc, err := s.cipher.Encrypt(req.Password)
	if err != nil {
		if managedPath != "" {
			removeManagedCA(s.caDir, managedPath)
		}
		s.fail(w, err, "密码加密失败")
		return
	}
	id, err := s.st.CreatePreset(&store.Preset{
		Name: req.Name, Host: req.Host, Port: req.Port, Superuser: req.Superuser,
		PasswordEnc: enc, MaintenanceDB: req.MaintenanceDB, SSLMode: req.SSLMode, SSLRootCert: req.SSLRootCert, DBPrefix: req.DBPrefix,
	})
	if err != nil {
		if managedPath != "" {
			removeManagedCA(s.caDir, managedPath)
		}
		if strings.Contains(err.Error(), "UNIQUE") {
			writeErr(w, http.StatusConflict, "同名预设已存在")
			return
		}
		s.fail(w, err, "创建预设失败")
		return
	}
	s.st.Audit(user, "create_preset", req.Name)
	if managedPath != "" {
		s.st.Audit(user, "upload_preset_ca", req.Name)
	}
	p, err := s.st.GetPreset(id)
	if err != nil {
		s.fail(w, err, "读取预设失败")
		return
	}
	writeJSON(w, http.StatusCreated, toPresetOut(p))
}

func (s *Server) getPreset(w http.ResponseWriter, r *http.Request, user string) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "id 非法")
		return
	}
	p, err := s.st.GetPreset(id)
	if err != nil {
		s.fail(w, err, "查询预设失败")
		return
	}
	writeJSON(w, http.StatusOK, toPresetOut(p))
}

func (s *Server) updatePreset(w http.ResponseWriter, r *http.Request, user string) {
	s.caMu.Lock()
	defer s.caMu.Unlock()
	r.Body = http.MaxBytesReader(w, r.Body, 2*maxCAPEMBytes+64*1024)
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "id 非法")
		return
	}
	var req presetReq
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	req.normalize()
	if msg := req.validate(); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	old, err := s.st.GetPreset(id)
	if err != nil {
		s.fail(w, err, "查询预设失败")
		return
	}
	// 前缀变更保护：存在 active 项目时禁止改前缀（否则既有对象全部越界）
	if req.DBPrefix != old.DBPrefix {
		n, err := s.st.CountActiveProjects(id)
		if err != nil {
			s.fail(w, err, "统计项目失败")
			return
		}
		if n > 0 {
			writeErr(w, http.StatusConflict, "该预设下存在项目，禁止修改数据库前缀")
			return
		}
	}
	managedPath := ""
	if req.SSLRootCertPEM != nil {
		pemText := normalizeCAPEM(*req.SSLRootCertPEM)
		if err := validateCAPEM(pemText); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		var err error
		managedPath, err = writeManagedCA(s.caDir, pemText)
		if err != nil {
			s.fail(w, err, "保存 CA 文件失败")
			return
		}
		if len(managedPath) > 512 {
			removeManagedCA(s.caDir, managedPath)
			writeErr(w, http.StatusBadRequest, "受管 CA 路径超过 512 字节，请检查 PGACL_CA_DIR")
			return
		}
		req.SSLRootCert = managedPath
	} else if managedCAPath(s.caDir, req.SSLRootCert) && !samePath(req.SSLRootCert, old.SSLRootCert) {
		writeErr(w, http.StatusBadRequest, "手动 CA 路径不能位于受管 CA 目录内")
		return
	}
	p := &store.Preset{
		ID: id, Name: req.Name, Host: req.Host, Port: req.Port, Superuser: req.Superuser,
		MaintenanceDB: req.MaintenanceDB, SSLMode: req.SSLMode, SSLRootCert: req.SSLRootCert, DBPrefix: req.DBPrefix,
	}
	keep := req.Password == ""
	if !keep {
		enc, err := s.cipher.Encrypt(req.Password)
		if err != nil {
			if managedPath != "" {
				removeManagedCA(s.caDir, managedPath)
			}
			s.fail(w, err, "密码加密失败")
			return
		}
		p.PasswordEnc = enc
	}
	if err := s.st.UpdatePreset(p, keep); err != nil {
		if managedPath != "" {
			removeManagedCA(s.caDir, managedPath)
		}
		s.fail(w, err, "更新预设失败")
		return
	}
	oldManaged := managedCAPath(s.caDir, old.SSLRootCert)
	oldRemoved := oldManaged && !samePath(old.SSLRootCert, req.SSLRootCert)
	if oldRemoved {
		removeManagedCA(s.caDir, old.SSLRootCert)
	}
	s.st.Audit(user, "update_preset", req.Name)
	if managedPath != "" {
		s.st.Audit(user, "upload_preset_ca", req.Name)
	} else if oldRemoved {
		s.st.Audit(user, "clear_preset_ca", req.Name)
	}
	np, _ := s.st.GetPreset(id)
	writeJSON(w, http.StatusOK, toPresetOut(np))
}

func (s *Server) deletePreset(w http.ResponseWriter, r *http.Request, user string) {
	s.caMu.Lock()
	defer s.caMu.Unlock()
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "id 非法")
		return
	}
	p, err := s.st.GetPreset(id)
	if err != nil {
		s.fail(w, err, "查询预设失败")
		return
	}
	n, err := s.st.CountActiveProjects(id)
	if err != nil {
		s.fail(w, err, "统计项目失败")
		return
	}
	if n > 0 {
		writeErr(w, http.StatusConflict, "该预设下仍有项目，请先删除全部项目")
		return
	}
	activeTokens, err := s.st.CountActiveAgentTokens(id, time.Now().UTC())
	if err != nil {
		s.fail(w, err, "统计 agent token 失败")
		return
	}
	if activeTokens > 0 {
		writeErr(w, http.StatusConflict, "该预设下仍有 active agent token，请先吊销或等待过期")
		return
	}
	if err := s.st.DeletePreset(id); err != nil {
		s.fail(w, err, "删除预设失败")
		return
	}
	if managedCAPath(s.caDir, p.SSLRootCert) {
		removeManagedCA(s.caDir, p.SSLRootCert)
	}
	s.st.Audit(user, "delete_preset", p.Name)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) testPreset(w http.ResponseWriter, r *http.Request, user string) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "id 非法")
		return
	}
	p, err := s.st.GetPreset(id)
	if err != nil {
		s.fail(w, err, "查询预设失败")
		return
	}
	ci, err := s.connInfoOf(p)
	if err != nil {
		s.fail(w, err, "解密连接密码失败")
		return
	}
	version, err := pgadmin.TestConnection(r.Context(), ci)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": oneLine(err)})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "server_version": version})
}
