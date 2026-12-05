package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/tiankongzhise/pgacl-preset/internal/store"
)

type agentFeedbackOut struct {
	ID                int64  `json:"id"`
	Requester         string `json:"requester"`
	MissingCapability string `json:"missing_capability"`
	Need              string `json:"need"`
	Context           string `json:"context"`
	Status            string `json:"status"`
	CreatedAt         string `json:"created_at"`
	ResolvedAt        string `json:"resolved_at"`
	ResolvedBy        string `json:"resolved_by"`
	RejectionReason   string `json:"rejection_reason"`
}

func toAgentFeedbackOut(f *store.AgentFeedback) agentFeedbackOut {
	return agentFeedbackOut{
		ID: f.ID, Requester: f.Requester, MissingCapability: f.MissingCapability, Need: f.Need,
		Context: f.Context, Status: f.Status, CreatedAt: formatAgentTime(f.CreatedAt),
		ResolvedAt: formatAgentNullTime(f.ResolvedAt), ResolvedBy: f.ResolvedBy, RejectionReason: f.ResolutionReason,
	}
}

func (s *Server) submitAgentFeedback(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Requester         string `json:"requester"`
		MissingCapability string `json:"missing_capability"`
		Need              string `json:"need"`
		Context           string `json:"context"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	req.Requester = strings.TrimSpace(req.Requester)
	req.MissingCapability = strings.TrimSpace(req.MissingCapability)
	req.Need = strings.TrimSpace(req.Need)
	req.Context = strings.TrimSpace(req.Context)
	if req.MissingCapability == "" || req.Need == "" {
		writeErr(w, http.StatusBadRequest, "missing_capability 与 need 必填")
		return
	}
	if len(req.Requester) > 80 || len(req.MissingCapability) > 120 || len(req.Need) > 1000 || len(req.Context) > 2000 {
		writeErr(w, http.StatusBadRequest, "feedback 字段长度超限")
		return
	}
	tok, rejection := s.agentTokenFromRequest(r, "feedback", true)
	if rejection != nil {
		writeErr(w, rejection.status, rejection.msg)
		return
	}
	id, err := s.st.CreateAgentFeedback(&store.AgentFeedback{
		TokenID: tok.ID, Requester: req.Requester, MissingCapability: req.MissingCapability, Need: req.Need, Context: req.Context,
	})
	if err != nil {
		s.fail(w, err, "保存 agent feedback 失败")
		return
	}
	s.st.Audit("agent-token:"+itoa64(tok.ID), "agent_feedback", req.MissingCapability)
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "status": "pending"})
}

func (s *Server) listAgentFeedback(w http.ResponseWriter, r *http.Request, user string) {
	feedback, err := s.st.ListAgentFeedback(200)
	if err != nil {
		s.fail(w, err, "查询 agent feedback 失败")
		return
	}
	out := make([]agentFeedbackOut, 0, len(feedback))
	for _, f := range feedback {
		out = append(out, toAgentFeedbackOut(f))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) resolveAgentFeedback(w http.ResponseWriter, r *http.Request, user string) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "id 非法")
		return
	}
	var req struct {
		Status          string `json:"status"`
		RejectionReason string `json:"rejection_reason"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	req.Status = strings.TrimSpace(req.Status)
	req.RejectionReason = strings.TrimSpace(req.RejectionReason)
	if req.Status != "valid" && req.Status != "rejected" {
		writeErr(w, http.StatusBadRequest, "status 只能是 valid 或 rejected")
		return
	}
	if len(req.RejectionReason) > 500 {
		writeErr(w, http.StatusBadRequest, "拒绝理由最长 500 字")
		return
	}
	if req.Status == "rejected" && req.RejectionReason == "" {
		writeErr(w, http.StatusBadRequest, "拒绝时必须填写拒绝理由")
		return
	}
	if req.Status == "valid" && req.RejectionReason != "" {
		writeErr(w, http.StatusBadRequest, "标记有效时不能填写拒绝理由")
		return
	}
	fb, err := s.st.GetAgentFeedback(id)
	if err != nil {
		s.fail(w, err, "查询 feedback 失败")
		return
	}
	if fb.Status != "pending" {
		writeErr(w, http.StatusConflict, "仅 pending feedback 可标记处理状态")
		return
	}
	if err := s.st.ResolveAgentFeedback(id, req.Status, req.RejectionReason, user, time.Now().UTC()); err != nil {
		s.fail(w, err, "更新 feedback 状态失败")
		return
	}
	s.st.Audit(user, "resolve_agent_feedback", req.Status)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func itoa64(v int64) string { return strconv.FormatInt(v, 10) }
