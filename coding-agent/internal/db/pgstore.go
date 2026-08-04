package db

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// MCPCallRecord logs every MCP tool call for training data collection.
type MCPCallRecord struct {
	TaskID     string
	Server     string
	Tool       string
	ArgsJSON   map[string]interface{}
	ResultText string
	Success    bool
	ErrorText  string
	DurationMs int
}

// LLMInteractionRecord logs every LLM prompt/response pair for fine-tuning.
type LLMInteractionRecord struct {
	TaskID    string
	Role      string // "planner", "issue_file_selector", "issue_fix_writer", "reviewer"
	Prompt    string
	Response  string
	Model     string
	Provider  string
	DurationMs int
}

// PGStore writes coding agent data to Aiven PostgreSQL.
type PGStore struct {
	pool *pgxpool.Pool
}

// NewPGStore connects to PostgreSQL using the given URL.
func NewPGStore(ctx context.Context, databaseURL string) (*PGStore, error) {
	pool, err := pgxpool.New(ctx, urlToDSNpg(databaseURL))
	if err != nil {
		return nil, fmt.Errorf("failed to create pg pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}
	return &PGStore{pool: pool}, nil
}

func (p *PGStore) Close() {
	p.pool.Close()
}

// SaveTask upserts a task record into agent_tasks.
func (p *PGStore) SaveTask(ctx context.Context, r TaskRecord) error {
	filesJSON, _ := json.Marshal(r.FilesChanged)
	_, err := p.pool.Exec(ctx, `
		INSERT INTO agent_tasks
			(id, query, status, summary, files_changed, pr_number, pr_url, pr_title, tests_passed, error_text, created_at, completed_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		ON CONFLICT (id) DO UPDATE SET
			status=EXCLUDED.status, summary=EXCLUDED.summary,
			files_changed=EXCLUDED.files_changed, pr_number=EXCLUDED.pr_number,
			pr_url=EXCLUDED.pr_url, pr_title=EXCLUDED.pr_title,
			tests_passed=EXCLUDED.tests_passed, error_text=EXCLUDED.error_text,
			completed_at=EXCLUDED.completed_at
	`, r.ID, r.Query, r.Status, r.Summary, filesJSON,
		r.PRNumber, r.PRURL, r.PRTitle, r.TestsPassed, r.Error,
		r.CreatedAt, r.CompletedAt)
	return err
}

// SaveFix inserts a fix record into agent_fixes.
func (p *PGStore) SaveFix(ctx context.Context, r FixRecord) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO agent_fixes
			(id, task_id, issue_num, issue_url, issue_body, fix_diff, pr_url, repo_owner, repo_name, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (id) DO NOTHING
	`, r.ID, r.TaskID, r.IssueNum, r.IssueURL, r.IssueBody,
		r.FixDiff, r.PRURL, r.RepoOwner, r.RepoName, r.CreatedAt)
	return err
}

// SaveMCPCall inserts an MCP tool call record.
func (p *PGStore) SaveMCPCall(ctx context.Context, r MCPCallRecord) error {
	argsJSON, _ := json.Marshal(r.ArgsJSON)
	_, err := p.pool.Exec(ctx, `
		INSERT INTO agent_mcp_calls
			(task_id, server, tool, args_json, result_text, success, error_text, duration_ms, called_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
	`, r.TaskID, r.Server, r.Tool, argsJSON,
		r.ResultText, r.Success, r.ErrorText, r.DurationMs, time.Now())
	return err
}

// SaveLLMInteraction inserts an LLM prompt/response pair.
func (p *PGStore) SaveLLMInteraction(ctx context.Context, r LLMInteractionRecord) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO agent_llm_interactions
			(task_id, role, prompt, response, model, provider, duration_ms, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
	`, r.TaskID, r.Role, r.Prompt, r.Response,
		r.Model, r.Provider, r.DurationMs, time.Now())
	return err
}

// urlToDSNpg converts a postgres:// URL to DSN keyword=value format,
// handling passwords with special characters that break net/url parsing.
func urlToDSNpg(raw string) string {
	re := regexp.MustCompile(`^postgres(?:ql)?://([^:]+):(.+)@([^@:/]+):(\d+)/([^?]*)(\?.*)?$`)
	m := re.FindStringSubmatch(raw)
	if m == nil {
		return raw
	}
	user, password, host, port, dbname := m[1], m[2], m[3], m[4], m[5]
	queryStr := strings.TrimPrefix(m[6], "?")

	dsn := fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s",
		host, port, user, dsnQuotepg(password), dbname)

	if queryStr != "" {
		for _, kv := range strings.Split(queryStr, "&") {
			parts := strings.SplitN(kv, "=", 2)
			if len(parts) == 2 {
				dsn += fmt.Sprintf(" %s=%s", parts[0], dsnQuotepg(parts[1]))
			}
		}
	}
	return dsn
}

func dsnQuotepg(s string) string {
	if strings.ContainsAny(s, " '\\") {
		s = strings.ReplaceAll(s, `\`, `\\`)
		s = strings.ReplaceAll(s, `'`, `\'`)
		return "'" + s + "'"
	}
	return s
}
