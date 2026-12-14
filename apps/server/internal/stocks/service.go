package stocks

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
)

// Chart is the payload for the stock chart.
type Chart struct {
	Symbol  string    `json:"symbol"`
	Name    string    `json:"name"`
	Candles []Candle  `json:"candles"`
	Series  Series    `json:"series"`
	Updated time.Time `json:"updated"`
}

// Quote is a lightweight watchlist row.
type Quote struct {
	Symbol    string  `json:"symbol"`
	Name      string  `json:"name"`
	Price     float64 `json:"price"`
	Change    float64 `json:"change"`
	ChangePct float64 `json:"change_pct"`
	Score     int     `json:"score"`
	Signal    string  `json:"signal"`
	RSI       float64 `json:"rsi14"`
	Trend     string  `json:"trend"`
	Spark     Line    `json:"spark"` // last ~30 closes
	Error     string  `json:"error,omitempty"`
}

// Analysis is the full technical + news + AI decision for one stock.
type Analysis struct {
	Symbol        string     `json:"symbol"`
	Name          string     `json:"name"`
	Technical     *Technical `json:"technical"`
	AI            *AIView    `json:"ai,omitempty"`
	AIError       string     `json:"ai_error,omitempty"`
	News          []Headline `json:"news"`
	NewsError     string     `json:"news_error,omitempty"`
	CombinedScore int        `json:"combined_score"` // 60% technical + 40% news
	FinalSignal   string     `json:"final_signal"`   // after the risk gate
	RiskReward    float64    `json:"risk_reward"`
	GateNotes     []string   `json:"gate_notes"`
	Model         string     `json:"model"`
	Mode          string     `json:"mode"` // always "paper" — no orders are placed
	GeneratedAt   time.Time  `json:"generated_at"`
}

type cached[T any] struct {
	v  T
	at time.Time
}

// Service ties Upstox data, indicators, news and the Groq analyst together.
type Service struct {
	Upstox  *Upstox
	News    *NewsFetcher
	Analyst *Analyst
	Account *Account
	Paper   *PaperBook

	// OnPaperExit, when set, is told (asynchronously) about paper positions
	// auto-closed at their stop-loss or target.
	OnPaperExit func([]PaperTrade)

	// Forecaster runs the hourly ARIMAX/SARIMAX/ETS/LSTM models (forecast.go).
	Forecaster *Forecaster

	mu       sync.Mutex
	candles  map[string]cached[[]Candle]
	analyses map[string]cached[*Analysis]
	hourly   map[string]cached[[]Candle]
	// last refresh of today's hourly bars per symbol (see HourlyCandles)
	hourlyLive map[string]time.Time
}

func NewService(up *Upstox, nf *NewsFetcher, an *Analyst) *Service {
	return &Service{Upstox: up, News: nf, Analyst: an,
		candles: map[string]cached[[]Candle]{}, analyses: map[string]cached[*Analysis]{}, hourly: map[string]cached[[]Candle]{}}
}

const (
	candleTTL   = 60 * time.Second
	analysisTTL = 15 * time.Minute
	historyDays = 400 // enough for the 200-day average and 52-week range
)

func (s *Service) resolve(symbol string) (Instrument, error) {
	in, ok := s.Upstox.Lookup(symbol)
	if !ok {
		return Instrument{}, fmt.Errorf("unknown NSE symbol %q", symbol)
	}
	return in, nil
}

func (s *Service) getCandles(ctx context.Context, in Instrument) ([]Candle, error) {
	s.mu.Lock()
	c, ok := s.candles[in.Symbol]
	s.mu.Unlock()
	if ok && time.Since(c.at) < candleTTL {
		return c.v, nil
	}
	data, err := s.Upstox.DailyCandles(ctx, in.Key, historyDays)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.candles[in.Symbol] = cached[[]Candle]{data, time.Now()}
	s.mu.Unlock()
	return data, nil
}

// DailyHistory returns raw daily candles (not cached) for backtests.
func (s *Service) DailyHistory(ctx context.Context, symbol string, days int) ([]Candle, error) {
	in, err := s.resolve(symbol)
	if err != nil {
		return nil, err
	}
	return s.Upstox.DailyCandles(ctx, in.Key, days)
}

// Chart returns the last `days` candles plus indicator lines.
func (s *Service) Chart(ctx context.Context, symbol string, days int) (*Chart, error) {
	in, err := s.resolve(symbol)
	if err != nil {
		return nil, err
	}
	all, err := s.getCandles(ctx, in)
	if err != nil {
		return nil, err
	}
	ser := ComputeSeries(all) // compute on full history so EMAs are warmed up
	start := 0
	if days > 0 && len(all) > days {
		start = len(all) - days
	}
	cut := func(l Line) Line { return l[start:] }
	return &Chart{Symbol: in.Symbol, Name: in.Name, Candles: all[start:], Updated: time.Now(), Series: Series{
		EMA20: cut(ser.EMA20), EMA50: cut(ser.EMA50), RSI: cut(ser.RSI), MACD: cut(ser.MACD),
		Sig: cut(ser.Sig), Hist: cut(ser.Hist), BBU: cut(ser.BBU), BBL: cut(ser.BBL)}}, nil
}

