package api

import (
	"net/http"

	"github.com/tiankongzhise/pgacl-preset/internal/auth"
)

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	u, err := s.st.GetUser(req.Username)
	if err != nil || !auth.CheckPassword(u.PasswordHash, req.Password) {
		// 失败审计是安全审计的核心证据：谁（声称的用户名）从哪里来
		s.st.Audit(req.Username, "login_failed", "ip="+clientIP(r))
		writeErr(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	tok, err := s.sessions.Create(u.Username)
	if err != nil {
		s.fail(w, err, "创建会话失败")
		return
	}
	auth.SetCookie(w, tok)
	s.st.Audit(u.Username, "login", "")
	writeJSON(w, http.StatusOK, map[string]string{"username": u.Username})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request, user string) {
	s.sessions.Destroy(auth.TokenFrom(r))
	auth.ClearCookie(w)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request, user string) {
	writeJSON(w, http.StatusOK, map[string]string{"username": user})
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request, user string) {
	var req struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if len(req.NewPassword) < 8 {
		writeErr(w, http.StatusBadRequest, "新密码至少 8 位")
		return
	}
	u, err := s.st.GetUser(user)
	if err != nil {
		s.fail(w, err, "用户查询失败")
		return
	}
	if !auth.CheckPassword(u.PasswordHash, req.OldPassword) {
		writeErr(w, http.StatusBadRequest, "原密码错误")
		return
	}
	hash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		s.fail(w, err, "密码散列失败")
		return
	}
	if err := s.st.UpdateUserPassword(user, hash); err != nil {
		s.fail(w, err, "密码更新失败")
		return
	}
	s.st.Audit(user, "change_password", "")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
