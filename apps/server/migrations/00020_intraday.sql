-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS ai_intraday_log (
    id             UUID PRIMARY KEY,
    ts             TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    symbol         TEXT NOT NULL,
    action         TEXT NOT NULL,                  -- BUY | SELL_SHORT | NO_TRADE
    side           TEXT,
    setup          TEXT,
    regime         TEXT,
    entry          DOUBLE PRECISION,
    stop_loss      DOUBLE PRECISION,
    target         DOUBLE PRECISION,
    qty            INT,
    risk_rupees    DOUBLE PRECISION,
    reward_risk    DOUBLE PRECISION,
    est_costs      DOUBLE PRECISION,
    confidence     DOUBLE PRECISION,
    checks_passed  JSONB,
    checks_failed  JSONB,
    reason         TEXT,
    invalidation   TEXT,
    decision       JSONB,
    prompt         TEXT,
    response       TEXT,
    model          TEXT,
    training_id    UUID,
    -- outcome, filled when the position closes
    exit_price     DOUBLE PRECISION,
    exit_reason    TEXT,
    gross_pnl      DOUBLE PRECISION,
    costs          DOUBLE PRECISION,
    net_pnl        DOUBLE PRECISION,
    r_multiple     DOUBLE PRECISION,
    slippage       DOUBLE PRECISION,
    closed_at      TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_ai_intraday_log_ts ON ai_intraday_log (ts DESC);

CREATE TABLE IF NOT EXISTS ai_intraday_daily (
    day     DATE PRIMARY KEY,
    summary JSONB NOT NULL,
    note    TEXT
);

ALTER TABLE training_data DROP CONSTRAINT IF EXISTS training_data_task_type_check;
ALTER TABLE training_data ADD CONSTRAINT training_data_task_type_check
    CHECK (task_type IN ('search_query_generation', 'summarization', 'draft_proposal',
                         'voice_conversation', 'project_planning', 'knowledge_distillation', 'trading_decision', 'intraday_decision'));
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS ai_intraday_daily;
DROP TABLE IF EXISTS ai_intraday_log;
-- +goose StatementEnd
