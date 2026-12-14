package stocks

import "context"

// ScreenRow is one stock's cheap, code-only snapshot used to shortlist the
// whole market before any LLM is involved.
type ScreenRow struct {
	Symbol      string  `json:"symbol"`
	Name        string  `json:"name"`
	Price       float64 `json:"price"`
	Score       int     `json:"score"` // technical score -100..100
	Signal      string  `json:"signal"`
	RSI         float64 `json:"rsi14"`
	Trend       string  `json:"trend"`
	TradedValue float64 `json:"traded_value"` // 20-day average of close × volume, in ₹
}

// Universe is every NSE equity Friday knows about.
func (s *Service) Universe() []Instrument { return s.Upstox.Symbols() }

// Screen computes a ScreenRow without caching the candles (so scanning ~2,000
// stocks doesn't fill memory).
func (s *Service) Screen(ctx context.Context, in Instrument) (*ScreenRow, error) {
	c, err := s.Upstox.DailyCandles(ctx, in.Key, 300)
	if err != nil {
		return nil, err
	}
	t, err := Analyze(c)
	if err != nil {
		return nil, err
	}
	row := &ScreenRow{Symbol: in.Symbol, Name: in.Name, Price: t.Price, Score: t.Score, Signal: t.Signal, RSI: t.RSI14, Trend: t.Trend}
	n := 20
	if len(c) < n {
		n = len(c)
	}
	var sum float64
	for _, k := range c[len(c)-n:] {
		sum += k.Close * k.Volume
	}
	row.TradedValue = sum / float64(n)
	return row, nil
}
