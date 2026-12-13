-- +goose Up
-- +goose StatementBegin

-- Friday's long-term memory: stores every saved conversation turn
-- and any extracted facts/preferences for future context injection.
CREATE TABLE IF NOT EXISTS memory_entries (
    id          UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    type        TEXT NOT NULL CHECK (type IN ('conversation', 'fact', 'preference')),
    content     TEXT NOT NULL,       -- full text used for search
    summary     TEXT NOT NULL DEFAULT '', -- short human-readable summary
    session_id  UUID REFERENCES voice_sessions(id) ON DELETE SET NULL,
    turn_number INT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_memory_type ON memory_entries (type);
CREATE INDEX IF NOT EXISTS idx_memory_created ON memory_entries (created_at DESC);

-- Postgres full-text search vector (auto-updated on INSERT/UPDATE via trigger)
ALTER TABLE memory_entries ADD COLUMN IF NOT EXISTS search_vector tsvector;

CREATE OR REPLACE FUNCTION memory_entries_search_vector_update() RETURNS trigger AS $$
BEGIN
    NEW.search_vector := to_tsvector('english',
        coalesce(NEW.content, '') || ' ' || coalesce(NEW.summary, ''));
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS memory_entries_search_vector_trigger ON memory_entries;
CREATE TRIGGER memory_entries_search_vector_trigger
    BEFORE INSERT OR UPDATE ON memory_entries
    FOR EACH ROW EXECUTE FUNCTION memory_entries_search_vector_update();

CREATE INDEX IF NOT EXISTS idx_memory_search ON memory_entries USING GIN (search_vector);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS memory_entries;
-- +goose StatementEnd
