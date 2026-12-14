// Package evolve lets Friday improve its own behaviour *with approval*: it
// logs how its tools perform, reflects weekly on that plus low-rated answers,
// and writes proposals. Nothing changes until the user approves a proposal;
// only approved ones ever reach the system prompt.
package evolve

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const schema = `
CREATE TABLE IF NOT EXISTS agent_tool_calls (
    id          BIGSERIAL PRIMARY KEY,
    tool        TEXT        NOT NULL,
    ok          BOOLEAN     NOT NULL,
    duration_ms INT         NOT NULL DEFAULT 0,
    question    TEXT        NOT NULL DEFAULT '',
    error       TEXT        NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_agent_tool_calls_created ON agent_tool_calls (created_at DESC);

CREATE TABLE IF NOT EXISTS learning_proposals (
    id         BIGSERIAL PRIMARY KEY,
    kind       TEXT        NOT NULL DEFAULT 'prompt_rule',
    text       TEXT        NOT NULL,
    evidence   TEXT        NOT NULL DEFAULT '',
    status     TEXT        NOT NULL DEFAULT 'pending',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    decided_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_learning_proposals_status ON learning_proposals (status);
`

// Schema is exported so the goose migration can mirror it.
func Schema() string { return schema }

// Proposal is a suggested behaviour change awaiting (or past) a decision.
type Proposal struct {
	ID        int64      `json:"id"`
	Kind      string     `json:"kind"` // prompt_rule | tool_hint
	Text      string     `json:"text"`
	Evidence  string     `json:"evidence"`
	Status    string     `json:"status"` // pending | approved | rejected
	CreatedAt time.Time  `json:"created_at"`
	DecidedAt *time.Time `json:"decided_at,omitempty"`
}

// ToolStat aggregates tool calls over a window.
type ToolStat struct {
	Tool    string  `json:"tool"`
	Calls   int     `json:"calls"`
	Errors  int     `json:"errors"`
	AvgMs   float64 `json:"avg_ms"`
	LastErr string  `json:"last_error,omitempty"`
}

type Store struct {
	pool *pgxpool.Pool

	mu       sync.Mutex
	rules    []string
	rulesAt  time.Time
	rulesTTL time.Duration
}

func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool, rulesTTL: time.Minute} }

func (s *Store) Ensure(ctx context.Context) error {
	if _, err := s.pool.Exec(ctx, schema); err != nil {
		return fmt.Errorf("create evolve tables: %w", err)
	}
	return nil
}

// QuestionKey is a short hash so the log shows repeats without keeping the
// user's words.
func QuestionKey(q string) string {
	h := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(q))))
	return hex.EncodeToString(h[:6])
}

// LogToolCall records one tool execution. Never blocks the caller for long.
func (s *Store) LogToolCall(tool string, ok bool, d time.Duration, question, errMsg string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if len(errMsg) > 300 {
		errMsg = errMsg[:300]
	}
	_, _ = s.pool.Exec(ctx, `INSERT INTO agent_tool_calls (tool, ok, duration_ms, question, error) VALUES ($1,$2,$3,$4,$5)`,
		tool, ok, int(d/time.Millisecond), QuestionKey(question), errMsg)
}

func (s *Store) ToolStats(ctx context.Context, since time.Time) ([]ToolStat, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT tool, COUNT(*), COUNT(*) FILTER (WHERE NOT ok), COALESCE(AVG(duration_ms),0),
		       COALESCE((SELECT error FROM agent_tool_calls e WHERE e.tool=c.tool AND NOT e.ok AND e.created_at >= $1 ORDER BY e.created_at DESC LIMIT 1),'')
		FROM agent_tool_calls c WHERE created_at >= $1 GROUP BY tool ORDER BY COUNT(*) DESC`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ToolStat
	for rows.Next() {
		var t ToolStat
		if err := rows.Scan(&t.Tool, &t.Calls, &t.Errors, &t.AvgMs, &t.LastErr); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// LowRated returns recent answers the user rated 1–2 stars.
func (s *Store) LowRated(ctx context.Context, since time.Time, limit int) ([][2]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT input, output FROM training_data
		WHERE rating IS NOT NULL AND rating <= 2 AND created_at >= $1
		ORDER BY created_at DESC LIMIT $2`, since, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][2]string
	for rows.Next() {
		var in, o string
		if err := rows.Scan(&in, &o); err != nil {
			return nil, err
		}
		out = append(out, [2]string{in, o})
	}
	return out, rows.Err()
}

func (s *Store) ListProposals(ctx context.Context, status string) ([]Proposal, error) {
	q := `SELECT id, kind, text, evidence, status, created_at, decided_at FROM learning_proposals`
	args := []any{}
	if status != "" {
		q += ` WHERE status = $1`
		args = append(args, status)
	}
	q += ` ORDER BY created_at DESC LIMIT 100`
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Proposal{}
	for rows.Next() {
		var p Proposal
		if err := rows.Scan(&p.ID, &p.Kind, &p.Text, &p.Evidence, &p.Status, &p.CreatedAt, &p.DecidedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) AddProposal(ctx context.Context, kind, text, evidence string) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx,
		`INSERT INTO learning_proposals (kind, text, evidence) VALUES ($1,$2,$3) RETURNING id`,
		kind, text, evidence).Scan(&id)
	return id, err
}

// Decide sets a pending proposal to approved/rejected, or moves an approved
// one to rejected (revoke). It returns false if no row changed.
func (s *Store) Decide(ctx context.Context, id int64, approve bool) (bool, error) {
	status, from := "rejected", `('pending','approved')`
	if approve {
		status, from = "approved", `('pending','rejected')`
	}
	tag, err := s.pool.Exec(ctx,
		`UPDATE learning_proposals SET status=$2, decided_at=NOW() WHERE id=$1 AND status IN `+from, id, status)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	s.rulesAt = time.Time{} // refresh the prompt rules on the next turn
	s.mu.Unlock()
	return tag.RowsAffected() > 0, nil
}

// ApprovedRules returns the text of approved proposals (cached briefly). This
// is the only path from the learning loop into the system prompt.
func (s *Store) ApprovedRules(ctx context.Context) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Since(s.rulesAt) < s.rulesTTL {
		return s.rules
	}
	rows, err := s.pool.Query(ctx, `SELECT text FROM learning_proposals WHERE status='approved' ORDER BY decided_at LIMIT 20`)
	if err != nil {
		return s.rules
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var t string
		if rows.Scan(&t) == nil {
			out = append(out, t)
		}
	}
	s.rules, s.rulesAt = out, time.Now()
	return s.rules
}