// Technical returns just the indicator snapshot (fast, no AI).
func (s *Service) Technical(ctx context.Context, symbol string) (*Technical, error) {
	in, err := s.resolve(symbol)
	if err != nil {
		return nil, err
	}
	c, err := s.getCandles(ctx, in)
	if err != nil {
		return nil, err
	}
	return Analyze(c)
}

// Quotes builds watchlist rows in parallel.
func (s *Service) Quotes(ctx context.Context, symbols []string) []Quote {
	out := make([]Quote, len(symbols))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4) // stay well inside Upstox rate limits
	for i, sym := range symbols {
		wg.Add(1)
		go func(i int, sym string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			q := Quote{Symbol: sym}
			in, err := s.resolve(sym)
			if err != nil {
				q.Error = err.Error()
				out[i] = q
				return
			}
			q.Symbol, q.Name = in.Symbol, in.Name
			c, err := s.getCandles(ctx, in)
			if err != nil {
				q.Error = err.Error()
				out[i] = q
				return
			}
			t, err := Analyze(c)
			if err != nil {
				q.Error = err.Error()
				out[i] = q
				return
			}
			q.Price, q.Change, q.ChangePct, q.Score, q.Signal, q.RSI, q.Trend = t.Price, t.Change, t.ChangePct, t.Score, t.Signal, t.RSI14, t.Trend
			from := len(c) - 30
			if from < 0 {
				from = 0
			}
			q.Spark = Line(closes(c[from:]))
			out[i] = q
		}(i, sym)
	}
	wg.Wait()
	return out
}

// Analyze runs the full pipeline: indicators → news → Groq → risk gate.
// Results are cached for 15 minutes unless force is set.
func (s *Service) Analyze(ctx context.Context, symbol string, force bool) (*Analysis, error) {
	in, err := s.resolve(symbol)
	if err != nil {
		return nil, err
	}
	if !force {
		s.mu.Lock()
		c, ok := s.analyses[in.Symbol]
		s.mu.Unlock()
		if ok && time.Since(c.at) < analysisTTL {
			return c.v, nil
		}
	}
	candles, err := s.getCandles(ctx, in)
	if err != nil {
		return nil, err
	}
	t, err := Analyze(candles)
	if err != nil {
		return nil, err
	}
	a := &Analysis{Symbol: in.Symbol, Name: in.Name, Technical: t, Mode: "paper", GeneratedAt: time.Now(), Model: s.Analyst.Model()}

	news, err := s.News.Fetch(ctx, in.Symbol, in.Name, 7, 12)
	if err != nil {
		a.NewsError = err.Error()
	}
	a.News = news
	if a.News == nil {
		a.News = []Headline{}
	}

	ai, err := s.Analyst.Analyze(ctx, in.Symbol, in.Name, t, news)
	if err != nil {
		a.AIError = err.Error()
	}
	a.AI = ai
	s.gate(a)

	s.mu.Lock()
	s.analyses[in.Symbol] = cached[*Analysis]{a, time.Now()}
	s.mu.Unlock()
	return a, nil
}

// gate is the risk manager: hard rules the AI cannot override.
func (s *Service) gate(a *Analysis) {
	t := a.Technical
	newsPts := 0.0
	if a.AI != nil {
		newsPts = a.AI.NewsScore * 100
	}
	a.CombinedScore = int(math.Round(0.6*float64(t.Score) + 0.4*newsPts))
	a.FinalSignal = SignalFor(a.CombinedScore)
	note := func(s string) { a.GateNotes = append(a.GateNotes, s) }

	if a.AI == nil {
		note("AI analysis unavailable — signal is technical only.")
		a.FinalSignal = SignalFor(t.Score)
		return
	}
	ai := a.AI
	dir := func(sig string) int {
		switch sig {
		case "BUY", "STRONG BUY":
			return 1
		case "SELL", "STRONG SELL":
			return -1
		}
		return 0
	}
	if d := dir(a.FinalSignal); d != 0 && dir(ai.Verdict) != d {
		note(fmt.Sprintf("AI verdict (%s) disagrees with the combined score — downgraded to HOLD.", ai.Verdict))
		a.FinalSignal = "HOLD"
	}
	if ai.Confidence < 0.55 && a.FinalSignal != "HOLD" {
		note(fmt.Sprintf("AI confidence %.0f%% is below the 55%% minimum — downgraded to HOLD.", ai.Confidence*100))
		a.FinalSignal = "HOLD"
	}
	if ai.Entry > 0 && ai.StopLoss > 0 && ai.Target > 0 {
		risk := math.Abs(ai.Entry - ai.StopLoss)
		if risk > 0 {
			a.RiskReward = math.Round(math.Abs(ai.Target-ai.Entry)/risk*100) / 100
		}
		if a.RiskReward > 0 && a.RiskReward < 1.5 && a.FinalSignal != "HOLD" {
			note(fmt.Sprintf("Risk/reward %.2f is below 1.5 — downgraded to HOLD.", a.RiskReward))
			a.FinalSignal = "HOLD"
		}
		if t.ATR14 > 0 && risk > 3*t.ATR14 {
			note("Stop-loss is more than 3× ATR away — position size should be reduced.")
		}
	}
	if t.RSI14 >= 80 && dir(a.FinalSignal) > 0 {
		note("RSI above 80 — no new buys while this overbought.")
		a.FinalSignal = "HOLD"
	}
	if len(a.GateNotes) == 0 {
		note("All risk checks passed.")
	}
}

