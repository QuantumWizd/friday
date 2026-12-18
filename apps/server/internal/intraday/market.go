package intraday

import (
	"context"
	"strings"
	"time"

	"github.com/raghulr/voice-research-assistant/internal/stocks"
)

// IndexSymbol is the Nifty proxy used for the market regime and direction.
const IndexSymbol = "NIFTYBEES"

// Market is the data the trader needs (so tests can fake it).
type Market interface {
	// Intraday returns today's bars at the interval (minutes), oldest first;
	// the last one may still be forming.
	Intraday(ctx context.Context, symbol string, minutes int) ([]Candle, error)
	Daily(ctx context.Context, symbol string, days int) ([]Candle, error)
	// EventToday reports a results / board-meeting headline for the stock today.
	EventToday(ctx context.Context, symbol string) bool
}

// ServiceMarket adapts stocks.Service.
type ServiceMarket struct{ S *stocks.Service }

func (m ServiceMarket) Intraday(ctx context.Context, symbol string, minutes int) ([]Candle, error) {
	return m.S.IntradayCandles(ctx, symbol, minutes)
}

func (m ServiceMarket) Daily(ctx context.Context, symbol string, days int) ([]Candle, error) {
	return m.S.DailyHistory(ctx, symbol, days)
}

// Historical returns past candles for the backtester (stocks.Service).
func (m ServiceMarket) Historical(ctx context.Context, symbol string, minutes int, from, to time.Time) ([]Candle, error) {
	return m.S.HistoricalCandles(ctx, symbol, minutes, from, to)
}

var eventWords = []string{"results", "board meeting", "earnings", "q1 ", "q2 ", "q3 ", "q4 ", "dividend", "record date", "ex-date", "stock split", "bonus"}

func (m ServiceMarket) EventToday(ctx context.Context, symbol string) bool {
	if m.S.News == nil {
		return false
	}
	hl, err := m.S.News.Fetch(ctx, symbol, symbol, 1, 8)
	if err != nil {
		return false
	}
	for _, h := range hl {
		if !h.Published.IsZero() && time.Since(h.Published) > 20*time.Hour {
			continue
		}
		t := strings.ToLower(h.Title)
		for _, w := range eventWords {
			if strings.Contains(t, w) {
				return true
			}
		}
	}
	return false
}
