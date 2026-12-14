package memory

import (
	"context"
	"fmt"
)

// UseEmbedModel records which embedding model produced the stored vectors.
// Vectors from different models aren't comparable, so when the configured model
// differs from the recorded one (or none was recorded but vectors exist) the
// old vectors are cleared and Backfill re-embeds everything with the new model.
// It returns how many vectors were cleared.
func (m *Memory) UseEmbedModel(ctx context.Context, model string) (int64, error) {
	if _, err := m.pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS memory_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		return 0, fmt.Errorf("memory_meta: %w", err)
	}
	var current string
	_ = m.pool.QueryRow(ctx, `SELECT value FROM memory_meta WHERE key = 'embed_model'`).Scan(&current)
	if current == model {
		return 0, nil
	}
	tag, err := m.pool.Exec(ctx, `UPDATE memory_entries SET embedding = NULL WHERE embedding IS NOT NULL`)
	if err != nil {
		return 0, fmt.Errorf("clear old embeddings: %w", err)
	}
	if _, err := m.pool.Exec(ctx, `
		INSERT INTO memory_meta (key, value) VALUES ('embed_model', $1)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, model); err != nil {
		return 0, fmt.Errorf("record embed model: %w", err)
	}
	return tag.RowsAffected(), nil
}
