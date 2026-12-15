package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/raghulr/voice-research-assistant/internal/models"
)

// IntradayDecision is one decision of the intraday trader (NO_TRADE included)
// plus, once the position closes, how it ended.
type IntradayDecision struct {
	ID           uuid.UUID       `json:"id"`
	TS           time.Time       `json:"ts"`
	Symbol       string          `json:"symbol"`
	Action       string          `json:"action"` // BUY | SELL_SHORT | NO_TRADE
	Side         string          `json:"side,omitempty"`
	Setup        string          `json:"setup,omitempty"`
	Regime       string          `json:"regime,omitempty"`
	Entry        float64         `json:"entry,omitempty"`
	StopLoss     float64         `json:"stop_loss,omitempty"`
	Target       float64         `json:"target,omitempty"`
	Qty          int             `json:"qty,omitempty"`
	RiskRupees   float64         `json:"risk_rupees,omitempty"`
	RewardRisk   float64         `json:"reward_risk,omitempty"`
	EstCosts     float64         `json:"est_costs,omitempty"`
	Confidence   float64         `json:"confidence,omitempty"`
	ChecksPassed []string        `json:"checks_passed,omitempty"`
	ChecksFailed []string        `json:"checks_failed,omitempty"`
	Reason       string          `json:"reason,omitempty"`
	Invalidation string          `json:"invalidation,omitempty"`
	Decision     json.RawMessage `json:"decision,omitempty"`
	Prompt       string          `json:"-"`
	Response     string          `json:"-"`
	Model        string          `json:"model,omitempty"`
	TrainingID   *uuid.UUID      `json:"training_id,omitempty"`

	ExitPrice  *float64   `json:"exit_price,omitempty"`
	ExitReason string     `json:"exit_reason,omitempty"`
	GrossPnL   *float64   `json:"gross_pnl,omitempty"`
	Costs      *float64   `json:"costs,omitempty"`
	NetPnL     *float64   `json:"net_pnl,omitempty"`
	RMultiple  *float64   `json:"r_multiple,omitempty"`
	Slippage   *float64   `json:"slippage,omitempty"`
	ClosedAt   *time.Time `json:"closed_at,omitempty"`
}

// IntradayOutcome is how a position ended.
type IntradayOutcome struct {
	ExitPrice, Gross, Costs, Net, R, Slippage float64
	Reason                                    string
	At                                        time.Time
}

const intradaySchema = `
CREATE TABLE IF NOT EXISTS ai_intraday_log (
    id UUID PRIMARY KEY, ts TIMESTAMPTZ NOT NULL DEFAULT NOW(), symbol TEXT NOT NULL, action TEXT NOT NULL,
    side TEXT, setup TEXT, regime TEXT, entry DOUBLE PRECISION, stop_loss DOUBLE PRECISION, target DOUBLE PRECISION,
    qty INT, risk_rupees DOUBLE PRECISION, reward_risk DOUBLE PRECISION, est_costs DOUBLE PRECISION,
    confidence DOUBLE PRECISION, checks_passed JSONB, checks_failed JSONB, reason TEXT, invalidation TEXT,
    decision JSONB, prompt TEXT, response TEXT, model TEXT, training_id UUID,
    exit_price DOUBLE PRECISION, exit_reason TEXT, gross_pnl DOUBLE PRECISION, costs DOUBLE PRECISION,
    net_pnl DOUBLE PRECISION, r_multiple DOUBLE PRECISION, slippage DOUBLE PRECISION, closed_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_ai_intraday_log_ts ON ai_intraday_log (ts DESC);
CREATE TABLE IF NOT EXISTS ai_intraday_daily (day DATE PRIMARY KEY, summary JSONB NOT NULL, note TEXT);
`

// EnsureIntradayTables creates the intraday tables and lets training_data hold
// 'intraday_decision' rows. Idempotent (migrations are not auto-run on Railway).
func (s *Storage) EnsureIntradayTables(ctx context.Context) error {
	if _, err := s.pool.Exec(ctx, intradaySchema); err != nil {
		return fmt.Errorf("create intraday tables: %w", err)
	}
	return s.ensureTrainingTypes(ctx)
}

