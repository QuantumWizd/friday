-- +goose Up
CREATE TABLE IF NOT EXISTS ai_trader_log (
    id             UUID PRIMARY KEY,
    ts             TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    symbol         TEXT        NOT NULL,
    action         TEXT        NOT NULL,           -- buy | sell | hold | skip | blocked
    price          DOUBLE PRECISION,
    qty            INT,
    signal         TEXT,
    confidence     DOUBLE PRECISION,
    combined_score INT,
    guard_reason   TEXT,
    reasons        JSONB,
    inputs         JSONB,                          -- technicals + headlines + parsed AI view
    prompt         TEXT,
    response       TEXT,
    model          TEXT,
    training_id    UUID,
    outcome_pnl    DOUBLE PRECISION,
    outcome_pct    DOUBLE PRECISION,
    outcome_days   DOUBLE PRECISION,
    outcome_reason TEXT,
    closed_at      TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_ai_trader_log_symbol ON ai_trader_log (symbol, ts DESC);
CREATE INDEX IF NOT EXISTS idx_ai_trader_log_ts ON ai_trader_log (ts DESC);

CREATE TABLE IF NOT EXISTS ai_trader_shortlist (
    symbol       TEXT PRIMARY KEY,
    name         TEXT,
    rank         INT,
    score        INT,
    price        DOUBLE PRECISION,
    traded_value DOUBLE PRECISION,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE training_data DROP CONSTRAINT IF EXISTS training_data_task_type_check;
ALTER TABLE training_data ADD CONSTRAINT training_data_task_type_check
    CHECK (task_type IN ('search_query_generation', 'summarization', 'draft_proposal',
                         'voice_conversation', 'project_planning', 'knowledge_distillation', 'trading_decision'));

-- +goose Down
DROP TABLE IF EXISTS ai_trader_shortlist;
DROP TABLE IF EXISTS ai_trader_log;
