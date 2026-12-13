-- +goose Up
-- +goose StatementBegin

-- Store all LLM responses per turn for training data diversity
ALTER TABLE voice_turns
    ADD COLUMN IF NOT EXISTS model_responses JSONB NOT NULL DEFAULT '[]',
    ADD COLUMN IF NOT EXISTS selected_provider TEXT;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE voice_turns
    DROP COLUMN IF EXISTS model_responses,
    DROP COLUMN IF EXISTS selected_provider;
-- +goose StatementEnd
