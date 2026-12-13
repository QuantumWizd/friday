-- +goose Up
-- +goose StatementBegin

-- Raw archive of every call made to NVIDIA's hosted NIM APIs (build.nvidia.com):
-- chat, embeddings, biology (MolMIM/DiffDock/ESMFold/...), speech (Riva ASR/TTS).
-- Unlike training_data, which only holds curated task-level pairs, this keeps
-- the full request and response verbatim so any of it can be turned into a
-- fine-tuning dataset later. Audio / binary payloads go in `media` (BYTEA, not
-- local disk — see 00011 for why).
CREATE TABLE IF NOT EXISTS nim_calls (
    id          UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    kind        TEXT NOT NULL,          -- chat | embedding | rerank | biology | image | asr | tts | other
    model       TEXT NOT NULL DEFAULT '',
    endpoint    TEXT NOT NULL,
    status      INT NOT NULL DEFAULT 0, -- HTTP status (0 for gRPC / transport errors)
    latency_ms  INT NOT NULL DEFAULT 0,
    request     JSONB,
    response    JSONB,
    media       BYTEA,                  -- ASR input audio, TTS output audio, binary responses
    media_type  TEXT,
    error       TEXT,
    request_id  TEXT                    -- X-Request-ID of the user turn that triggered it
);

CREATE INDEX IF NOT EXISTS idx_nim_calls_kind_created ON nim_calls (kind, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_nim_calls_model ON nim_calls (model);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS nim_calls;

-- +goose StatementEnd