// SaveIntradayDecision stores a decision. Decisions that involved the model
// (they have a prompt) also become an `intraday_decision` training row.
func (s *Storage) SaveIntradayDecision(ctx context.Context, d *IntradayDecision) error {
	if d.ID == uuid.Nil {
		d.ID = uuid.New()
	}
	if d.TS.IsZero() {
		d.TS = time.Now()
	}
	if d.Prompt != "" && d.Response != "" {
		tid := uuid.New()
		meta, _ := json.Marshal(map[string]any{"symbol": d.Symbol, "action": d.Action, "setup": d.Setup, "regime": d.Regime,
			"decision_id": d.ID, "checks_failed": d.ChecksFailed, "outcome": nil})
		rec := &models.TrainingDataRecord{ID: tid, CreatedAt: d.TS, TaskType: models.TrainingDataTypeIntradayDecision,
			Input: d.Prompt, Output: d.Response, ModelUsed: d.Model, RequestID: d.ID.String(), Metadata: meta}
		if err := s.StoreTrainingData(ctx, rec); err == nil {
			d.TrainingID = &tid
		}
	}
	pass, _ := json.Marshal(d.ChecksPassed)
	fail, _ := json.Marshal(d.ChecksFailed)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO ai_intraday_log (id, ts, symbol, action, side, setup, regime, entry, stop_loss, target, qty, risk_rupees,
			reward_risk, est_costs, confidence, checks_passed, checks_failed, reason, invalidation, decision, prompt, response, model, training_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24)`,
		d.ID, d.TS, d.Symbol, d.Action, d.Side, d.Setup, d.Regime, d.Entry, d.StopLoss, d.Target, d.Qty, d.RiskRupees,
		d.RewardRisk, d.EstCosts, d.Confidence, pass, fail, d.Reason, d.Invalidation, nullJSON(d.Decision),
		sanitizeUTF8(d.Prompt), sanitizeUTF8(d.Response), d.Model, d.TrainingID)
	if err != nil {
		return fmt.Errorf("save intraday decision: %w", err)
	}
	return nil
}

// LabelIntradayOutcome records how a position ended, on the journal row and
// its training record.
func (s *Storage) LabelIntradayOutcome(ctx context.Context, id uuid.UUID, o IntradayOutcome) error {
	var trainingID *uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT training_id FROM ai_intraday_log WHERE id=$1`, id).Scan(&trainingID); err != nil {
		return nil
	}
	if _, err := s.pool.Exec(ctx, `
		UPDATE ai_intraday_log SET exit_price=$2, exit_reason=$3, gross_pnl=$4, costs=$5, net_pnl=$6, r_multiple=$7, slippage=$8, closed_at=$9
		WHERE id=$1`, id, o.ExitPrice, o.Reason, o.Gross, o.Costs, o.Net, o.R, o.Slippage, o.At); err != nil {
		return fmt.Errorf("label intraday outcome: %w", err)
	}
	if trainingID != nil {
		out, _ := json.Marshal(map[string]any{"outcome": map[string]any{"net_pnl": o.Net, "gross_pnl": o.Gross, "costs": o.Costs,
			"r_multiple": o.R, "exit_reason": o.Reason, "profitable": o.Net > 0}})
		_, _ = s.pool.Exec(ctx, `UPDATE training_data SET metadata = COALESCE(metadata,'{}'::jsonb) || $2::jsonb WHERE id=$1`, *trainingID, string(out))
	}
	return nil
}

// RecentIntradayDecisions lists the latest decisions, newest first (no prompt/response).
func (s *Storage) RecentIntradayDecisions(ctx context.Context, limit int, since time.Time) ([]IntradayDecision, error) {
	if limit <= 0 || limit > 1000 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, ts, symbol, action, COALESCE(side,''), COALESCE(setup,''), COALESCE(regime,''), COALESCE(entry,0), COALESCE(stop_loss,0),
		       COALESCE(target,0), COALESCE(qty,0), COALESCE(risk_rupees,0), COALESCE(reward_risk,0), COALESCE(est_costs,0),
		       COALESCE(confidence,0), COALESCE(checks_passed,'[]'::jsonb), COALESCE(checks_failed,'[]'::jsonb), COALESCE(reason,''),
		       COALESCE(invalidation,''), COALESCE(model,''), exit_price, COALESCE(exit_reason,''), gross_pnl, costs, net_pnl, r_multiple, slippage, closed_at
		FROM ai_intraday_log WHERE ts >= $2 ORDER BY ts DESC LIMIT $1`, limit, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []IntradayDecision{}
	for rows.Next() {
		var d IntradayDecision
		var pass, fail []byte
		if err := rows.Scan(&d.ID, &d.TS, &d.Symbol, &d.Action, &d.Side, &d.Setup, &d.Regime, &d.Entry, &d.StopLoss, &d.Target, &d.Qty,
			&d.RiskRupees, &d.RewardRisk, &d.EstCosts, &d.Confidence, &pass, &fail, &d.Reason, &d.Invalidation, &d.Model,
			&d.ExitPrice, &d.ExitReason, &d.GrossPnL, &d.Costs, &d.NetPnL, &d.RMultiple, &d.Slippage, &d.ClosedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(pass, &d.ChecksPassed)
		_ = json.Unmarshal(fail, &d.ChecksFailed)
		out = append(out, d)
	}
	return out, rows.Err()
}

// SaveIntradayDaily stores (or replaces) a day's summary.
func (s *Storage) SaveIntradayDaily(ctx context.Context, day string, summary any, note string) error {
	raw, _ := json.Marshal(summary)
	_, err := s.pool.Exec(ctx, `INSERT INTO ai_intraday_daily (day, summary, note) VALUES ($1,$2,$3)
		ON CONFLICT (day) DO UPDATE SET summary=EXCLUDED.summary, note=EXCLUDED.note`, day, raw, note)
	return err
}
