package storage

import (
	"context"
	"fmt"
	"strings"
)

// Schema for Friday's learned knowledge. The same SQL lives in
// migrations/00016_learned_knowledge.sql; EnsureKnowledgeTables also applies
// it at startup so deployments (Railway) don't depend on `make migrate-up`.
const knowledgeSchema = `
ALTER TABLE memory_entries ADD COLUMN IF NOT EXISTS topic        TEXT;
ALTER TABLE memory_entries ADD COLUMN IF NOT EXISTS sources      JSONB       NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE memory_entries ADD COLUMN IF NOT EXISTS origin       TEXT        NOT NULL DEFAULT 'chat';
ALTER TABLE memory_entries ADD COLUMN IF NOT EXISTS status       TEXT        NOT NULL DEFAULT 'active';
ALTER TABLE memory_entries ADD COLUMN IF NOT EXISTS confidence   REAL;
ALTER TABLE memory_entries ADD COLUMN IF NOT EXISTS use_count    INT         NOT NULL DEFAULT 0;
ALTER TABLE memory_entries ADD COLUMN IF NOT EXISTS last_used_at TIMESTAMPTZ;
CREATE INDEX IF NOT EXISTS idx_memory_topic ON memory_entries (topic) WHERE type = 'fact';

-- One row per topic Friday has learned: drives the per-topic cooldown and the
-- daily learning budget.
CREATE TABLE IF NOT EXISTS knowledge_topics (
    topic       TEXT PRIMARY KEY,
    origin      TEXT        NOT NULL DEFAULT 'web',
    facts_added INT         NOT NULL DEFAULT 0,
    learned_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_knowledge_topics_learned ON knowledge_topics (learned_at DESC);
`

const trainingTypeConstraint = `
ALTER TABLE training_data DROP CONSTRAINT IF EXISTS training_data_task_type_check;
ALTER TABLE training_data ADD CONSTRAINT training_data_task_type_check
    CHECK (task_type IN ('search_query_generation', 'summarization', 'draft_proposal',
                         'voice_conversation', 'project_planning', 'knowledge_distillation', 'trading_decision', 'intraday_decision'));
`

// EnsureKnowledgeTables adds the learned-knowledge columns/tables and lets
// training_data hold 'knowledge_distillation' records. Idempotent.
func (s *Storage) EnsureKnowledgeTables(ctx context.Context) error {
	if _, err := s.pool.Exec(ctx, knowledgeSchema); err != nil {
		return fmt.Errorf("create knowledge tables: %w", err)
	}
	return s.ensureTrainingTypes(ctx)
}

// ensureTrainingTypes lets training_data hold the newer task types. Only
// touches the constraint when it doesn't allow them yet.
func (s *Storage) ensureTrainingTypes(ctx context.Context) error {
	// Only touch the constraint when it doesn't allow the new type yet.
	var def string
	err := s.pool.QueryRow(ctx, `
		SELECT pg_get_constraintdef(oid) FROM pg_constraint
		WHERE conname = 'training_data_task_type_check' AND conrelid = 'training_data'::regclass`).Scan(&def)
	if err == nil && strings.Contains(def, "trading_decision") && strings.Contains(def, "intraday_decision") {
		return nil
	}
	if _, err := s.pool.Exec(ctx, trainingTypeConstraint); err != nil {
		return fmt.Errorf("widen training_data task types: %w", err)
	}
	return nil
}

// EnsureEventMemory lets memory_entries hold type 'event' (Friday's own
// activity log). Idempotent.
func (s *Storage) EnsureEventMemory(ctx context.Context) error {
	var def string
	err := s.pool.QueryRow(ctx, `
		SELECT pg_get_constraintdef(oid) FROM pg_constraint
		WHERE conrelid = 'memory_entries'::regclass AND contype = 'c' AND pg_get_constraintdef(oid) LIKE '%conversation%'
		LIMIT 1`).Scan(&def)
	if err == nil && strings.Contains(def, "'event'") {
		return nil
	}
	if _, err := s.pool.Exec(ctx, `
		ALTER TABLE memory_entries DROP CONSTRAINT IF EXISTS memory_entries_type_check;
		ALTER TABLE memory_entries ADD CONSTRAINT memory_entries_type_check
		    CHECK (type IN ('conversation', 'fact', 'preference', 'event'));`); err != nil {
		return fmt.Errorf("allow event memories: %w", err)
	}
	return nil
}
