-- +goose Up
-- +goose StatementBegin

-- Stock predictions: hourly ARIMAX / SARIMAX / ETS / LSTM forecasts (result =
-- forecaster/forecast.py output) and every AI decision from the stocks page.
-- The server also creates these at startup (storage.EnsureStockTables).
CREATE TABLE IF NOT EXISTS stock_forecasts (
    id            UUID PRIMARY KEY,
    symbol        TEXT NOT NULL,
    name          TEXT NOT NULL DEFAULT '',
    bar_interval  TEXT NOT NULL DEFAULT '1h',
    bars          INT NOT NULL DEFAULT 0,
    trained_to    TIMESTAMPTZ NOT NULL,
    horizon_from  TIMESTAMPTZ NOT NULL,
    horizon_to    TIMESTAMPTZ NOT NULL,
    last_close    DOUBLE PRECISION NOT NULL DEFAULT 0,
    best_model    TEXT NOT NULL DEFAULT '',
    result        JSONB NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_stock_forecasts_symbol ON stock_forecasts (symbol, created_at DESC);

CREATE TABLE IF NOT EXISTS stock_analyses (
    id              UUID PRIMARY KEY,
    symbol          TEXT NOT NULL,
    final_signal    TEXT NOT NULL,
    combined_score  INT NOT NULL DEFAULT 0,
    verdict         TEXT NOT NULL DEFAULT '',
    confidence      DOUBLE PRECISION NOT NULL DEFAULT 0,
    price           DOUBLE PRECISION NOT NULL DEFAULT 0,
    entry           DOUBLE PRECISION NOT NULL DEFAULT 0,
    stop_loss       DOUBLE PRECISION NOT NULL DEFAULT 0,
    target          DOUBLE PRECISION NOT NULL DEFAULT 0,
    model           TEXT NOT NULL DEFAULT '',
    payload         JSONB NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_stock_analyses_symbol ON stock_analyses (symbol, created_at DESC);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS stock_analyses;
DROP TABLE IF EXISTS stock_forecasts;
-- +goose StatementEnd
