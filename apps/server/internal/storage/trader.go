package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/raghulr/voice-research-assistant/internal/models"
)

// Schema for the AI paper trader. Mirrored in migrations/00018_ai_trader.sql;
// EnsureTraderTables applies it at startup (Railway doesn't run goose).
const traderSchema = `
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
`

// TraderDecision is one thing the AI trader decided (or declined to do), with
// everything it saw, so it can be audited and used as training data.
type TraderDecision struct {
	ID            uuid.UUID       `json:"id"`
	TS            time.Time       `json:"ts"`
	Symbol        string          `json:"symbol"`
	Action        string          `json:"action"` // buy | sell | hold | skip | blocked
	Price         float64         `json:"price"`
	Qty           int             `json:"qty"`
	Signal        string          `json:"signal"`
	Confidence    float64         `json:"confidence"`
	CombinedScore int             `json:"combined_score"`
	GuardReason   string          `json:"guard_reason,omitempty"`
	Reasons       []string        `json:"reasons,omitempty"`
	Inputs        json.RawMessage `json:"inputs,omitempty"`
	Prompt        string          `json:"-"`
	Response      string          `json:"-"`
	Model         string          `json:"model,omitempty"`
	TrainingID    *uuid.UUID      `json:"training_id,omitempty"`

	OutcomePnL    *float64   `json:"outcome_pnl,omitempty"`
	OutcomePct    *float64   `json:"outcome_pct,omitempty"`
	OutcomeDays   *float64   `json:"outcome_days,omitempty"`
	OutcomeReason string     `json:"outcome_reason,omitempty"`
	ClosedAt      *time.Time `json:"closed_at,omitempty"`
}

// TraderOutcome is how a position ended.
type TraderOutcome struct {
	PnL    float64
	Pct    float64
	Reason string // stop-loss | target | ai | manual | time-stop
	At     time.Time
}

// ShortlistRow is a stock that passed the nightly market-wide screen.
type ShortlistRow struct {
	Symbol      string    `json:"symbol"`
	Name        string    `json:"name"`
	Rank        int       `json:"rank"`
	Score       int       `json:"score"`
	Price       float64   `json:"price"`
	TradedValue float64   `json:"traded_value"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (s *Storage) EnsureTraderTables(ctx context.Context) error {
	if _, err := s.pool.Exec(ctx, traderSchema); err != nil {
		return fmt.Errorf("create trader tables: %w", err)
	}
	return s.ensureTrainingTypes(ctx)
}

// SaveTraderDecision stores the decision. Decisions that involved an LLM
// analysis (they have a prompt) also become a `trading_decision` training row.
func (s *Storage) SaveTraderDecision(ctx context.Context, d *TraderDecision) error {
	if d.ID == uuid.Nil {
		d.ID = uuid.New()
	}
	if d.TS.IsZero() {
		d.TS = time.Now()
	}
	if d.Prompt != "" && d.Response != "" {
		tid := uuid.New()
		meta, _ := json.Marshal(map[string]any{
			"symbol": d.Symbol, "action": d.Action, "signal": d.Signal, "confidence": d.Confidence,
			"price": d.Price, "qty": d.Qty, "guard_reason": d.GuardReason, "decision_id": d.ID, "outcome": nil,
		})
		rec := &models.TrainingDataRecord{
			ID: tid, CreatedAt: d.TS, TaskType: models.TrainingDataTypeTradingDecision,
			Input: d.Prompt, Output: d.Response, ModelUsed: d.Model, RequestID: d.ID.String(), Metadata: meta,
		}
		if err := s.StoreTrainingData(ctx, rec); err == nil {
			d.TrainingID = &tid
		}
	}
	reasons, _ := json.Marshal(d.Reasons)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO ai_trader_log (id, ts, symbol, action, price, qty, signal, confidence, combined_score,
			guard_reason, reasons, inputs, prompt, response, model, training_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		d.ID, d.TS, d.Symbol, d.Action, d.Price, d.Qty, d.Signal, d.Confidence, d.CombinedScore,
		d.GuardReason, reasons, nullJSON(d.Inputs), sanitizeUTF8(d.Prompt), sanitizeUTF8(d.Response), d.Model, d.TrainingID)
	if err != nil {
		return fmt.Errorf("save trader decision: %w", err)
	}
	return nil
}

func nullJSON(b json.RawMessage) any {
	if len(b) == 0 {
		return nil
	}
	return []byte(b)
}

// LabelTraderOutcome records how the most recent still-open buy decision for
// the symbol ended, on both the journal row and its training record.
func (s *Storage) LabelTraderOutcome(ctx context.Context, symbol string, o TraderOutcome) error {
	var id uuid.UUID
	var trainingID *uuid.UUID
	var ts time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT id, training_id, ts FROM ai_trader_log
		WHERE symbol = $1 AND action = 'buy' AND closed_at IS NULL
		ORDER BY ts DESC LIMIT 1`, symbol).Scan(&id, &trainingID, &ts)
	if err != nil {
		return nil // no AI buy to label (e.g. a manual trade)
	}
	days := o.At.Sub(ts).Hours() / 24
	if _, err := s.pool.Exec(ctx, `
		UPDATE ai_trader_log SET outcome_pnl=$2, outcome_pct=$3, outcome_days=$4, outcome_reason=$5, closed_at=$6
		WHERE id=$1`, id, o.PnL, o.Pct, days, o.Reason, o.At); err != nil {
		return fmt.Errorf("label trader outcome: %w", err)
	}
	if trainingID != nil {
		out, _ := json.Marshal(map[string]any{"outcome": map[string]any{
			"pnl": o.PnL, "return_pct": o.Pct, "days_held": days, "exit_reason": o.Reason, "profitable": o.PnL > 0}})
		_, _ = s.pool.Exec(ctx, `UPDATE training_data SET metadata = COALESCE(metadata,'{}'::jsonb) || $2::jsonb WHERE id=$1`, *trainingID, string(out))
	}
	return nil
}

