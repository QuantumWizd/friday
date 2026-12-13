// Package nim talks to NVIDIA's hosted NIM APIs (build.nvidia.com) — chat,
// embeddings, biology/drug-discovery models, and Riva speech — and archives
// every request/response pair to Postgres (nim_calls) so the data can be used
// to fine-tune our own model later.
package nim

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"

	"github.com/raghulr/voice-research-assistant/internal/middleware"
)

// maxMediaBytes caps how much binary payload a single archived call keeps.
const maxMediaBytes = 20 << 20

// Call is one archived NIM interaction.
type Call struct {
	Kind      string
	Model     string
	Endpoint  string
	Status    int
	Latency   time.Duration
	Request   []byte // JSON (or arbitrary text, which gets wrapped as a JSON string)
	Response  []byte // JSON (or arbitrary text, which gets wrapped as a JSON string)
	Media     []byte
	MediaType string
	Err       error
	RequestID string
}

// Archive persists Calls to the nim_calls table. A nil *Archive is valid and
// drops everything, so callers never have to nil-check.
type Archive struct {
	pool    *pgxpool.Pool
	log     *zap.Logger
	warnOne sync.Once
}

func NewArchive(pool *pgxpool.Pool, log *zap.Logger) *Archive {
	return &Archive{pool: pool, log: log}
}

// Record stores c asynchronously — archiving must never slow down or break a
// user-facing turn.
func (a *Archive) Record(ctx context.Context, c Call) {
	if a == nil || a.pool == nil {
		return
	}
	if c.RequestID == "" {
		c.RequestID = requestIDFrom(ctx)
	}
	go a.insert(c)
}

func (a *Archive) insert(c Call) {
	var errText *string
	if c.Err != nil {
		s := c.Err.Error()
		errText = &s
	}
	media := c.Media
	if len(media) > maxMediaBytes {
		media = media[:maxMediaBytes]
	}
	var mediaType *string
	if len(media) > 0 {
		mediaType = &c.MediaType
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := a.pool.Exec(ctx, `
		INSERT INTO nim_calls (kind, model, endpoint, status, latency_ms, request, response, media, media_type, error, request_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		c.Kind, c.Model, c.Endpoint, c.Status, int(c.Latency.Milliseconds()),
		asJSON(c.Request), asJSON(c.Response), media, mediaType, errText, c.RequestID,
	)
	if err != nil {
		// Most likely the 00012 migration hasn't been applied — say so once
		// rather than spamming the log on every call.
		a.warnOne.Do(func() {
			a.log.Warn("nim archive: failed to store call (is migration 00012_nim_calls applied?)", zap.Error(err))
		})
	}
}

// asJSON returns b as a JSONB-safe value: valid JSON passes through, anything
// else is stored as a JSON string, and empty input becomes SQL NULL.
func asJSON(b []byte) []byte {
	if len(b) == 0 {
		return nil
	}
	if json.Valid(b) {
		// Postgres JSONB rejects NUL characters even when escaped.
		return bytes.ReplaceAll(b, []byte(`\u0000`), nil)
	}
	s := string(b)
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	out, _ := json.Marshal(s)
	return out
}

func requestIDFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(middleware.RequestIDKey).(string); ok {
		return v
	}
	return ""
}
