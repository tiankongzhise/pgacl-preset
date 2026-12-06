// Package api HTTP 接口层：鉴权、JSON 编解码、store 与 pgadmin 的编排。
package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tiankongzhise/pgacl-preset/internal/auth"
	"github.com/tiankongzhise/pgacl-preset/internal/pgadmin"
	"github.com/tiankongzhise/pgacl-preset/internal/secrets"
	"github.com/tiankongzhise/pgacl-preset/internal/store"
)

type Server struct {
	st           *store.Store
	cipher       *secrets.Cipher
	sessions     *auth.Sessions
	webDir       string
	caDir        string
	caMu         sync.Mutex
	agentLimiter *failureLimiter
}

func NewServer(st *store.Store, cipher *secrets.Cipher, webDir, caDir string) *Server {
	if abs, err := filepath.Abs(caDir); err == nil {
		caDir = abs
	}
	return &Server{
		st: st, cipher: cipher, sessions: auth.NewSessions(), webDir: webDir, caDir: caDir,
		agentLimiter: newFailureLimiter(10, time.Minute),
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/login", s.login)
	mux.HandleFunc("POST /api/logout", s.withAuth(s.logout))
	mux.HandleFunc("GET /api/me", s.withAuth(s.me))
	mux.HandleFunc("POST /api/change-password", s.withAuth(s.changePassword))

	mux.HandleFunc("GET /api/agent/contract", s.agentContract)
	mux.HandleFunc("POST /api/agent/provision", s.agentProvision)
	mux.HandleFunc("POST /api/agent/feedback", s.submitAgentFeedback)
	mux.HandleFunc("GET /api/agent-tokens", s.withAuth(s.listAgentTokens))
	mux.HandleFunc("POST /api/agent-tokens", s.withAuth(s.createAgentToken))
	mux.HandleFunc("POST /api/agent-tokens/{id}/revoke", s.withAuth(s.revokeAgentToken))
	mux.HandleFunc("GET /api/agent-feedback", s.withAuth(s.listAgentFeedback))
	mux.HandleFunc("PUT /api/agent-feedback/{id}/status", s.withAuth(s.resolveAgentFeedback))

	mux.HandleFunc("GET /api/presets", s.withAuth(s.listPresets))
	mux.HandleFunc("POST /api/presets", s.withAuth(s.createPreset))
	mux.HandleFunc("GET /api/presets/{id}", s.withAuth(s.getPreset))
	mux.HandleFunc("PUT /api/presets/{id}", s.withAuth(s.updatePreset))
	mux.HandleFunc("DELETE /api/presets/{id}", s.withAuth(s.deletePreset))
	mux.HandleFunc("POST /api/presets/{id}/test", s.withAuth(s.testPreset))
	mux.HandleFunc("GET /api/presets/{id}/projects", s.withAuth(s.listProjects))
	mux.HandleFunc("POST /api/presets/{id}/projects", s.withAuth(s.createProject))

	mux.HandleFunc("GET /api/projects/{id}", s.withAuth(s.getProject))
	mux.HandleFunc("DELETE /api/projects/{id}", s.withAuth(s.deleteProject))
	mux.HandleFunc("POST /api/projects/{id}/refresh-grants", s.withAuth(s.refreshGrants))
	mux.HandleFunc("GET /api/projects/{id}/tables", s.withAuth(s.listTables))
	mux.HandleFunc("POST /api/projects/{id}/accounts", s.withAuth(s.createAccount))

	mux.HandleFunc("DELETE /api/accounts/{id}", s.withAuth(s.deleteAccount))
	mux.HandleFunc("POST /api/accounts/{id}/reset-password", s.withAuth(s.resetAccountPassword))
	mux.HandleFunc("GET /api/accounts/{id}/grants", s.withAuth(s.getGrants))
	mux.HandleFunc("PUT /api/accounts/{id}/grants", s.withAuth(s.putGrants))

	// 静态前端：hash 路由 SPA，只需根路径与三个资产。
	// no-cache：强制重验证（未变则 304），防止升级部署后浏览器长期持有旧版资产。
	serveStatic := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFile(w, r, s.webDir+"/"+name)
		}
	}
	webFiles := http.StripPrefix("/web/", http.FileServer(http.Dir(s.webDir)))
	mux.Handle("GET /web/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		webFiles.ServeHTTP(w, r)
	}))
	mux.HandleFunc("GET /{$}", serveStatic("index.html"))
	mux.HandleFunc("GET /app.js", serveStatic("app.js"))
	mux.HandleFunc("GET /style.css", serveStatic("style.css"))
	mux.HandleFunc("GET /api/audit-log", s.withAuth(s.listAudit))
	mux.HandleFunc("POST /api/audit-fallback/import", s.withAuth(s.importAuditFallback))
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	// 请求日志中间件：只记 /api/，一行含方法/路径/状态/耗时——性能定位的第一手证据
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: 200}
		mux.ServeHTTP(sw, r)
		if strings.HasPrefix(r.URL.Path, "/api/") {
			slog.Info("api 请求", "method", r.Method, "path", r.URL.Path,
				"status", sw.status, "ms", time.Since(start).Milliseconds(), "ip", clientIP(r))
		}
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// clientIP 取客户端 IP：反代场景优先 X-Real-IP / X-Forwarded-For 首个。
func clientIP(r *http.Request) string {
	if xri := r.Header.Get("X-Real-IP"); xri != "" {
		return strings.TrimSpace(xri)
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		return strings.TrimSpace(strings.Split(xff, ",")[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ---- 基础工具 ----

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v != nil {
		json.NewEncoder(w).Encode(v)
	}
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func pathID(r *http.Request) (int64, error) {
	return strconv.ParseInt(r.PathValue("id"), 10, 64)
}

// fail 统一错误映射。内部错误细节入日志，对外给中文摘要。
func (s *Server) fail(w http.ResponseWriter, err error, publicMsg string) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeErr(w, http.StatusNotFound, "记录不存在")
	case errors.Is(err, pgadmin.ErrBoundary):
		slog.Error("边界违例（不应发生）", "error", err)
		writeErr(w, http.StatusInternalServerError, "内部边界校验拒绝")
	default:
		slog.Error("请求处理失败", "error", err, "msg", publicMsg)
		writeErr(w, http.StatusInternalServerError, publicMsg+": "+oneLine(err))
	}
}

func oneLine(err error) string {
	msg := err.Error()
	if i := strings.IndexByte(msg, '\n'); i >= 0 {
		msg = msg[:i]
	}
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return msg
}

type ctxKey int

const ctxUser ctxKey = 0

func (s *Server) withAuth(next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		username, ok := s.sessions.Lookup(auth.TokenFrom(r))
		if !ok {
			writeErr(w, http.StatusUnauthorized, "未登录或会话已过期")
			return
		}
		next(w, r, username)
	}
}

// connInfoOf 取预设并解密密码，拼出连接信息。
func (s *Server) connInfoOf(p *store.Preset) (pgadmin.ConnInfo, error) {
	pw, err := s.cipher.Decrypt(p.PasswordEnc)
	if err != nil {
		return pgadmin.ConnInfo{}, err
	}
	return pgadmin.ConnInfo{
		Host:          p.Host,
		Port:          p.Port,
		User:          p.Superuser,
		Password:      pw,
		MaintenanceDB: p.MaintenanceDB,
		SSLMode:       p.SSLMode,
		SSLRootCert:   p.SSLRootCert,
	}, nil
}

// projectContext 项目操作三件套：项目、预设、连接信息。
func (s *Server) projectContext(projectID int64) (*store.Project, *store.Preset, pgadmin.ConnInfo, error) {
	proj, err := s.st.GetProject(projectID)
	if err != nil {
		return nil, nil, pgadmin.ConnInfo{}, err
	}
	preset, err := s.st.GetPreset(proj.PresetID)
	if err != nil {
		return nil, nil, pgadmin.ConnInfo{}, err
	}
	ci, err := s.connInfoOf(preset)
	if err != nil {
		return nil, nil, pgadmin.ConnInfo{}, err
	}
	return proj, preset, ci, nil
}
