// Package memory provides Friday's long-term memory system.
//
// Each saved voice turn is stored as a 'conversation' entry with a short summary.
// Before answering a new question, relevant memories are searched via Postgres
// full-text search and injected into the LLM prompt so Friday remembers
// what was previously discussed.
//
// Entry types:
//   - conversation: a saved Q&A turn ("Asked about global warming, learned about CO2")
//   - fact:         a static fact extracted about the user or the world
//   - preference:   a user preference ("prefers concise answers", "likes bullet points")
package memory

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type EntryType string

const (
	TypeConversation EntryType = "conversation"
	TypeFact         EntryType = "fact"
	TypePreference   EntryType = "preference"
)

// Entry is one memory record.
type Entry struct {
	ID         uuid.UUID
	Type       EntryType
	Content    string     // full text (used for search)
	Summary    string     // short label shown in UI
	SessionID  *uuid.UUID // link back to the voice session, if any
	TurnNumber int
	CreatedAt  time.Time
}

// Memory is the long-term memory store backed by Postgres FTS.
type Memory struct {
	pool *pgxpool.Pool
}

// New creates a Memory service using an existing connection pool.
func New(pool *pgxpool.Pool) *Memory {
	return &Memory{pool: pool}
}

// Store saves a new memory entry. ID and CreatedAt are set if zero.
func (m *Memory) Store(ctx context.Context, e Entry) error {
	if e.ID == (uuid.UUID{}) {
		e.ID = uuid.New()
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now()
	}
	_, err := m.pool.Exec(ctx, `
		INSERT INTO memory_entries (id, type, content, summary, session_id, turn_number, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, e.ID, string(e.Type), e.Content, e.Summary, e.SessionID, e.TurnNumber, e.CreatedAt)
	if err != nil {
		return fmt.Errorf("memory store: %w", err)
	}
	return nil
}

// Search returns up to limit entries relevant to query using Postgres FTS.
// Falls back to recent entries if query produces no results.
func (m *Memory) Search(ctx context.Context, query string, limit int) ([]Entry, error) {
	if limit <= 0 {
		limit = 5
	}
	rows, err := m.pool.Query(ctx, `
		SELECT id, type, content, summary, session_id, turn_number, created_at
		FROM memory_entries
		WHERE search_vector @@ plainto_tsquery('english', $1)
		ORDER BY ts_rank(search_vector, plainto_tsquery('english', $1)) DESC,
		         created_at DESC
		LIMIT $2
	`, query, limit)
	if err != nil {
		return nil, fmt.Errorf("memory search: %w", err)
	}
	defer rows.Close()

	entries, err := scanEntries(rows)
	if err != nil {
		return nil, err
	}
	return entries, nil
}

// GetRecent returns the most recent limit entries across all types.
func (m *Memory) GetRecent(ctx context.Context, limit int) ([]Entry, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := m.pool.Query(ctx, `
		SELECT id, type, content, summary, session_id, turn_number, created_at
		FROM memory_entries
		ORDER BY created_at DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("memory recent: %w", err)
	}
	defer rows.Close()
	return scanEntries(rows)
}

// Count returns total number of stored memories.
func (m *Memory) Count(ctx context.Context) (int64, error) {
	var n int64
	err := m.pool.QueryRow(ctx, `SELECT COUNT(*) FROM memory_entries`).Scan(&n)
	return n, err
}

// BuildContext formats relevant memories as a short context block for LLM injection.
// Returns empty string if no memories found.
func BuildContext(entries []Entry) string {
	if len(entries) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Relevant context from previous conversations:\n")
	for _, e := range entries {
		b.WriteString("- ")
		b.WriteString(e.Summary)
		b.WriteString(" (")
		b.WriteString(e.CreatedAt.Format("Jan 2"))
		b.WriteString(")\n")
	}
	return b.String()
}

// MakeSummary creates a short summary string for a conversation entry.
func MakeSummary(question, answer string) string {
	q := question
	if len(q) > 120 {
		q = q[:120] + "..."
	}
	a := answer
	if len(a) > 200 {
		a = a[:200] + "..."
	}
	return fmt.Sprintf("Q: %s | A: %s", q, a)
}

func scanEntries(rows interface {
	Next() bool
	Scan(...any) error
	Err() error
}) ([]Entry, error) {
	var entries []Entry
	for rows.Next() {
		var e Entry
		var sessionID *uuid.UUID
		if err := rows.Scan(&e.ID, &e.Type, &e.Content, &e.Summary,
			&sessionID, &e.TurnNumber, &e.CreatedAt); err != nil {
			return nil, err
		}
		e.SessionID = sessionID
		entries = append(entries, e)
	}
	return entries, rows.Err()
}
