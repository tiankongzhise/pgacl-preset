package api

import (
	"fmt"
	"net/http"
	"strconv"
)

// listAudit 审计查询：?limit=200&action=&actor=，附带降级待导回条数。
func (s *Server) listAudit(w http.ResponseWriter, r *http.Request, user string) {
	limit := 200
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 2000 {
			limit = n
		}
	}
	rows, err := s.st.ListAudit(limit, r.URL.Query().Get("action"), r.URL.Query().Get("actor"))
	if err != nil {
		s.fail(w, err, "查询审计日志失败")
		return
	}
	pending, err := s.st.AuditFallbackCount()
	if err != nil {
		s.fail(w, err, "读取降级文件失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"rows":             rows,
		"fallback_pending": pending,
	})
}

// importAuditFallback 把降级审计文件事务性导回 audit_log。
func (s *Server) importAuditFallback(w http.ResponseWriter, r *http.Request, user string) {
	n, err := s.st.ImportAuditFallback()
	if err != nil {
		s.fail(w, err, "导入降级审计失败")
		return
	}
	s.st.Audit(user, "import_audit_fallback", fmt.Sprintf("%d 条", n))
	writeJSON(w, http.StatusOK, map[string]int{"imported": n})
}
