package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"go.uber.org/zap"

	customMiddleware "github.com/raghulr/voice-research-assistant/internal/middleware"
	"github.com/raghulr/voice-research-assistant/internal/stocks"
	"github.com/raghulr/voice-research-assistant/internal/storage"
)

// StockHandler serves /v1/stocks/* for the Friday Stock Analyzer page.
// Analysis only — it never places orders.
type StockHandler struct {
	svc    *stocks.Service
	store  *storage.Storage // forecasts + AI decisions are saved here (nil = not saved)
	logger *zap.Logger

	// Trader is the autonomous paper trader (nil = not set up).
	Trader TraderControl

	// Intraday is the separate intraday paper trader (nil = not set up).
	Intraday IntradayControl

	// TestAlert sends a test notification (set from main when alerts are on).
	TestAlert func(ctx context.Context) error

	savedMu sync.Mutex
	savedAt map[string]time.Time // last AI analysis saved per symbol
}

// AlertTest sends a test alert on the configured channel(s).
func (h *StockHandler) AlertTest(w http.ResponseWriter, r *http.Request) {
	if h.TestAlert == nil {
		h.json(w, 503, map[string]string{"error": "alerts are not set up"})
		return
	}
	if err := h.TestAlert(r.Context()); err != nil {
		h.json(w, 502, map[string]string{"error": err.Error()})
		return
	}
	h.json(w, 200, map[string]string{"status": "sent"})
}

func NewStockHandler(svc *stocks.Service, store *storage.Storage, logger *zap.Logger) *StockHandler {
	return &StockHandler{svc: svc, store: store, logger: logger, savedAt: map[string]time.Time{}}
}

func (h *StockHandler) Routes(r chi.Router) {
	// Demat account (read-only) and paper trading: localhost only, or a
	// logged-in session when the password gate (FRIDAY_PASSWORD) is on.
	r.Group(func(r chi.Router) {
		r.Use(customMiddleware.LocalOrAuth)
		r.Get("/account/status", h.AccountStatus)
		r.Get("/account/holdings", h.Holdings)
		r.Get("/account/positions", h.Positions)
		r.Get("/account/funds", h.Funds)
		r.Post("/account/disconnect", h.Disconnect)
		r.Get("/paper", h.PaperSummary)
		r.Get("/paper/suggest/{symbol}", h.PaperSuggest)
		r.Post("/paper/order", h.PaperOrder)
		r.Post("/paper/reset", h.PaperReset)
		r.Post("/alerts/test", h.AlertTest)
		r.Get("/trader/status", h.TraderStatus)
		r.Get("/trader/scoreboard", h.TraderScoreboard)
		r.Post("/trader/pause", h.TraderPause(true))
		r.Post("/trader/resume", h.TraderPause(false))
		r.Post("/trader/run-now", h.TraderRun)
		r.Get("/intraday/status", h.IntradayStatus)
		r.Get("/intraday/scoreboard", h.IntradayScoreboard)
		r.Get("/intraday/report", h.IntradayReport)
		r.Post("/intraday/backtest", h.IntradayBacktest)
		r.Post("/intraday/pause", h.IntradayPause(true))
		r.Post("/intraday/resume", h.IntradayPause(false))
		r.Post("/intraday/kill", h.IntradayKill)
		r.Post("/intraday/run-now", h.IntradayRun)
		r.Post("/intraday/reset", h.IntradayReset)
	})

	r.Get("/status", h.Status)
	r.Get("/search", h.Search)
	r.Get("/quotes", h.Quotes)
	r.Get("/{symbol}/chart", h.Chart)
	r.Get("/{symbol}/technical", h.Technical)
	r.Post("/{symbol}/analyze", h.Analyze)
	r.Get("/{symbol}/analyses", h.ListAnalyses)

	// Hourly forecasts — ARIMAX, SARIMAX, exponential smoothing, LSTM.
	r.Get("/forecast/status", h.ForecastStatus)
	r.Post("/{symbol}/forecast", h.RunForecast)
	r.Get("/{symbol}/forecasts", h.ListForecasts)
	r.Get("/forecasts/{id}", h.GetForecast)
	r.Delete("/forecasts/{id}", h.DeleteForecast)
}

