-- +goose Up
CREATE TABLE IF NOT EXISTS agent_tool_calls (
    id          BIGSERIAL PRIMARY KEY,
    tool        TEXT        NOT NULL,
    ok          BOOLEAN     NOT NULL,
    duration_ms INT         NOT NULL DEFAULT 0,
    question    TEXT        NOT NULL DEFAULT '',
    error       TEXT        NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_agent_tool_calls_created ON agent_tool_calls (created_at DESC);

CREATE TABLE IF NOT EXISTS learning_proposals (
    id         BIGSERIAL PRIMARY KEY,
    kind       TEXT        NOT NULL DEFAULT 'prompt_rule',
    text       TEXT        NOT NULL,
    evidence   TEXT        NOT NULL DEFAULT '',
    status     TEXT        NOT NULL DEFAULT 'pending',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    decided_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_learning_proposals_status ON learning_proposals (status);

-- +goose Down
DROP TABLE IF EXISTS learning_proposals;
DROP TABLE IF EXISTS agent_tool_calls;
