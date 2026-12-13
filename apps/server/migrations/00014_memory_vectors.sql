-- +goose Up
-- +goose StatementBegin

-- Semantic (vector) memory on top of the existing keyword search. Embeddings
-- come from NVIDIA's nvidia/nemotron-3-embed-1b (2048 dims). pgvector's plain
-- `vector` type can only be HNSW-indexed up to 2000 dims, so this uses
-- half-precision `halfvec`, which indexes up to 4000.
CREATE EXTENSION IF NOT EXISTS vector;
ALTER TABLE memory_entries ADD COLUMN IF NOT EXISTS embedding halfvec(2048);
CREATE INDEX IF NOT EXISTS idx_memory_embedding
    ON memory_entries USING hnsw (embedding halfvec_cosine_ops);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_memory_embedding;
ALTER TABLE memory_entries DROP COLUMN IF EXISTS embedding;
-- +goose StatementEnd
