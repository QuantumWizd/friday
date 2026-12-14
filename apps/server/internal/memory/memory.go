// Package memory provides Friday's long-term memory system.
//
// Each saved turn is stored as a 'conversation' entry with a short summary.
// Before answering a new question, relevant memories are searched —
// semantically via pgvector embeddings when an Embedder is set, topped up by
// Postgres full-text search — and injected into the LLM prompt so Friday
// remembers what was previously discussed.
//
// Entry types:
//   - conversation: a saved Q&A turn ("Asked about global warming, learned about CO2")
//   - fact:         a static fact extracted about the user or the world
//   - preference:   a user preference ("prefers concise answers", "likes bullet points")
package memory

import (
	"context"
	"fmt"
	"strconv"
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
	// TypeEvent is something Friday itself did or noticed (a trade, a stop hit,
	// the morning brief): its own activity log, searchable like any memory.
	TypeEvent EntryType = "event"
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

// Embedder turns text into vectors. inputType is "passage" for stored
// memories and "query" for searches (asymmetric retrieval models).
type Embedder func(ctx context.Context, inputs []string, inputType string) ([][]float32, error)

// Memory is the long-term memory store: Postgres full-text search, plus
// pgvector semantic search when an Embedder is configured.
type Memory struct {
	pool  *pgxpool.Pool
	embed Embedder
	log   func(format string, args ...any)
}

// New creates a Memory service using an existing connection pool.
func New(pool *pgxpool.Pool) *Memory {
	return &Memory{pool: pool, log: func(string, ...any) {}}
}

// SetEmbedder enables semantic search. Embedding failures (e.g. the free
// NVIDIA tier stalling) never break Store or Search — they fall back to
// keyword search.
func (m *Memory) SetEmbedder(e Embedder, logf func(format string, args ...any)) {
	m.embed = e
	if logf != nil {
		m.log = logf
	}
}

const (
	queryEmbedTimeout = 4 * time.Second
	// minSimilarity drops vector hits that are only vaguely related. Tuned for
	// nemotron-3.5-embed-1b: related text scores ~0.2-0.7, unrelated stays under ~0.12.
	minSimilarity = 0.18
)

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
	m.embedInBackground(e.ID, e.Content)
	return nil
}

// embedInBackground embeds a new entry without making the caller wait.
func (m *Memory) embedInBackground(id uuid.UUID, text string) {
	if m.embed == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := m.embedAndSave(ctx, []uuid.UUID{id}, []string{text}); err != nil {
			m.log("memory: embedding new entry failed (backfill will retry): %v", err)
		}
	}()
}

// Search returns up to limit entries relevant to query: semantic (vector)
// matches first, topped up with keyword matches.
func (m *Memory) Search(ctx context.Context, query string, limit int) ([]Entry, error) {
	out, err := m.search(ctx, query, limit)
	var ids []uuid.UUID
	for _, e := range out {
		if e.Type == TypeFact {
			ids = append(ids, e.ID)
		}
	}
	m.touch(ids)
	return out, err
}

func (m *Memory) search(ctx context.Context, query string, limit int) ([]Entry, error) {
	if limit <= 0 {
		limit = 5
	}
	var out []Entry
	seen := map[uuid.UUID]bool{}
	if m.embed != nil {
		vec, err := m.embedQuery(ctx, query)
		if err == nil {
			out, err = m.searchVector(ctx, vec, limit)
		}
		if err != nil {
			m.log("memory: vector search unavailable, using keyword search: %v", err)
		}
		for _, e := range out {
			seen[e.ID] = true
		}
	}
	if len(out) >= limit {
		return out, nil
	}
	kw, err := m.searchKeyword(ctx, query, limit)
	if err != nil {
		if len(out) > 0 {
			return out, nil
		}
		return nil, err
	}
	for _, e := range kw {
		if len(out) >= limit {
			break
		}
		if !seen[e.ID] {
			out = append(out, e)
		}
	}
	return out, nil
}

func (m *Memory) embedQuery(ctx context.Context, query string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, queryEmbedTimeout)
	defer cancel()
	vecs, err := m.embed(ctx, []string{query}, "query")
	if err != nil {
		return "", err
	}
	if len(vecs) != 1 {
		return "", fmt.Errorf("embedder returned %d vectors", len(vecs))
	}
	return vectorLiteral(vecs[0]), nil
}

func (m *Memory) searchVector(ctx context.Context, vec string, limit int) ([]Entry, error) {
	rows, err := m.pool.Query(ctx, `
		SELECT id, type, content, summary, session_id, turn_number, created_at
		FROM (
			SELECT *, 1 - (embedding <=> $1::halfvec) AS similarity
			FROM memory_entries
			WHERE embedding IS NOT NULL
			ORDER BY embedding <=> $1::halfvec
			LIMIT $2
		) hits
		WHERE similarity >= $3
		ORDER BY similarity DESC
	`, vec, limit, minSimilarity)
	if err != nil {
		return nil, fmt.Errorf("memory vector search: %w", err)
	}
	defer rows.Close()
	return scanEntries(rows)
}

// embedAndSave embeds texts as passages and stores the vectors on ids.
func (m *Memory) embedAndSave(ctx context.Context, ids []uuid.UUID, texts []string) error {
	vecs, err := m.embed(ctx, texts, "passage")
	if err != nil {
		return err
	}
	if len(vecs) != len(ids) {
		return fmt.Errorf("embedder returned %d vectors for %d texts", len(vecs), len(ids))
	}
	for i, id := range ids {
		if _, err := m.pool.Exec(ctx, `UPDATE memory_entries SET embedding = $1::halfvec WHERE id = $2`, vectorLiteral(vecs[i]), id); err != nil {
			return fmt.Errorf("memory save embedding: %w", err)
		}
	}
	return nil
}

// Backfill embeds every memory that doesn't have a vector yet (older
// entries, or ones whose embedding failed). Safe to run repeatedly.
func (m *Memory) Backfill(ctx context.Context) (int, error) {
	if m.embed == nil {
		return 0, nil
	}
	const batch = 16
	done := 0
	for {
		rows, err := m.pool.Query(ctx, `SELECT id, content FROM memory_entries WHERE embedding IS NULL ORDER BY created_at DESC LIMIT $1`, batch)
		if err != nil {
			return done, err
		}
		var ids []uuid.UUID
		var texts []string
		for rows.Next() {
			var id uuid.UUID
			var text string
			if err := rows.Scan(&id, &text); err != nil {
				rows.Close()
				return done, err
			}
			ids, texts = append(ids, id), append(texts, text)
		}
		rows.Close()
		if len(ids) == 0 {
			return done, nil
		}
		if err := m.embedAndSave(ctx, ids, texts); err != nil {
			return done, err
		}
		done += len(ids)
	}
}

// vectorLiteral formats v as pgvector's text input, e.g. "[0.1,0.2]".
func vectorLiteral(v []float32) string {
	var b strings.Builder
	b.Grow(len(v) * 10)
	b.WriteByte('[')
	for i, f := range v {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(float64(f), 'g', 6, 32))
	}
	b.WriteByte(']')
	return b.String()
}

func (m *Memory) searchKeyword(ctx context.Context, query string, limit int) ([]Entry, error) {
	rows, err := m.pool.Query(ctx, `
		SELECT id, type, content, summary, session_id, turn_number, created_at
		FROM memory_entries
		WHERE search_vector @@ plainto_tsquery('english', $1) AND COALESCE(status,'active') = 'active'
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
