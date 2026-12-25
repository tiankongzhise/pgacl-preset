package api

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"github.com/tiankongzhise/pgacl-preset/internal/store"
)

func genAgentToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "pgacl_at_" + base64.RawURLEncoding.EncodeToString(buf), nil
}

func hashAgentToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func agentTokenStatus(t *store.AgentToken, now time.Time) string {
	if t.RevokedAt.Valid {
		return "revoked"
	}
	if t.UsedAt.Valid {
		return "used"
	}
	if !t.ExpiresAt.After(now) {
		return "expired"
	}
	return "active"
}

func agentTokenUsageStatus(t *store.AgentToken) string {
	if t.UsedAt.Valid {
		return "used"
	}
	return "unused"
}

func agentTokenValidityStatus(t *store.AgentToken, now time.Time) string {
	if t.RevokedAt.Valid {
		return "revoked"
	}
	if !t.ExpiresAt.After(now) {
		return "expired"
	}
	return "valid"
}

type agentTokenRejection struct {
	status int
	msg    string
}

func (s *Server) rejectAgentAuth(r *http.Request, scope string, status int, msg string) *agentTokenRejection {
	key := scope + "|" + directIP(r.RemoteAddr)
	if !s.agentLimiter.recordFailure(key) {
		return &agentTokenRejection{status: http.StatusTooManyRequests, msg: "认证失败次数过多，请稍后再试"}
	}
	return &agentTokenRejection{status: status, msg: msg}
}

// agentTokenFromRequest 校验 Bearer token。allowUsed 只用于 feedback 这类非 provisioning 低风险端点。
func (s *Server) agentTokenFromRequest(r *http.Request, scope string, allowUsed bool) (*store.AgentToken, *agentTokenRejection) {
	h := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(h, "Bearer ") || strings.TrimSpace(strings.TrimPrefix(h, "Bearer ")) == "" {
		return nil, s.rejectAgentAuth(r, scope, http.StatusUnauthorized, "缺少或非法 Bearer token")
	}
	token := strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
	tok, err := s.st.GetAgentTokenByHash(hashAgentToken(token))
	if err != nil {
		return nil, s.rejectAgentAuth(r, scope, http.StatusUnauthorized, "access token 无效")
	}
	now := time.Now().UTC()
	if tok.RevokedAt.Valid {
		return nil, s.rejectAgentAuth(r, scope, http.StatusForbidden, "access token 已吊销")
	}
	if !tok.ExpiresAt.After(now) {
		return nil, s.rejectAgentAuth(r, scope, http.StatusGone, "access token 已过期")
	}
	if tok.UsedAt.Valid && !allowUsed {
		return nil, s.rejectAgentAuth(r, scope, http.StatusGone, "access token 已使用")
	}
	return tok, nil
}

func formatAgentTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

func formatAgentNullTime(t sql.NullTime) string {
	if !t.Valid {
		return ""
	}
	return formatAgentTime(t.Time)
}
