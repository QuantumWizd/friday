package api

import (
	"context"
	"net/http"

	"github.com/raghulr/voice-research-assistant/internal/trader"
)

// TraderControl is the AI paper trader as the API sees it.
type TraderControl interface {
	Status(ctx context.Context) trader.Status
	SetPaused(paused bool)
	RunNow(job string, force bool) error
	Scoreboard(ctx context.Context) (*trader.Scoreboard, error)
}

func (h *StockHandler) traderOrFail(w http.ResponseWriter) bool {
	if h.Trader == nil {
		h.json(w, http.StatusServiceUnavailable, map[string]string{"error": "the AI trader is not set up"})
		return false
	}
	return true
}

// GET /v1/stocks/trader/status
func (h *StockHandler) TraderStatus(w http.ResponseWriter, r *http.Request) {
	if !h.traderOrFail(w) {
		return
	}
	h.json(w, 200, h.Trader.Status(r.Context()))
}

// POST /v1/stocks/trader/pause | resume — the kill switch.
func (h *StockHandler) TraderPause(pause bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !h.traderOrFail(w) {
			return
		}
		h.Trader.SetPaused(pause)
		h.json(w, 200, map[string]any{"ok": true, "paused": pause})
	}
}

// POST /v1/stocks/trader/run-now?job=scan|review|screen|weekly[&force=1]
func (h *StockHandler) TraderRun(w http.ResponseWriter, r *http.Request) {
	if !h.traderOrFail(w) {
		return
	}
	job := r.URL.Query().Get("job")
	if err := h.Trader.RunNow(job, r.URL.Query().Get("force") == "1"); err != nil {
		h.json(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	h.json(w, http.StatusAccepted, map[string]any{"ok": true, "started": job})
}

// TraderScoreboard compares the AI trader with the Nifty ETF and a technical-only baseline.
func (h *StockHandler) TraderScoreboard(w http.ResponseWriter, r *http.Request) {
	if !h.traderOrFail(w) {
		return
	}
	sb, err := h.Trader.Scoreboard(r.Context())
	if err != nil {
		h.json(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	h.json(w, http.StatusOK, sb)
}
