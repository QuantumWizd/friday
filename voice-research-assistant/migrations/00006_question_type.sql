-- +goose Up
-- +goose StatementBegin

-- Add question_type to voice_turns so training data can distinguish
-- personal identity Q&A from factual research Q&A.
-- 'research'  = factual question answered via web search + LLMs
-- 'personal'  = identity/personality question answered from persona.json

ALTER TABLE voice_turns ADD COLUMN IF NOT EXISTS question_type TEXT NOT NULL DEFAULT 'research';

CREATE INDEX IF NOT EXISTS idx_voice_turns_question_type ON voice_turns(question_type);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP INDEX IF EXISTS idx_voice_turns_question_type;
ALTER TABLE voice_turns DROP COLUMN IF EXISTS question_type;

-- +goose StatementEnd
