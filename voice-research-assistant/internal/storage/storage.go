package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raghulr/voice-research-assistant/internal/models"
)

type Storage struct {
	pool *pgxpool.Pool
}

// urlToDSN converts a postgres:// URL to PostgreSQL DSN keyword=value format.
// DSN format accepts any password characters without URL-encoding, which fixes
// the "invalid userinfo" error when Aiven passwords contain @, !, # etc.
//
// postgres://user:p@ss!@host:5432/db?sslmode=require
// →  host=host port=5432 user=user password=p@ss! dbname=db sslmode=require
func urlToDSN(raw string) string {
	// Regex extracts each part without relying on net/url
	// password group (.+?) is non-greedy; we anchor on the LAST @host pattern
	re := regexp.MustCompile(`^postgres(?:ql)?://([^:]+):(.+)@([^@:/]+):(\d+)/([^?]*)(\?.*)?$`)
	m := re.FindStringSubmatch(raw)
	if m == nil {
		return raw // unrecognised format — pass through unchanged
	}
	user := m[1]
	password := m[2]
	host := m[3]
	port := m[4]
	dbname := m[5]
	queryStr := strings.TrimPrefix(m[6], "?")

	dsn := fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s",
		host, port, user, dsnQuote(password), dbname)

	// Append query params (e.g. sslmode=require)
	if queryStr != "" {
		for _, kv := range strings.Split(queryStr, "&") {
			parts := strings.SplitN(kv, "=", 2)
			if len(parts) == 2 {
				dsn += fmt.Sprintf(" %s=%s", parts[0], dsnQuote(parts[1]))
			}
		}
	}
	return dsn
}