func (h *StockHandler) json(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		h.logger.Warn("stocks: encode response", zap.Error(err))
	}
}

func (h *StockHandler) fail(w http.ResponseWriter, err error) {
	code := http.StatusBadGateway
	if strings.Contains(err.Error(), "unknown NSE symbol") {
		code = http.StatusNotFound
	}
	h.json(w, code, map[string]string{"error": err.Error()})
}

func (h *StockHandler) Status(w http.ResponseWriter, r *http.Request) {
	h.json(w, 200, map[string]any{
		"ai_configured": h.svc.Analyst.Configured(),
		"ai_model":      h.svc.Analyst.Model(),
		"mode":          "paper",
	})
}

func (h *StockHandler) Search(w http.ResponseWriter, r *http.Request) {
	res := h.svc.Upstox.Search(r.URL.Query().Get("q"), 12)
	if res == nil {
		res = []stocks.Instrument{}
	}
	h.json(w, 200, map[string]any{"results": res})
}

func (h *StockHandler) Quotes(w http.ResponseWriter, r *http.Request) {
	var syms []string
	for _, s := range strings.Split(r.URL.Query().Get("symbols"), ",") {
		if s = strings.ToUpper(strings.TrimSpace(s)); s != "" && len(syms) < 40 {
			syms = append(syms, s)
		}
	}
	h.json(w, 200, map[string]any{"quotes": h.svc.Quotes(r.Context(), syms)})
}

func (h *StockHandler) Chart(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("interval") == "1h" {
		bars, _ := strconv.Atoi(q.Get("bars"))
		if bars <= 0 {
			bars = 154 // ~1 month of hourly bars
		}
		c, err := h.svc.ChartHourly(r.Context(), chi.URLParam(r, "symbol"), bars)
		if err != nil {
			h.fail(w, err)
			return
		}
		h.json(w, 200, c)
		return
	}
	days, _ := strconv.Atoi(q.Get("days"))
	if days <= 0 {
		days = 180
	}
	c, err := h.svc.Chart(r.Context(), chi.URLParam(r, "symbol"), days)
	if err != nil {
		h.fail(w, err)
		return
	}
	h.json(w, 200, c)
}

func (h *StockHandler) Technical(w http.ResponseWriter, r *http.Request) {
	t, err := h.svc.Technical(r.Context(), chi.URLParam(r, "symbol"))
	if err != nil {
		h.fail(w, err)
		return
	}
	h.json(w, 200, t)
}

func (h *StockHandler) Analyze(w http.ResponseWriter, r *http.Request) {
	force := r.URL.Query().Get("force") == "1"
	a, err := h.svc.Analyze(r.Context(), chi.URLParam(r, "symbol"), force)
	if err != nil {
		h.fail(w, err)
		return
	}
	h.saveAnalysis(a)
	h.json(w, 200, a)
}

// ── Upstox OAuth (browser navigations) ─────────────────────────────────────

// AuthRoutes mounts /auth/upstox/login and /auth/upstox/callback.
func (h *StockHandler) AuthRoutes(r chi.Router) {
	r.Use(customMiddleware.LocalNavOrAuth)
	r.Get("/login", h.Login)
	r.Get("/callback", h.Callback)
}

func (h *StockHandler) Login(w http.ResponseWriter, r *http.Request) {
	u, err := h.svc.Account.LoginURL()
	if err != nil {
		http.Redirect(w, r, "/stocks?view=account&upstox_error="+url.QueryEscape(err.Error()), http.StatusFound)
		return
	}
	http.Redirect(w, r, u, http.StatusFound)
}

