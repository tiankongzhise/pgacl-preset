package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/tiankongzhise/pgacl-preset/internal/pgadmin"
	"github.com/tiankongzhise/pgacl-preset/internal/store"
)

type agentTokenOut struct {
	ID             int64  `json:"id"`
	PresetID       int64  `json:"preset_id"`
	PresetName     string `json:"preset_name"`
	ProjectName    string `json:"project_name"`
	Note           string `json:"note"`
	Status         string `json:"status"`
	UsageStatus    string `json:"usage_status"`
	ValidityStatus string `json:"validity_status"`
	ExpiresAt      string `json:"expires_at"`
	UsedAt         string `json:"used_at"`
	RevokedAt      string `json:"revoked_at"`
	CreatedAt      string `json:"created_at"`
	CreatedBy      string `json:"created_by"`
	Token          string `json:"token,omitempty"`
}

func toAgentTokenOut(t *store.AgentToken) agentTokenOut {
	now := time.Now().UTC()
	return agentTokenOut{
		ID: t.ID, PresetID: t.PresetID, PresetName: t.PresetName, ProjectName: t.ProjectName,
		Note: t.Note, Status: agentTokenStatus(t, now), UsageStatus: agentTokenUsageStatus(t),
		ValidityStatus: agentTokenValidityStatus(t, now), ExpiresAt: formatAgentTime(t.ExpiresAt),
		UsedAt: formatAgentNullTime(t.UsedAt), RevokedAt: formatAgentNullTime(t.RevokedAt),
		CreatedAt: formatAgentTime(t.CreatedAt), CreatedBy: t.CreatedBy,
	}
}

func (s *Server) listAgentTokens(w http.ResponseWriter, r *http.Request, user string) {
	tokens, err := s.st.ListAgentTokens()
	if err != nil {
		s.fail(w, err, "查询 agent token 失败")
		return
	}
	out := make([]agentTokenOut, 0, len(tokens))
	for _, t := range tokens {
		out = append(out, toAgentTokenOut(t))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createAgentToken(w http.ResponseWriter, r *http.Request, user string) {
	var req struct {
		PresetID         int64  `json:"preset_id"`
		ExpiresInMinutes int    `json:"expires_in_minutes"`
		ProjectName      string `json:"project_name"`
		Note             string `json:"note"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if req.ExpiresInMinutes == 0 {
		req.ExpiresInMinutes = 30
	}
	if req.ExpiresInMinutes < 10 || req.ExpiresInMinutes > 120 {
		writeErr(w, http.StatusBadRequest, "有效期须在 10-120 分钟之间")
		return
	}
	req.ProjectName = strings.TrimSpace(req.ProjectName)
	req.Note = strings.TrimSpace(req.Note)
	if len(req.Note) > 100 {
		writeErr(w, http.StatusBadRequest, "备注最长 100 字")
		return
	}
	if req.ProjectName != "" {
		if err := pgadmin.ValidateProjectName(req.ProjectName); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	preset, err := s.st.GetPreset(req.PresetID)
	if err != nil {
		s.fail(w, err, "查询预设失败")
		return
	}
	token, err := genAgentToken()
	if err != nil {
		s.fail(w, err, "生成 token 失败")
		return
	}
	expiresAt := time.Now().UTC().Add(time.Duration(req.ExpiresInMinutes) * time.Minute)
	id, err := s.st.CreateAgentToken(&store.AgentToken{
		PresetID: preset.ID, PresetName: preset.Name, TokenHash: hashAgentToken(token),
		ProjectName: req.ProjectName, Note: req.Note, CreatedBy: user, ExpiresAt: expiresAt,
	})
	if err != nil {
		s.fail(w, err, "保存 token 失败")
		return
	}
	s.st.Audit(user, "create_agent_token", preset.Name+"#"+req.ProjectName)
	stored, err := s.st.GetAgentToken(id)
	if err != nil {
		s.fail(w, err, "读取 token 失败")
		return
	}
	out := toAgentTokenOut(stored)
	out.Token = token
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) revokeAgentToken(w http.ResponseWriter, r *http.Request, user string) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "id 非法")
		return
	}
	tok, err := s.st.GetAgentToken(id)
	if err != nil {
		s.fail(w, err, "查询 token 失败")
		return
	}
	if agentTokenStatus(tok, time.Now().UTC()) != "active" {
		writeErr(w, http.StatusConflict, "仅 active token 可吊销")
		return
	}
	if err := s.st.RevokeAgentToken(id, time.Now().UTC()); err != nil {
		s.fail(w, err, "吊销 token 失败")
		return
	}
	s.st.Audit(user, "revoke_agent_token", tok.PresetName+"#"+tok.ProjectName)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
