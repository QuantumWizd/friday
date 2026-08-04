-- +goose Up
-- +goose StatementBegin

-- Generated BRDs (Word doc + raw JSON + transcript) stored in Postgres rather
-- than local disk, since platforms like Railway wipe the filesystem on every
-- deploy/restart. The docx bytes are small (tens of KB), so storing them as a
-- column is simpler than wiring up a separate object-storage service.
CREATE TABLE IF NOT EXISTS brd_documents (
    id           UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    project_name TEXT NOT NULL,
    version      INT NOT NULL,
    filename     TEXT NOT NULL,
    docx_data    BYTEA NOT NULL,
    json_data    JSONB,
    transcript   TEXT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (project_name, version)
);

CREATE INDEX IF NOT EXISTS idx_brd_documents_project ON brd_documents (project_name, version DESC);
CREATE INDEX IF NOT EXISTS idx_brd_documents_created ON brd_documents (created_at DESC);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS brd_documents;

-- +goose StatementEnd