// ── account + paper trading ───────────────────────────────────────────────

// AttachAccount wires the Upstox login and the paper book into the service.
func (s *Service) AttachAccount(acc *Account, paper *PaperBook) {
	s.Account, s.Paper = acc, paper
	s.Upstox.SetTokenSource(acc.Token)
}

// livePrices returns the latest price for each symbol (cached candles).
func (s *Service) livePrices(ctx context.Context, syms []string) map[string]float64 {
	out := map[string]float64{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for _, sym := range syms {
		wg.Add(1)
		go func(sym string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if t, err := s.Technical(ctx, sym); err == nil {
				mu.Lock()
				out[sym] = t.Price
				mu.Unlock()
			}
		}(sym)
	}
	wg.Wait()
	return out
}

// LivePrices is livePrices for other packages (the alert watcher).
func (s *Service) LivePrices(ctx context.Context, syms []string) map[string]float64 {
	return s.livePrices(ctx, syms)
}

// PaperSummary marks paper positions to market, closing any whose
// stop-loss or target was hit.
func (s *Service) PaperSummary(ctx context.Context) (PaperSummary, []PaperTrade) {
	prices := s.livePrices(ctx, s.Paper.Symbols())
	exits := s.Paper.CheckExits(prices)
	if len(exits) > 0 && s.OnPaperExit != nil {
		go s.OnPaperExit(exits)
	}
	return s.Paper.Summary(prices), exits
}

// PaperOrder fills a paper order at the live price. For AI orders with no
// stop-loss/target, the latest cached AI analysis supplies them.
func (s *Service) PaperOrder(ctx context.Context, o PaperOrder) (*PaperTrade, error) {
	in, err := s.resolve(o.Symbol)
	if err != nil {
		return nil, err
	}
	t, err := s.Technical(ctx, in.Symbol)
	if err != nil {
		return nil, err
	}
	o.Symbol, o.Name, o.Price = in.Symbol, in.Name, t.Price
	if strings.EqualFold(o.Side, "BUY") && o.StopLoss == 0 {
		s.mu.Lock()
		c, ok := s.analyses[in.Symbol]
		s.mu.Unlock()
		if ok && c.v.AI != nil && time.Since(c.at) < 2*time.Hour {
			o.StopLoss, o.Target = c.v.AI.StopLoss, c.v.AI.Target
			if o.Note == "" {
				o.Note = fmt.Sprintf("AI %s, confidence %.0f%%", c.v.FinalSignal, c.v.AI.Confidence*100)
			}
		} else if t.ATR14 > 0 {
			// Default protection: 2 ATR stop, 3 ATR target.
			o.StopLoss, o.Target = t.Price-2*t.ATR14, t.Price+3*t.ATR14
		}
		if o.StopLoss >= t.Price {
			o.StopLoss = 0
		}
	}
	return s.Paper.Place(o)
}

// SuggestQty sizes a paper buy for a symbol from the latest analysis.
func (s *Service) SuggestQty(ctx context.Context, symbol string) (int, float64, float64) {
	in, err := s.resolve(symbol)
	if err != nil {
		return 0, 0, 0
	}
	t, err := s.Technical(ctx, in.Symbol)
	if err != nil {
		return 0, 0, 0
	}
	sl := t.Price - 2*t.ATR14
	s.mu.Lock()
	if c, ok := s.analyses[in.Symbol]; ok && c.v.AI != nil && c.v.AI.StopLoss > 0 && c.v.AI.StopLoss < t.Price {
		sl = c.v.AI.StopLoss
	}
	s.mu.Unlock()
	return s.Paper.SuggestQty(t.Price, sl), t.Price, sl
}
