package nim

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"
)

// ExportChatJSONL writes every successful archived chat call as one
// fine-tuning example per line, in the OpenAI/ChatML "messages" format that
// axolotl, TRL and Unsloth all accept:
//
//	{"messages":[...request messages..., {"role":"assistant","content":"..."}], "model":"..."}
func (a *Archive) ExportChatJSONL(ctx context.Context, w io.Writer, since time.Time) (int, error) {
	rows, err := a.pool.Query(ctx, `
		SELECT model,
		       request->'messages',
		       response->'choices'->0->'message'->>'content'
		FROM nim_calls
		WHERE kind = 'chat' AND status = 200 AND error IS NULL AND created_at >= $1
		  AND jsonb_typeof(request->'messages') = 'array'
		  AND response->'choices'->0->'message'->>'content' IS NOT NULL
		ORDER BY created_at`, since)
	if err != nil {
		return 0, fmt.Errorf("query chat calls: %w", err)
	}
	defer rows.Close()

	enc := json.NewEncoder(w)
	n := 0
	for rows.Next() {
		var model, answer string
		var msgs []map[string]any
		if err := rows.Scan(&model, &msgs, &answer); err != nil {
			return n, fmt.Errorf("scan chat call: %w", err)
		}
		if answer == "" {
			continue
		}
		msgs = append(msgs, map[string]any{"role": "assistant", "content": answer})
		if err := enc.Encode(map[string]any{"messages": msgs, "model": model}); err != nil {
			return n, err
		}
		n++
	}
	return n, rows.Err()
}

// ExportRawJSONL writes archived calls of one kind (or all kinds if kind is
// "") verbatim — request, response and metadata — one per line. Binary media
// is omitted; it stays in nim_calls.media.
func (a *Archive) ExportRawJSONL(ctx context.Context, w io.Writer, kind string, since time.Time) (int, error) {
	rows, err := a.pool.Query(ctx, `
		SELECT id::text, created_at, kind, model, endpoint, status, latency_ms,
		       request, response, media_type, error, (media IS NOT NULL)
		FROM nim_calls
		WHERE ($1 = '' OR kind = $1) AND created_at >= $2
		ORDER BY created_at`, kind, since)
	if err != nil {
		return 0, fmt.Errorf("query nim calls: %w", err)
	}
	defer rows.Close()

	enc := json.NewEncoder(w)
	n := 0
	for rows.Next() {
		var (
			id, k, model, endpoint string
			created                time.Time
			status, latency        int
			req, resp              json.RawMessage
			mediaType, errText     *string
			hasMedia               bool
		)
		if err := rows.Scan(&id, &created, &k, &model, &endpoint, &status, &latency, &req, &resp, &mediaType, &errText, &hasMedia); err != nil {
			return n, fmt.Errorf("scan nim call: %w", err)
		}
		if err := enc.Encode(map[string]any{
			"id": id, "created_at": created, "kind": k, "model": model, "endpoint": endpoint,
			"status": status, "latency_ms": latency, "request": req, "response": resp,
			"media_type": mediaType, "has_media": hasMedia, "error": errText,
		}); err != nil {
			return n, err
		}
		n++
	}
	return n, rows.Err()
}

// Stats summarises what has been collected so far.
type Stats struct {
	Total   int            `json:"total"`
	Failed  int            `json:"failed"`
	ByKind  map[string]int `json:"by_kind"`
	ByModel map[string]int `json:"by_model"`
}

func (a *Archive) Stats(ctx context.Context) (*Stats, error) {
	s := &Stats{ByKind: map[string]int{}, ByModel: map[string]int{}}
	if err := a.pool.QueryRow(ctx,
		`SELECT COUNT(*), COUNT(*) FILTER (WHERE error IS NOT NULL) FROM nim_calls`,
	).Scan(&s.Total, &s.Failed); err != nil {
		return nil, fmt.Errorf("count nim calls: %w", err)
	}
	rows, err := a.pool.Query(ctx, `SELECT kind, model, COUNT(*) FROM nim_calls GROUP BY kind, model`)
	if err != nil {
		return nil, fmt.Errorf("group nim calls: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var kind, model string
		var n int
		if err := rows.Scan(&kind, &model, &n); err != nil {
			return nil, err
		}
		s.ByKind[kind] += n
		s.ByModel[model] += n
	}
	return s, rows.Err()
}
