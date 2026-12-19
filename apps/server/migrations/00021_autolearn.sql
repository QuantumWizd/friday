-- +goose Up
CREATE TABLE IF NOT EXISTS autolearn_seen (
    url TEXT PRIMARY KEY,
    origin TEXT NOT NULL,
    seen_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_autolearn_seen_at ON autolearn_seen (seen_at);

-- +goose Down
DROP TABLE IF EXISTS autolearn_seen;