// dsnQuote wraps a DSN value in single quotes if it contains spaces,
// single quotes, or backslashes (the only chars that need escaping in DSN).
func dsnQuote(s string) string {
	if strings.ContainsAny(s, " '\\") {
		s = strings.ReplaceAll(s, `\`, `\\`)
		s = strings.ReplaceAll(s, `'`, `\'`)
		return "'" + s + "'"
	}
	return s
}

func New(ctx context.Context, databaseURL string) (*Storage, error) {
	pool, err := pgxpool.New(ctx, urlToDSN(databaseURL))
	if err != nil {
		return nil, fmt.Errorf("failed to create connection pool: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	return &Storage{pool: pool}, nil
}

func (s *Storage) Close() {
	s.pool.Close()
}

// Pool returns the underlying connection pool so other packages (e.g. memory)
// can share the same pool without opening a second connection.
func (s *Storage) Pool() *pgxpool.Pool {
	return s.pool
}

func (s *Storage) CreateDraft(ctx context.Context, req *models.CreateDraftRequest) (*models.NoteDraft, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	draftID := uuid.New()
	draft := &models.NoteDraft{
		ID:        draftID,
		Title:     req.Title,
		Content:   req.Content,
		CreatedBy: req.CreatedBy,
		Status:    models.DraftStatusPending,
		CreatedAt: time.Now(),
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO note_drafts (id, title, content, created_by, status, created_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, draft.ID, draft.Title, draft.Content, draft.CreatedBy, draft.Status, draft.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("failed to insert draft: %w", err)
	}

	for _, citation := range req.Citations {
		_, err = tx.Exec(ctx, `
			INSERT INTO note_draft_sources (draft_id, url, title)
			VALUES ($1, $2, $3)
		`, draftID, citation.URL, citation.Title)
		if err != nil {
			return nil, fmt.Errorf("failed to insert draft source: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("failed to commit transaction: %w", err)
	}

	return draft, nil
}

func (s *Storage) ApproveDraft(ctx context.Context, draftID uuid.UUID, approvedBy string) (*models.Note, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	var draft models.NoteDraft
	err = tx.QueryRow(ctx, `
		SELECT id, title, content, created_by, status
		FROM note_drafts
		WHERE id = $1
	`, draftID).Scan(&draft.ID, &draft.Title, &draft.Content, &draft.CreatedBy, &draft.Status)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch draft: %w", err)
	}

	if draft.Status != models.DraftStatusPending {
		return nil, fmt.Errorf("draft is not pending approval")
	}

	now := time.Now()
	_, err = tx.Exec(ctx, `
		UPDATE note_drafts
		SET status = $1, approved_at = $2, approved_by = $3
		WHERE id = $4
	`, models.DraftStatusApproved, now, approvedBy, draftID)
	if err != nil {
		return nil, fmt.Errorf("failed to update draft status: %w", err)
	}

	noteID := uuid.New()
	_, err = tx.Exec(ctx, `
		INSERT INTO notes (id, created_at, latest_version)
		VALUES ($1, $2, 1)
	`, noteID, now)
	if err != nil {
		return nil, fmt.Errorf("failed to create note: %w", err)
	}

	versionID := uuid.New()
	_, err = tx.Exec(ctx, `
		INSERT INTO note_versions (id, note_id, version, title, content, created_by, created_at)
		VALUES ($1, $2, 1, $3, $4, $5, $6)
	`, versionID, noteID, draft.Title, draft.Content, approvedBy, now)
	if err != nil {
		return nil, fmt.Errorf("failed to create note version: %w", err)
	}

	rows, err := tx.Query(ctx, `
		SELECT url, title
		FROM note_draft_sources
		WHERE draft_id = $1
	`, draftID)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch draft sources: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var url, title string
		if err := rows.Scan(&url, &title); err != nil {
			return nil, fmt.Errorf("failed to scan draft source: %w", err)
		}

		_, err = tx.Exec(ctx, `
			INSERT INTO note_sources (note_version_id, url, title)
			VALUES ($1, $2, $3)
		`, versionID, url, title)
		if err != nil {
			return nil, fmt.Errorf("failed to insert note source: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("failed to commit transaction: %w", err)
	}

	return &models.Note{
		ID:            noteID,
		CreatedAt:     now,
		LatestVersion: 1,
	}, nil
}

func (s *Storage) GetNote(ctx context.Context, noteID uuid.UUID) (*models.NoteVersion, []models.Citation, error) {
	var version models.NoteVersion
	err := s.pool.QueryRow(ctx, `
		SELECT nv.id, nv.note_id, nv.version, nv.title, nv.content, nv.created_at, nv.created_by
		FROM note_versions nv
		JOIN notes n ON n.id = nv.note_id
		WHERE nv.note_id = $1 AND nv.version = n.latest_version
	`, noteID).Scan(&version.ID, &version.NoteID, &version.Version, &version.Title, &version.Content, &version.CreatedAt, &version.CreatedBy)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to fetch note: %w", err)
	}

	rows, err := s.pool.Query(ctx, `
		SELECT url, title
		FROM note_sources
		WHERE note_version_id = $1
	`, version.ID)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to fetch sources: %w", err)
	}
	defer rows.Close()

	var citations []models.Citation
	for rows.Next() {
		var c models.Citation
		if err := rows.Scan(&c.URL, &c.Title); err != nil {
			return nil, nil, fmt.Errorf("failed to scan source: %w", err)
		}
		citations = append(citations, c)
	}

	return &version, citations, nil
}

func (s *Storage) ListNotes(ctx context.Context, search string, limit, offset int) ([]models.Note, error) {
	query := `
		SELECT n.id, n.created_at, n.latest_version
		FROM notes n
		JOIN note_versions nv ON nv.note_id = n.id AND nv.version = n.latest_version
	`
	args := []interface{}{}
	argIdx := 1

	if search != "" {
		query += fmt.Sprintf(" WHERE nv.title ILIKE $%d OR nv.content ILIKE $%d", argIdx, argIdx)
		args = append(args, "%"+search+"%")
		argIdx++
	}

	query += " ORDER BY n.created_at DESC"
	query += fmt.Sprintf(" LIMIT $%d OFFSET $%d", argIdx, argIdx+1)
	args = append(args, limit, offset)

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to list notes: %w", err)
	}
	defer rows.Close()

	var notes []models.Note
	for rows.Next() {
		var n models.Note
		if err := rows.Scan(&n.ID, &n.CreatedAt, &n.LatestVersion); err != nil {
			return nil, fmt.Errorf("failed to scan note: %w", err)
		}
		notes = append(notes, n)
	}

	return notes, nil
}

func (s *Storage) LogAudit(ctx context.Context, log *models.AuditLog) error {
	inputJSON, _ := json.Marshal(log.InputJSON)
	outputJSON, _ := json.Marshal(log.OutputJSON)

	_, err := s.pool.Exec(ctx, `
		INSERT INTO audit_logs (id, actor, action, request_id, input_json, output_json, success, error_text, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
	`, uuid.New(), log.Actor, log.Action, log.RequestID, inputJSON, outputJSON, log.Success, log.ErrorText, time.Now())
	if err != nil {
		return fmt.Errorf("failed to log audit: %w", err)
	}

	return nil
}

func (s *Storage) GetAuditLogs(ctx context.Context, limit, offset int) ([]models.AuditLog, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, created_at, actor, action, request_id, input_json, output_json, success, error_text
		FROM audit_logs
		ORDER BY created_at DESC
		LIMIT $1 OFFSET $2
	`, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch audit logs: %w", err)
	}
	defer rows.Close()

	var logs []models.AuditLog
	for rows.Next() {
		var log models.AuditLog
		var inputJSON, outputJSON []byte
		if err := rows.Scan(&log.ID, &log.CreatedAt, &log.Actor, &log.Action, &log.RequestID, &inputJSON, &outputJSON, &log.Success, &log.ErrorText); err != nil {
			return nil, fmt.Errorf("failed to scan audit log: %w", err)
		}

		if len(inputJSON) > 0 {
			json.Unmarshal(inputJSON, &log.InputJSON)
		}
		if len(outputJSON) > 0 {
			json.Unmarshal(outputJSON, &log.OutputJSON)
		}

		logs = append(logs, log)
	}

	return logs, nil
}

// ── Voice session storage ─────────────────────────────────────────────────────

func (s *Storage) CreateVoiceSession(ctx context.Context) (*models.VoiceSession, error) {
	session := &models.VoiceSession{
		ID:        uuid.New(),
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
		Status:    "active",
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO voice_sessions (id, created_at, updated_at, status)
		VALUES ($1, $2, $3, $4)
	`, session.ID, session.CreatedAt, session.UpdatedAt, session.Status)
	if err != nil {
		return nil, fmt.Errorf("failed to create voice session: %w", err)
	}
	return session, nil
}

func (s *Storage) SaveVoiceTurn(ctx context.Context, turn *models.VoiceTurn) error {
	correctionsJSON, _ := json.Marshal(turn.Corrections)
	modelRespJSON, _ := json.Marshal(turn.ModelResponses)
	qt := turn.QuestionType
	if qt == "" {
		qt = "research"
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO voice_turns
			(id, session_id, turn_number, question, answer, corrections, final_answer,
			 model_responses, selected_provider, question_type, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
	`, turn.ID, turn.SessionID, turn.TurnNumber,
		turn.Question, turn.Answer, correctionsJSON, turn.FinalAnswer,
		modelRespJSON, turn.SelectedProvider, qt, turn.CreatedAt)
	if err != nil {
		return fmt.Errorf("failed to save voice turn: %w", err)
	}
	_, _ = s.pool.Exec(ctx, `UPDATE voice_sessions SET updated_at=NOW() WHERE id=$1`, turn.SessionID)
	return nil
}

func (s *Storage) CompleteVoiceSession(ctx context.Context, sessionID uuid.UUID) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE voice_sessions SET status='completed', updated_at=NOW() WHERE id=$1`, sessionID)
	return err
}

func (s *Storage) GetVoiceSession(ctx context.Context, sessionID uuid.UUID) (*models.VoiceSession, []models.VoiceTurn, error) {
	var session models.VoiceSession
	err := s.pool.QueryRow(ctx, `
		SELECT id, created_at, updated_at, status FROM voice_sessions WHERE id=$1
	`, sessionID).Scan(&session.ID, &session.CreatedAt, &session.UpdatedAt, &session.Status)
	if err != nil {
		return nil, nil, fmt.Errorf("session not found: %w", err)
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id, session_id, turn_number, question, answer, corrections, final_answer,
		       model_responses, selected_provider, created_at
		FROM voice_turns WHERE session_id=$1 ORDER BY turn_number ASC
	`, sessionID)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to fetch turns: %w", err)
	}
	defer rows.Close()

	var turns []models.VoiceTurn
	for rows.Next() {
		var t models.VoiceTurn
		var correctionsJSON, modelRespJSON []byte
		if err := rows.Scan(&t.ID, &t.SessionID, &t.TurnNumber,
			&t.Question, &t.Answer, &correctionsJSON, &t.FinalAnswer,
			&modelRespJSON, &t.SelectedProvider, &t.CreatedAt); err != nil {
			return nil, nil, err
		}
		if len(correctionsJSON) > 0 {
			json.Unmarshal(correctionsJSON, &t.Corrections)
		}
		if len(modelRespJSON) > 0 {
			json.Unmarshal(modelRespJSON, &t.ModelResponses)
		}
		turns = append(turns, t)
	}

	return &session, turns, nil
}
