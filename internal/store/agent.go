package store

import (
	"database/sql"
	"errors"
	"time"
)

// AgentToken 是管理员签发的单次 provisioning 授权；明文 token 永不进入本结构。
type AgentToken struct {
	ID          int64
	PresetID    int64
	PresetName  string
	TokenHash   string
	ProjectName string
	Note        string
	CreatedBy   string
	ExpiresAt   time.Time
	UsedAt      sql.NullTime
	RevokedAt   sql.NullTime
	CreatedAt   time.Time
}

const agentTokenCols = `id,preset_id,preset_name,token_hash,project_name,note,created_by,expires_at,used_at,revoked_at,created_at`

func scanAgentToken(row interface{ Scan(...any) error }) (*AgentToken, error) {
	t := &AgentToken{}
	err := row.Scan(&t.ID, &t.PresetID, &t.PresetName, &t.TokenHash, &t.ProjectName,
		&t.Note, &t.CreatedBy, &t.ExpiresAt, &t.UsedAt, &t.RevokedAt, &t.CreatedAt)
	return t, err
}

func (s *Store) CreateAgentToken(t *AgentToken) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO agent_tokens(preset_id,preset_name,token_hash,project_name,note,created_by,expires_at)
		VALUES(?,?,?,?,?,?,?)`,
		t.PresetID, t.PresetName, t.TokenHash, t.ProjectName, t.Note, t.CreatedBy, t.ExpiresAt.UTC())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) GetAgentToken(id int64) (*AgentToken, error) {
	t, err := scanAgentToken(s.db.QueryRow(`SELECT `+agentTokenCols+` FROM agent_tokens WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return t, err
}

func (s *Store) GetAgentTokenByHash(hash string) (*AgentToken, error) {
	t, err := scanAgentToken(s.db.QueryRow(`SELECT `+agentTokenCols+` FROM agent_tokens WHERE token_hash=?`, hash))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return t, err
}

func (s *Store) ListAgentTokens() ([]*AgentToken, error) {
	rows, err := s.db.Query(`SELECT ` + agentTokenCols + ` FROM agent_tokens ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*AgentToken{}
	for rows.Next() {
		t, err := scanAgentToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ConsumeAgentToken 原子地把未使用、未吊销、未过期 token 标记为已用。
func (s *Store) ConsumeAgentToken(id int64, now time.Time) (bool, error) {
	now = now.UTC()
	res, err := s.db.Exec(`UPDATE agent_tokens SET used_at=?
		WHERE id=? AND used_at IS NULL AND revoked_at IS NULL AND expires_at > ?`, now, id, now)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (s *Store) RevokeAgentToken(id int64, now time.Time) error {
	res, err := s.db.Exec(`UPDATE agent_tokens SET revoked_at=? WHERE id=?`, now.UTC(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) CountActiveAgentTokens(presetID int64, now time.Time) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM agent_tokens
		WHERE preset_id=? AND used_at IS NULL AND revoked_at IS NULL AND expires_at > ?`, presetID, now.UTC()).Scan(&n)
	return n, err
}

// AgentFeedback 是 agent 对缺失能力与后续迭代需求的结构化反馈。
type AgentFeedback struct {
	ID                int64
	TokenID           int64
	Requester         string
	MissingCapability string
	Need              string
	Context           string
	Status            string
	ResolutionReason  string
	ResolvedBy        string
	ResolvedAt        sql.NullTime
	CreatedAt         time.Time
}

const agentFeedbackCols = `id,token_id,requester,missing_capability,need,context,status,resolution_reason,resolved_by,resolved_at,created_at`

func scanAgentFeedback(row interface{ Scan(...any) error }) (*AgentFeedback, error) {
	f := &AgentFeedback{}
	err := row.Scan(&f.ID, &f.TokenID, &f.Requester, &f.MissingCapability, &f.Need,
		&f.Context, &f.Status, &f.ResolutionReason, &f.ResolvedBy, &f.ResolvedAt, &f.CreatedAt)
	return f, err
}

func (s *Store) CreateAgentFeedback(f *AgentFeedback) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO agent_feedback(token_id,requester,missing_capability,need,context)
		VALUES(?,?,?,?,?)`, f.TokenID, f.Requester, f.MissingCapability, f.Need, f.Context)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) GetAgentFeedback(id int64) (*AgentFeedback, error) {
	f, err := scanAgentFeedback(s.db.QueryRow(`SELECT `+agentFeedbackCols+` FROM agent_feedback WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return f, err
}

func (s *Store) ListAgentFeedback(limit int) ([]*AgentFeedback, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.db.Query(`SELECT `+agentFeedbackCols+` FROM agent_feedback ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*AgentFeedback{}
	for rows.Next() {
		f, err := scanAgentFeedback(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) ResolveAgentFeedback(id int64, status, reason, actor string, now time.Time) error {
	res, err := s.db.Exec(`UPDATE agent_feedback SET status=?,resolution_reason=?,resolved_by=?,resolved_at=? WHERE id=?`,
		status, reason, actor, now.UTC(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
