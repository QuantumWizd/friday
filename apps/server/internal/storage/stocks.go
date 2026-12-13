package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Stock predictions: hourly model forecasts (stock_forecasts) and AI
// decisions (stock_analyses). Created by migration 00015; EnsureStockTables
// also creates them at startup so the stocks page works before `make migrate-up`.

const stockSchema = `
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
`

// EnsureStockTables creates the stock prediction tables if they are missing.
func (s *Storage) EnsureStockTables(ctx context.Context) error {
	if _, err := s.pool.Exec(ctx, stockSchema); err != nil {
		return fmt.Errorf("create stock tables: %w", err)
	}
	return nil
}

// StockForecast is one saved hourly forecast run.
type StockForecast struct {
	ID          uuid.UUID       `json:"id"`
	Symbol      string          `json:"symbol"`
	Name        string          `json:"name"`
	Interval    string          `json:"interval"`
	Bars        int             `json:"bars"`
	TrainedTo   time.Time       `json:"trained_to"`
	HorizonFrom time.Time       `json:"horizon_from"`
	HorizonTo   time.Time       `json:"horizon_to"`
	LastClose   float64         `json:"last_close"`
	BestModel   string          `json:"best_model"`
	Result      json.RawMessage `json:"result,omitempty"`
	CreatedAt   time.Time       `json:"created_at"`
}

func (s *Storage) SaveStockForecast(ctx context.Context, f *StockForecast) error {
	if f.ID == uuid.Nil {
		f.ID = uuid.New()
	}
	if f.CreatedAt.IsZero() {
		f.CreatedAt = time.Now()
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO stock_forecasts (id, symbol, name, bar_interval, bars, trained_to, horizon_from, horizon_to, last_close, best_model, result, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		f.ID, f.Symbol, f.Name, f.Interval, f.Bars, f.TrainedTo, f.HorizonFrom, f.HorizonTo, f.LastClose, f.BestModel, []byte(f.Result), f.CreatedAt)
	if err != nil {
		return fmt.Errorf("save stock forecast: %w", err)
	}
	return nil
}

// ListStockForecasts returns recent forecasts for a symbol (without the big
// result blob), newest first.
func (s *Storage) ListStockForecasts(ctx context.Context, symbol string, limit int) ([]StockForecast, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, symbol, name, bar_interval, bars, trained_to, horizon_from, horizon_to, last_close, best_model, created_at
		FROM stock_forecasts WHERE symbol = $1 ORDER BY created_at DESC LIMIT $2`, symbol, limit)
	if err != nil {
		return nil, fmt.Errorf("list stock forecasts: %w", err)
	}
	defer rows.Close()
	out := []StockForecast{}
	for rows.Next() {
		var f StockForecast
		if err := rows.Scan(&f.ID, &f.Symbol, &f.Name, &f.Interval, &f.Bars, &f.TrainedTo, &f.HorizonFrom, &f.HorizonTo, &f.LastClose, &f.BestModel, &f.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Storage) GetStockForecast(ctx context.Context, id uuid.UUID) (*StockForecast, error) {
	var f StockForecast
	var result []byte
	err := s.pool.QueryRow(ctx, `
		SELECT id, symbol, name, bar_interval, bars, trained_to, horizon_from, horizon_to, last_close, best_model, result, created_at
		FROM stock_forecasts WHERE id = $1`, id).
		Scan(&f.ID, &f.Symbol, &f.Name, &f.Interval, &f.Bars, &f.TrainedTo, &f.HorizonFrom, &f.HorizonTo, &f.LastClose, &f.BestModel, &result, &f.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("get stock forecast: %w", err)
	}
	f.Result = result
	return &f, nil
}

func (s *Storage) DeleteStockForecast(ctx context.Context, id uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM stock_forecasts WHERE id = $1`, id)
	return err
}

// StockAnalysis is one saved AI decision.
type StockAnalysis struct {
	ID            uuid.UUID       `json:"id"`
	Symbol        string          `json:"symbol"`
	FinalSignal   string          `json:"final_signal"`
	CombinedScore int             `json:"combined_score"`
	Verdict       string          `json:"verdict"`
	Confidence    float64         `json:"confidence"`
	Price         float64         `json:"price"`
	Entry         float64         `json:"entry"`
	StopLoss      float64         `json:"stop_loss"`
	Target        float64         `json:"target"`
	Model         string          `json:"model"`
	Payload       json.RawMessage `json:"payload,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
}

func (s *Storage) SaveStockAnalysis(ctx context.Context, a *StockAnalysis) error {
	if a.ID == uuid.Nil {
		a.ID = uuid.New()
	}
	if a.CreatedAt.IsZero() {
		a.CreatedAt = time.Now()
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO stock_analyses (id, symbol, final_signal, combined_score, verdict, confidence, price, entry, stop_loss, target, model, payload, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		a.ID, a.Symbol, a.FinalSignal, a.CombinedScore, a.Verdict, a.Confidence, a.Price, a.Entry, a.StopLoss, a.Target, a.Model, []byte(a.Payload), a.CreatedAt)
	if err != nil {
		return fmt.Errorf("save stock analysis: %w", err)
	}
	return nil
}

// ListStockAnalyses returns recent AI decisions for a symbol (no payload).
func (s *Storage) ListStockAnalyses(ctx context.Context, symbol string, limit int) ([]StockAnalysis, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, symbol, final_signal, combined_score, verdict, confidence, price, entry, stop_loss, target, model, created_at
		FROM stock_analyses WHERE symbol = $1 ORDER BY created_at DESC LIMIT $2`, symbol, limit)
	if err != nil {
		return nil, fmt.Errorf("list stock analyses: %w", err)
	}
	defer rows.Close()
	out := []StockAnalysis{}
	for rows.Next() {
		var a StockAnalysis
		if err := rows.Scan(&a.ID, &a.Symbol, &a.FinalSignal, &a.CombinedScore, &a.Verdict, &a.Confidence, &a.Price, &a.Entry, &a.StopLoss, &a.Target, &a.Model, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
