-- +goose Up
-- +goose StatementBegin
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";
CREATE EXTENSION IF NOT EXISTS vector;

CREATE TABLE IF NOT EXISTS notes (
  id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  latest_version INT NOT NULL DEFAULT 1
);

-- Append-only versions
CREATE TABLE IF NOT EXISTS note_versions (
  id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
  note_id UUID NOT NULL REFERENCES notes(id) ON DELETE CASCADE,
  version INT NOT NULL,
  title TEXT NOT NULL,
  content TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_by TEXT NOT NULL,
  UNIQUE(note_id, version)
);

CREATE TABLE IF NOT EXISTS note_sources (
  id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
  note_version_id UUID NOT NULL REFERENCES note_versions(id) ON DELETE CASCADE,
  url TEXT NOT NULL,
  title TEXT,
  fetched_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Drafts pending approval
CREATE TABLE IF NOT EXISTS note_drafts (
  id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
  title TEXT NOT NULL,
  content TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_by TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('PENDING_APPROVAL','REJECTED','APPROVED')),
  approved_at TIMESTAMPTZ,
  approved_by TEXT
);

CREATE TABLE IF NOT EXISTS note_draft_sources (
  id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
  draft_id UUID NOT NULL REFERENCES note_drafts(id) ON DELETE CASCADE,
  url TEXT NOT NULL,
  title TEXT,
  fetched_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Embeddings (optional, for searching notes)
CREATE TABLE IF NOT EXISTS note_embeddings (
  note_version_id UUID PRIMARY KEY REFERENCES note_versions(id) ON DELETE CASCADE,
  embedding vector(1536),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Audit log: append-only
CREATE TABLE IF NOT EXISTS audit_logs (
  id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  actor TEXT NOT NULL,
  action TEXT NOT NULL,
  request_id TEXT NOT NULL,
  input_json JSONB,
  output_json JSONB,
  success BOOLEAN NOT NULL DEFAULT true,
  error_text TEXT
);

CREATE INDEX IF NOT EXISTS idx_audit_created_at ON audit_logs(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_note_versions_note_id ON note_versions(note_id, version DESC);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS audit_logs;
DROP TABLE IF EXISTS note_embeddings;
DROP TABLE IF EXISTS note_draft_sources;
DROP TABLE IF EXISTS note_drafts;
DROP TABLE IF EXISTS note_sources;
DROP TABLE IF EXISTS note_versions;
DROP TABLE IF EXISTS notes;
DROP EXTENSION IF EXISTS vector;
-- +goose StatementEnd
