package memory

import (
	"context"
	"fmt"
	"time"
)

// EnsureAutoLearn creates the ledger of article URLs the auto-learner has
// already read. Idempotent (mirrored by migration 00021).
func (m *Memory) EnsureAutoLearn(ctx context.Context) error {
	_, err := m.pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS autolearn_seen (
			url TEXT PRIMARY KEY,
			origin TEXT NOT NULL,
			seen_at TIMESTAMPTZ NOT NULL DEFAULT now()
		);
		CREATE INDEX IF NOT EXISTS idx_autolearn_seen_at ON autolearn_seen (seen_at)`)
	if err != nil {
		return fmt.Errorf("ensure autolearn: %w", err)
	}
	return nil
}

// MarkSeen records url; it reports false when it was already recorded.
func (m *Memory) MarkSeen(ctx context.Context, url, origin string) (bool, error) {
	tag, err := m.pool.Exec(ctx, `INSERT INTO autolearn_seen (url, origin) VALUES ($1, $2) ON CONFLICT DO NOTHING`, url, origin)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// FactsSince counts active facts per origin created at or after since,
// limited to the given origins.
func (m *Memory) FactsSince(ctx context.Context, since time.Time, origins []string) (map[string]int, error) {
	rows, err := m.pool.Query(ctx, `
		SELECT origin, COUNT(*) FROM memory_entries
		WHERE type = 'fact' AND created_at >= $1 AND origin = ANY($2)
		GROUP BY origin`, since, origins)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var o string
		var n int
		if err := rows.Scan(&o, &n); err != nil {
			return nil, err
		}
		out[o] = n
	}
	return out, rows.Err()
}

// PruneFacts deletes facts of the given origins older than cutoff (volatile
// news goes stale) and returns how many were removed.
func (m *Memory) PruneFacts(ctx context.Context, origins []string, cutoff time.Time) (int64, error) {
	tag, err := m.pool.Exec(ctx, `DELETE FROM memory_entries WHERE type = 'fact' AND origin = ANY($1) AND created_at < $2`, origins, cutoff)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
