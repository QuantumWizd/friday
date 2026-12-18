package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/raghulr/voice-research-assistant/internal/intraday"
)

// IntradayControl is the intraday paper trader as the API sees it.
type IntradayControl interface {
	Status(ctx context.Context) intraday.Status
	Scoreboard() intraday.Scoreboard
	Report(ctx context.Context, day string) intraday.Report
	Backtest(ctx context.Context, rq intraday.BacktestRequest) (*intraday.BacktestOutput, error)
	SetPaused(paused bool)
	Kill(ctx context.Context)
	RunNow(job string, force bool) error
	ResetCapital(capital float64) error
}

func (h *StockHandler) intradayOrFail(w http.ResponseWriter) bool {
	if h.Intraday == nil {
		h.json(w, http.StatusServiceUnavailable, map[string]string{"error": "the intraday trader is not set up"})
		return false
	}
	return true
}

// GET /v1/stocks/intraday/status
func (h *StockHandler) IntradayStatus(w http.ResponseWriter, r *http.Request) {
	if h.intradayOrFail(w) {
		h.json(w, 200, h.Intraday.Status(r.Context()))
	}
}

// GET /v1/stocks/intraday/scoreboard
func (h *StockHandler) IntradayScoreboard(w http.ResponseWriter, r *http.Request) {
	if h.intradayOrFail(w) {
		h.json(w, 200, h.Intraday.Scoreboard())
	}
}

// GET /v1/stocks/intraday/report?day=YYYY-MM-DD — the full session report
// (default today): watchlist, decisions with reasons, trades, costs,
// reconciliation, and the hypothetical rules-only comparison.
func (h *StockHandler) IntradayReport(w http.ResponseWriter, r *http.Request) {
	if h.intradayOrFail(w) {
		h.json(w, 200, h.Intraday.Report(r.Context(), r.URL.Query().Get("day")))
	}
}

// POST /v1/stocks/intraday/backtest {"from","to","symbols":[],"capital":100000}
// Replays the current opening-range-breakout rules over past candles in an
// isolated in-memory book. Read-only for the live trader.
func (h *StockHandler) IntradayBacktest(w http.ResponseWriter, r *http.Request) {
	if !h.intradayOrFail(w) {
		return
	}
	var rq intraday.BacktestRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&rq); err != nil {
		h.json(w, 400, map[string]string{"error": "send JSON like {\"from\":\"2026-11-01\",\"to\":\"2026-11-30\"}"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Minute)
	defer cancel()
	out, err := h.Intraday.Backtest(ctx, rq)
	if err != nil {
		h.json(w, 400, map[string]string{"error": err.Error()})
		return
	}
	h.json(w, 200, out)
}

// POST /v1/stocks/intraday/pause | resume
func (h *StockHandler) IntradayPause(pause bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !h.intradayOrFail(w) {
			return
		}
		h.Intraday.SetPaused(pause)
		h.json(w, 200, map[string]any{"ok": true, "paused": pause})
	}
}

// POST /v1/stocks/intraday/kill — close every position, block new orders.
func (h *StockHandler) IntradayKill(w http.ResponseWriter, r *http.Request) {
	if !h.intradayOrFail(w) {
		return
	}
	h.Intraday.Kill(r.Context())
	h.json(w, 200, map[string]any{"ok": true, "killed": true})
}

// POST /v1/stocks/intraday/run-now?job=premarket|scan|manage|squareoff|summary[&force=1]
func (h *StockHandler) IntradayRun(w http.ResponseWriter, r *http.Request) {
	if !h.intradayOrFail(w) {
		return
	}
	job := r.URL.Query().Get("job")
	if err := h.Intraday.RunNow(job, r.URL.Query().Get("force") == "1"); err != nil {
		h.json(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	h.json(w, http.StatusAccepted, map[string]any{"ok": true, "started": job})
}

// POST /v1/stocks/intraday/reset {"capital": 100000} — only you set the capital.
func (h *StockHandler) IntradayReset(w http.ResponseWriter, r *http.Request) {
	if !h.intradayOrFail(w) {
		return
	}
	var body struct {
		Capital float64 `json:"capital"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body)
	if body.Capital == 0 {
		body.Capital = intraday.DefaultCapital
	}
	if err := h.Intraday.ResetCapital(body.Capital); err != nil {
		h.json(w, 400, map[string]string{"error": err.Error()})
		return
	}
	h.json(w, 200, map[string]bool{"ok": true})
}
