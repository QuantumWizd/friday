package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Fact is one piece of learned knowledge: stored in memory_entries as a
// TypeFact row, with the topic, sources and origin that explain where it came
// from. Facts are saved automatically; the user can list, dispute or delete
// them (see api.KnowledgeHandler).
type Fact struct {
	ID         uuid.UUID `json:"id"`
	Topic      string    `json:"topic"`
	Text       string    `json:"text"`
	Sources    []string  `json:"sources"`
	Origin     string    `json:"origin"` // web | nasa | world | chat
	Confidence float64   `json:"confidence"`
	Status     string    `json:"status"` // active | disputed
	UseCount   int       `json:"use_count"`
	CreatedAt  time.Time `json:"created_at"`
}

// StoreFact saves a learned fact (and embeds it in the background when an
// Embedder is set, like Store does).
func (m *Memory) StoreFact(ctx context.Context, f Fact) error {
	if f.ID == (uuid.UUID{}) {
		f.ID = uuid.New()
	}
	if f.CreatedAt.IsZero() {
		f.CreatedAt = time.Now()
	}
	if f.Origin == "" {
		f.Origin = "web"
	}
	src, _ := json.Marshal(f.Sources)
	summary := f.Text
	if len(f.Sources) > 0 {
		summary += " (source: " + f.Sources[0] + ")"
	}
	content := f.Text
	if f.Topic != "" {
		content = f.Topic + ": " + f.Text // topic in the text helps both search modes
	}
	_, err := m.pool.Exec(ctx, `
		INSERT INTO memory_entries (id, type, content, summary, turn_number, created_at, topic, sources, origin, status, confidence)
		VALUES ($1, 'fact', $2, $3, 0, $4, $5, $6::jsonb, $7, 'active', $8)
	`, f.ID, content, summary, f.CreatedAt, f.Topic, string(src), f.Origin, f.Confidence)
	if err != nil {
		return fmt.Errorf("store fact: %w", err)
	}
	m.embedInBackground(f.ID, content)
	return nil
}

// SearchFacts returns active facts relevant to query (semantic + keyword,
// via Search), restricted to TypeFact.
func (m *Memory) SearchFacts(ctx context.Context, query string, limit int) ([]Fact, error) {
	entries, err := m.Search(ctx, query, limit*3)
	if err != nil {
		return nil, err
	}
	var ids []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for _, e := range entries {
		if e.Type == TypeFact && len(ids) < limit {
			ids = append(ids, e.ID)
			seen[e.ID] = true
		}
	}
	// A reworded question rarely contains every word of the stored facts, so
	// top up with facts that share at least two of the question's key words.
	if len(ids) < limit {
		for _, id := range m.relatedFactIDs(ctx, query, limit) {
			if !seen[id] && len(ids) < limit {
				ids = append(ids, id)
				seen[id] = true
			}
		}
	}
	return m.factsByID(ctx, ids)
}

var stopWords = map[string]bool{"the": true, "and": true, "how": true, "what": true, "why": true, "when": true, "where": true,
	"does": true, "did": true, "are": true, "was": true, "were": true, "into": true, "from": true, "with": true, "about": true,
	"tell": true, "explain": true, "that": true, "this": true, "these": true, "those": true, "can": true, "you": true, "your": true,
	"happens": true, "happen": true, "work": true, "works": true, "turn": true, "form": true}

// queryTerms returns the distinctive words of q: lower-case, 4+ letters, no
// filler words, unique.
func queryTerms(q string) []string {
	var words []string
	seen := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(q), func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') }) {
		if len(w) >= 4 && !stopWords[w] && !seen[w] {
			seen[w] = true
			words = append(words, w)
		}
	}
	return words
}

// stem crudely trims plural/verb endings so "holes" matches "hole".
func stem(w string) string {
	n := len(w) - 2
	if n < 4 {
		n = 4
	}
	if n > len(w) {
		n = len(w)
	}
	return w[:n]
}

// relatedScore counts how many of terms appear (by stem) in text.
func relatedScore(terms []string, text string) int {
	text = strings.ToLower(text)
	n := 0
	for _, t := range terms {
		if strings.Contains(text, stem(t)) {
			n++
		}
	}
	return n
}

