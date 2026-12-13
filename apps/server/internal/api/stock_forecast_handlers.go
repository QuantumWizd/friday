package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/raghulr/voice-research-assistant/internal/stocks"
	"github.com/raghulr/voice-research-assistant/internal/storage"
)

// Hourly forecasts (ARIMAX / SARIMAX / ETS / LSTM) and the saved history of
// forecasts and AI decisions. Everything is stored in Postgres.

type forecastResponse struct {
	Forecast *storage.StockForecast `json:"forecast"`
	Context  []stocks.Candle        `json:"context"` // recent hourly bars before the forecast
	Actuals  []stocks.Candle        `json:"actuals"` // what really happened inside the horizon (so far)
}

func (h *StockHandler) ForecastStatus(w http.ResponseWriter, r *http.Request) {
	f := h.svc.Forecaster
	resp := map[string]any{"available": f.Available(), "days": stocks.ForecastDays, "saving": h.store != nil}
	if f != nil && f.URL != "" {
		resp["service"] = f.URL
		if hl, err := f.Health(r.Context()); err == nil {
			resp["libraries"] = hl
		} else {
			resp["available"] = false
			resp["error"] = "forecaster service not reachable at " + f.URL
		}
	}
	h.json(w, 200, resp)
}

// RunForecast trains the models and saves the result. Takes 1–3 minutes.
func (h *StockHandler) RunForecast(w http.ResponseWriter, r *http.Request) {
	run, err := h.svc.Forecast(r.Context(), chi.URLParam(r, "symbol"))
	if err != nil {
		code := http.StatusBadGateway
		switch {
		case errors.Is(err, stocks.ErrForecastBusy):
			code = http.StatusConflict
		case strings.Contains(err.Error(), "unknown NSE symbol"):
			code = http.StatusNotFound
		case strings.Contains(err.Error(), "not installed"):
			code = http.StatusServiceUnavailable
		}
		h.json(w, code, map[string]string{"error": err.Error()})
		return
	}
	rec := &storage.StockForecast{
		ID: uuid.New(), Symbol: run.Symbol, Name: run.Name, Interval: "1h", Bars: run.Bars,
		TrainedTo: run.TrainedTo, HorizonFrom: run.Future[0], HorizonTo: run.Future[len(run.Future)-1],
		LastClose: run.LastClose, BestModel: run.BestModel, Result: run.Result, CreatedAt: time.Now(),
	}
	if h.store != nil {
		// The client may have gone away during a long run; save regardless.
		sctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 15*time.Second)
		defer cancel()
		if err := h.store.SaveStockForecast(sctx, rec); err != nil {
			h.logger.Warn("stocks: forecast not saved", zap.Error(err))
		}
	}
	h.logger.Info("stocks: forecast done", zap.String("symbol", run.Symbol), zap.String("best", run.BestModel), zap.Int("bars", run.Bars))
	h.json(w, 200, forecastResponse{Forecast: rec, Context: run.Context, Actuals: []stocks.Candle{}})
}

func (h *StockHandler) ListForecasts(w http.ResponseWriter, r *http.Request) {
	if h.store == nil {
		h.json(w, 200, map[string]any{"forecasts": []storage.StockForecast{}})
		return
	}
	list, err := h.store.ListStockForecasts(r.Context(), strings.ToUpper(chi.URLParam(r, "symbol")), 30)
	if err != nil {
		h.json(w, 500, map[string]string{"error": err.Error()})
		return
	}
	h.json(w, 200, map[string]any{"forecasts": list})
}

// GetForecast returns a saved forecast plus the actual prices since, so old
// predictions can be checked against reality.
func (h *StockHandler) GetForecast(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil || h.store == nil {
		h.json(w, 404, map[string]string{"error": "forecast not found"})
		return
	}
	f, err := h.store.GetStockForecast(r.Context(), id)
	if err != nil {
		h.json(w, 404, map[string]string{"error": "forecast not found"})
		return
	}
	resp := forecastResponse{Forecast: f, Context: h.svc.RecentHourly(r.Context(), f.Symbol, f.TrainedTo, 70), Actuals: []stocks.Candle{}}
	if resp.Context == nil {
		resp.Context = []stocks.Candle{}
	}
	if time.Now().After(f.HorizonFrom) {
		if a, err := h.svc.ActualsBetween(r.Context(), f.Symbol, f.HorizonFrom, f.HorizonTo); err == nil && a != nil {
			resp.Actuals = a
		}
	}
	h.json(w, 200, resp)
}

func (h *StockHandler) DeleteForecast(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil || h.store == nil {
		h.json(w, 404, map[string]string{"error": "forecast not found"})
		return
	}
	if err := h.store.DeleteStockForecast(r.Context(), id); err != nil {
		h.json(w, 500, map[string]string{"error": err.Error()})
		return
	}
	h.json(w, 200, map[string]bool{"ok": true})
}

func (h *StockHandler) ListAnalyses(w http.ResponseWriter, r *http.Request) {
	if h.store == nil {
		h.json(w, 200, map[string]any{"analyses": []storage.StockAnalysis{}})
		return
	}
	list, err := h.store.ListStockAnalyses(r.Context(), strings.ToUpper(chi.URLParam(r, "symbol")), 30)
	if err != nil {
		h.json(w, 500, map[string]string{"error": err.Error()})
		return
	}
	h.json(w, 200, map[string]any{"analyses": list})
}

// saveAnalysis stores each new AI decision once (cached repeats are skipped).
func (h *StockHandler) saveAnalysis(a *stocks.Analysis) {
	if h.store == nil || a == nil {
		return
	}
	h.savedMu.Lock()
	if h.savedAt[a.Symbol].Equal(a.GeneratedAt) {
		h.savedMu.Unlock()
		return
	}
	h.savedAt[a.Symbol] = a.GeneratedAt
	h.savedMu.Unlock()

	payload, _ := json.Marshal(a)
	rec := &storage.StockAnalysis{Symbol: a.Symbol, FinalSignal: a.FinalSignal, CombinedScore: a.CombinedScore,
		Model: a.Model, Payload: payload, CreatedAt: a.GeneratedAt}
	if a.Technical != nil {
		rec.Price = a.Technical.Price
	}
	if a.AI != nil {
		rec.Verdict, rec.Confidence = a.AI.Verdict, a.AI.Confidence
		rec.Entry, rec.StopLoss, rec.Target = a.AI.Entry, a.AI.StopLoss, a.AI.Target
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := h.store.SaveStockAnalysis(ctx, rec); err != nil {
			h.logger.Warn("stocks: analysis not saved", zap.Error(err))
		}
	}()
}
