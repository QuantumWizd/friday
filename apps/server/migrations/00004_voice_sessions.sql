-- +goose Up
-- +goose StatementBegin

CREATE TABLE IF NOT EXISTS voice_sessions (
    id          UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    status      TEXT NOT NULL DEFAULT 'active'  -- active | completed
);

-- Each completed Q&A pair saved when user says "next question"
CREATE TABLE IF NOT EXISTS voice_turns (
    id           UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    session_id   UUID NOT NULL REFERENCES voice_sessions(id) ON DELETE CASCADE,
    turn_number  INT NOT NULL,
    question     TEXT NOT NULL,
    answer       TEXT NOT NULL,            -- original answer from research
    corrections  JSONB NOT NULL DEFAULT '[]', -- array of spoken corrections
    final_answer TEXT NOT NULL,            -- answer after all corrections applied
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_voice_turns_session ON voice_turns(session_id, turn_number);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS voice_turns;
DROP TABLE IF EXISTS voice_sessions;
-- +goose StatementEnd