// RecentTraderDecisions lists the latest decisions (no prompt/response).
func (s *Storage) RecentTraderDecisions(ctx context.Context, limit int) ([]TraderDecision, error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, ts, symbol, action, COALESCE(price,0), COALESCE(qty,0), COALESCE(signal,''), COALESCE(confidence,0),
		       COALESCE(combined_score,0), COALESCE(guard_reason,''), COALESCE(reasons,'[]'::jsonb), COALESCE(model,''),
		       outcome_pnl, outcome_pct, outcome_days, COALESCE(outcome_reason,''), closed_at
		FROM ai_trader_log ORDER BY ts DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TraderDecision{}
	for rows.Next() {
		var d TraderDecision
		var reasons []byte
		if err := rows.Scan(&d.ID, &d.TS, &d.Symbol, &d.Action, &d.Price, &d.Qty, &d.Signal, &d.Confidence,
			&d.CombinedScore, &d.GuardReason, &reasons, &d.Model, &d.OutcomePnL, &d.OutcomePct, &d.OutcomeDays,
			&d.OutcomeReason, &d.ClosedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(reasons, &d.Reasons)
		out = append(out, d)
	}
	return out, rows.Err()
}

// SaveShortlist replaces the shortlist atomically.
func (s *Storage) SaveShortlist(ctx context.Context, rows []ShortlistRow) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM ai_trader_shortlist`); err != nil {
		return err
	}
	for _, r := range rows {
		if _, err := tx.Exec(ctx, `INSERT INTO ai_trader_shortlist (symbol,name,rank,score,price,traded_value,updated_at) VALUES ($1,$2,$3,$4,$5,$6,NOW())`,
			r.Symbol, r.Name, r.Rank, r.Score, r.Price, r.TradedValue); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// LoadShortlist returns the shortlist in rank order and when it was built.
func (s *Storage) LoadShortlist(ctx context.Context) ([]ShortlistRow, time.Time, error) {
	rows, err := s.pool.Query(ctx, `SELECT symbol, COALESCE(name,''), rank, score, price, traded_value, updated_at FROM ai_trader_shortlist ORDER BY rank`)
	if err != nil {
		return nil, time.Time{}, err
	}
	defer rows.Close()
	var out []ShortlistRow
	var at time.Time
	for rows.Next() {
		var r ShortlistRow
		if err := rows.Scan(&r.Symbol, &r.Name, &r.Rank, &r.Score, &r.Price, &r.TradedValue, &r.UpdatedAt); err != nil {
			return nil, at, err
		}
		at = r.UpdatedAt
		out = append(out, r)
	}
	return out, at, rows.Err()
}
