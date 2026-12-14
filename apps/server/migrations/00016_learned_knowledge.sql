-- +goose Up
-- +goose StatementBegin

-- Learned knowledge: facts Friday distils from the web (and later NASA/World
-- data) are stored as memory_entries of type 'fact', with provenance.
ALTER TABLE memory_entries ADD COLUMN IF NOT EXISTS topic        TEXT;
ALTER TABLE memory_entries ADD COLUMN IF NOT EXISTS sources      JSONB       NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE memory_entries ADD COLUMN IF NOT EXISTS origin       TEXT        NOT NULL DEFAULT 'chat';
ALTER TABLE memory_entries ADD COLUMN IF NOT EXISTS status       TEXT        NOT NULL DEFAULT 'active';
ALTER TABLE memory_entries ADD COLUMN IF NOT EXISTS confidence   REAL;
ALTER TABLE memory_entries ADD COLUMN IF NOT EXISTS use_count    INT         NOT NULL DEFAULT 0;
ALTER TABLE memory_entries ADD COLUMN IF NOT EXISTS last_used_at TIMESTAMPTZ;
CREATE INDEX IF NOT EXISTS idx_memory_topic ON memory_entries (topic) WHERE type = 'fact';

CREATE TABLE IF NOT EXISTS knowledge_topics (
    topic       TEXT PRIMARY KEY,
    origin      TEXT        NOT NULL DEFAULT 'web',
    facts_added INT         NOT NULL DEFAULT 0,
    learned_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_knowledge_topics_learned ON knowledge_topics (learned_at DESC);

ALTER TABLE training_data DROP CONSTRAINT IF EXISTS training_data_task_type_check;
ALTER TABLE training_data ADD CONSTRAINT training_data_task_type_check
    CHECK (task_type IN ('search_query_generation', 'summarization', 'draft_proposal',
                         'voice_conversation', 'project_planning', 'knowledge_distillation'));

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS knowledge_topics;
DROP INDEX IF EXISTS idx_memory_topic;
ALTER TABLE memory_entries DROP COLUMN IF EXISTS last_used_at;
ALTER TABLE memory_entries DROP COLUMN IF EXISTS use_count;
ALTER TABLE memory_entries DROP COLUMN IF EXISTS confidence;
ALTER TABLE memory_entries DROP COLUMN IF EXISTS status;
ALTER TABLE memory_entries DROP COLUMN IF EXISTS origin;
ALTER TABLE memory_entries DROP COLUMN IF EXISTS sources;
ALTER TABLE memory_entries DROP COLUMN IF EXISTS topic;
ALTER TABLE training_data DROP CONSTRAINT IF EXISTS training_data_task_type_check;
ALTER TABLE training_data ADD CONSTRAINT training_data_task_type_check
    CHECK (task_type IN ('search_query_generation', 'summarization', 'draft_proposal', 'voice_conversation', 'project_planning'));

-- +goose StatementEnd