func (h *StockHandler) Callback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if e := q.Get("error"); e != "" || q.Get("code") == "" {
		if e == "" {
			e = "Upstox did not return a login code"
		}
		http.Redirect(w, r, "/stocks?view=account&upstox_error="+url.QueryEscape(e), http.StatusFound)
		return
	}
	if err := h.svc.Account.Exchange(r.Context(), q.Get("code"), q.Get("state")); err != nil {
		h.logger.Warn("upstox login failed", zap.Error(err))
		http.Redirect(w, r, "/stocks?view=account&upstox_error="+url.QueryEscape(err.Error()), http.StatusFound)
		return
	}
	st := h.svc.Account.Status()
	h.logger.Info("upstox connected", zap.String("user_id", st.UserID))
	http.Redirect(w, r, "/stocks?view=account&connected=1", http.StatusFound)
}

// ── account (read-only) ───────────────────────────────────────────────────

func (h *StockHandler) accountErr(w http.ResponseWriter, err error) {
	code := http.StatusBadGateway
	if errors.Is(err, stocks.ErrNotConnected) {
		code = http.StatusUnauthorized
	}
	h.json(w, code, map[string]string{"error": err.Error()})
}

func (h *StockHandler) AccountStatus(w http.ResponseWriter, r *http.Request) {
	h.json(w, 200, h.svc.Account.Status())
}

func (h *StockHandler) Holdings(w http.ResponseWriter, r *http.Request) {
	hs, err := h.svc.Account.Holdings(r.Context())
	if err != nil {
		h.accountErr(w, err)
		return
	}
	h.json(w, 200, map[string]any{"holdings": hs})
}

func (h *StockHandler) Positions(w http.ResponseWriter, r *http.Request) {
	ps, err := h.svc.Account.Positions(r.Context())
	if err != nil {
		h.accountErr(w, err)
		return
	}
	h.json(w, 200, map[string]any{"positions": ps})
}

func (h *StockHandler) Funds(w http.ResponseWriter, r *http.Request) {
	f, err := h.svc.Account.Funds(r.Context())
	if err != nil {
		h.accountErr(w, err)
		return
	}
	h.json(w, 200, f)
}

func (h *StockHandler) Disconnect(w http.ResponseWriter, r *http.Request) {
	h.svc.Account.Disconnect()
	h.json(w, 200, map[string]bool{"ok": true})
}

// ── paper trading ─────────────────────────────────────────────────────────

func (h *StockHandler) PaperSummary(w http.ResponseWriter, r *http.Request) {
	sum, exits := h.svc.PaperSummary(r.Context())
	if exits == nil {
		exits = []stocks.PaperTrade{}
	}
	h.json(w, 200, map[string]any{"summary": sum, "auto_exits": exits})
}

func (h *StockHandler) PaperSuggest(w http.ResponseWriter, r *http.Request) {
	qty, price, sl := h.svc.SuggestQty(r.Context(), chi.URLParam(r, "symbol"))
	h.json(w, 200, map[string]any{"qty": qty, "price": price, "stop_loss": sl})
}

func (h *StockHandler) PaperOrder(w http.ResponseWriter, r *http.Request) {
	var o stocks.PaperOrder
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&o); err != nil {
		h.json(w, 400, map[string]string{"error": "invalid order"})
		return
	}
	t, err := h.svc.PaperOrder(r.Context(), o)
	if err != nil {
		h.json(w, 400, map[string]string{"error": err.Error()})
		return
	}
	h.logger.Info("paper trade", zap.String("symbol", t.Symbol), zap.String("side", t.Side), zap.Int("qty", t.Qty), zap.Float64("price", t.Price))
	h.json(w, 200, t)
}

func (h *StockHandler) PaperReset(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Capital float64 `json:"capital"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body)
	if body.Capital == 0 {
		body.Capital = stocks.DefaultPaperCapital
	}
	if err := h.svc.Paper.Reset(body.Capital); err != nil {
		h.json(w, 400, map[string]string{"error": err.Error()})
		return
	}
	h.json(w, 200, map[string]bool{"ok": true})
}