// relatedFactIDs finds active facts that share at least two key words with
// query (or all of them, for one-word queries), best match first.
func (m *Memory) relatedFactIDs(ctx context.Context, query string, limit int) []uuid.UUID {
	terms := queryTerms(query)
	if len(terms) == 0 {
		return nil
	}
	need := 2
	if len(terms) < 2 {
		need = len(terms)
	}
	rows, err := m.pool.Query(ctx, `
		SELECT id, content FROM memory_entries
		WHERE type = 'fact' AND COALESCE(status,'active') = 'active'
		  AND search_vector @@ to_tsquery('english', $1)
		ORDER BY ts_rank(search_vector, to_tsquery('english', $1)) DESC
		LIMIT 80`, strings.Join(terms, " | "))
	if err != nil {
		return nil
	}
	defer rows.Close()
	type hit struct {
		id    uuid.UUID
		score int
	}
	var hits []hit
	for rows.Next() {
		var id uuid.UUID
		var content string
		if rows.Scan(&id, &content) != nil {
			continue
		}
		if sc := relatedScore(terms, content); sc >= need {
			hits = append(hits, hit{id, sc})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	var out []uuid.UUID
	for _, h := range hits {
		if len(out) >= limit {
			break
		}
		out = append(out, h.id)
	}
	return out
}

func (m *Memory) factsByID(ctx context.Context, ids []uuid.UUID) ([]Fact, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := m.pool.Query(ctx, factSelect+` WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, fmt.Errorf("facts by id: %w", err)
	}
	defer rows.Close()
	byID := map[uuid.UUID]Fact{}
	for rows.Next() {
		f, err := scanFact(rows)
		if err != nil {
			return nil, err
		}
		byID[f.ID] = f
	}
	out := make([]Fact, 0, len(ids)) // keep the relevance order of ids
	for _, id := range ids {
		if f, ok := byID[id]; ok {
			out = append(out, f)
		}
	}
	return out, rows.Err()
}

const factSelect = `SELECT id, COALESCE(topic,''), content, COALESCE(sources::text,'[]'), COALESCE(origin,'web'),
	COALESCE(confidence,0), COALESCE(status,'active'), COALESCE(use_count,0), created_at FROM memory_entries`

type rowScanner interface{ Scan(...any) error }

func scanFact(r rowScanner) (Fact, error) {
	var f Fact
	var src string
	if err := r.Scan(&f.ID, &f.Topic, &f.Text, &src, &f.Origin, &f.Confidence, &f.Status, &f.UseCount, &f.CreatedAt); err != nil {
		return f, err
	}
	_ = json.Unmarshal([]byte(src), &f.Sources)
	// content is "topic: text"; show just the text.
	if f.Topic != "" {
		f.Text = strings.TrimPrefix(f.Text, f.Topic+": ")
	}
	return f, nil
}

// ListFacts returns learned facts newest first, optionally filtered by a
// topic/text substring, including disputed ones (so they can be reviewed).
func (m *Memory) ListFacts(ctx context.Context, q string, limit int) ([]Fact, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	args := []any{limit}
	where := ` WHERE type = 'fact'`
	if q = strings.TrimSpace(q); q != "" {
		where += ` AND (topic ILIKE $2 OR content ILIKE $2)`
		args = append(args, "%"+q+"%")
	}
	rows, err := m.pool.Query(ctx, factSelect+where+` ORDER BY created_at DESC LIMIT $1`, args...)
	if err != nil {
		return nil, fmt.Errorf("list facts: %w", err)
	}
	defer rows.Close()
	out := []Fact{}
	for rows.Next() {
		f, err := scanFact(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// SetFactStatus marks a fact active or disputed (disputed facts are never
// returned to the agent).
func (m *Memory) SetFactStatus(ctx context.Context, id uuid.UUID, status string) error {
	if status != "active" && status != "disputed" {
		return fmt.Errorf("invalid status %q", status)
	}
	tag, err := m.pool.Exec(ctx, `UPDATE memory_entries SET status = $2 WHERE id = $1 AND type = 'fact'`, id, status)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("fact not found")
	}
	return nil
}

// DeleteFact removes a learned fact.
func (m *Memory) DeleteFact(ctx context.Context, id uuid.UUID) error {
	tag, err := m.pool.Exec(ctx, `DELETE FROM memory_entries WHERE id = $1 AND type = 'fact'`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("fact not found")
	}
	return nil
}

// touch bumps use_count/last_used_at for facts that were just retrieved.
func (m *Memory) touch(ids []uuid.UUID) {
	if len(ids) == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = m.pool.Exec(ctx, `UPDATE memory_entries SET use_count = COALESCE(use_count,0)+1, last_used_at = now() WHERE id = ANY($1)`, ids)
	}()
}

// ── learning ledger (cooldown + daily budget) ────────────────────────────────

// NormalizeTopic makes topic keys comparable: lower-case, single spaces.
func NormalizeTopic(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}

// LastLearned returns when topic was last learned, if ever.
func (m *Memory) LastLearned(ctx context.Context, topic string) (time.Time, bool, error) {
	var t time.Time
	err := m.pool.QueryRow(ctx, `SELECT learned_at FROM knowledge_topics WHERE topic = $1`, NormalizeTopic(topic)).Scan(&t)
	if err != nil {
		if strings.Contains(err.Error(), "no rows") {
			return time.Time{}, false, nil
		}
		return time.Time{}, false, err
	}
	return t, true, nil
}

// LearnedToday counts topics researched on demand (origin 'web') in the last
// 24 hours. Automatic feed learning is budgeted separately.
func (m *Memory) LearnedToday(ctx context.Context) (int, error) {
	var n int
	err := m.pool.QueryRow(ctx, `SELECT COUNT(*) FROM knowledge_topics WHERE origin = 'web' AND learned_at > now() - interval '24 hours'`).Scan(&n)
	return n, err
}

// RecordLearned notes that topic was learned (adding facts new facts).
func (m *Memory) RecordLearned(ctx context.Context, topic, origin string, facts int) error {
	_, err := m.pool.Exec(ctx, `
		INSERT INTO knowledge_topics (topic, origin, facts_added, learned_at) VALUES ($1, $2, $3, now())
		ON CONFLICT (topic) DO UPDATE SET learned_at = now(), facts_added = knowledge_topics.facts_added + EXCLUDED.facts_added, origin = EXCLUDED.origin
	`, NormalizeTopic(topic), origin, facts)
	return err
}
