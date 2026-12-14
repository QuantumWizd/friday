package trader

import (
	"context"
	"fmt"
	"math"
	"sort"
	"sync"
	"time"

	"github.com/raghulr/voice-research-assistant/internal/stocks"
)

// Evaluation answers "is the AI trader actually any good?" honestly: a few
// lucky weeks look like skill unless every trade is compared with simply
// holding the Nifty 50 over the same dates, and with a dumb technical-only
// rule that needs no AI.

// BTParams are the rules of the technical-only baseline. They mirror the
// trader's protection: stop 2×ATR, target 3×ATR, 15-trading-day time stop.
type BTParams struct {
	EntryScore   int     // buy when the technical score is at least this (50 = "STRONG BUY")
	StopATR      float64 // stop-loss distance in ATRs
	TargetATR    float64
	MaxHoldDays  int
	CooldownDays int
	CostPct      float64 // round-trip cost, % (brokerage, taxes, slippage)
}

func DefaultBTParams() BTParams {
	return BTParams{EntryScore: 50, StopATR: 2, TargetATR: 3, MaxHoldDays: 15, CooldownDays: 3, CostPct: 0.2}
}

// BTTrade is one completed (or simulated) trade.
type BTTrade struct {
	Symbol    string    `json:"symbol"`
	Entry     time.Time `json:"entry"`
	Exit      time.Time `json:"exit"`
	EntryPx   float64   `json:"entry_price"`
	ExitPx    float64   `json:"exit_price"`
	ReturnPct float64   `json:"return_pct"`
	AlphaPct  float64   `json:"alpha_pct"` // return minus the Nifty ETF's over the same dates
	Days      int       `json:"days"`
	Reason    string    `json:"reason"` // stop-loss | target | time-stop
}

// Backtest replays the technical-only rule over daily candles. Signals use only
// data up to the close of day i; the entry fills at the next day's open, so
// there is no look-ahead. If a day's range touches both stop and target the
// stop is assumed first (the pessimistic choice).
func Backtest(symbol string, c []stocks.Candle, p BTParams) []BTTrade {
	var out []BTTrade
	const warmup = 60
	cool := 0
	for i := warmup; i < len(c)-2; i++ {
		if cool > 0 {
			cool--
			continue
		}
		t, err := stocks.Analyze(c[:i+1])
		if err != nil || t.Score < p.EntryScore || t.RSI14 >= 80 || t.ATR14 <= 0 {
			continue
		}
		entry := c[i+1].Open
		if entry <= 0 {
			continue
		}
		stop, target := entry-p.StopATR*t.ATR14, entry+p.TargetATR*t.ATR14
		exitIdx, exitPx, reason := -1, 0.0, ""
		for j := i + 1; j < len(c) && j <= i+1+p.MaxHoldDays; j++ {
			d := c[j]
			switch {
			case d.Low <= stop:
				exitIdx, exitPx, reason = j, math.Min(stop, d.Open), "stop-loss" // a gap below the stop fills at the open
			case d.High >= target:
				exitIdx, exitPx, reason = j, math.Max(target, d.Open), "target"
			case j == i+1+p.MaxHoldDays:
				exitIdx, exitPx, reason = j, d.Close, "time-stop"
			}
			if exitIdx >= 0 {
				break
			}
		}
		if exitIdx < 0 { // ran out of data before the trade resolved
			break
		}
		ret := (exitPx/entry-1)*100 - p.CostPct
		out = append(out, BTTrade{Symbol: symbol, Entry: c[i+1].Time, Exit: c[exitIdx].Time, EntryPx: round2(entry), ExitPx: round2(exitPx),
			ReturnPct: round2(ret), Days: exitIdx - (i + 1), Reason: reason})
		i = exitIdx
		cool = p.CooldownDays
	}
	return out
}

// windowReturn is the benchmark's % change between two dates (close to close).
func windowReturn(bench []stocks.Candle, from, to time.Time) (float64, bool) {
	var a, b float64
	for _, k := range bench {
		if !k.Time.Before(from.Truncate(24*time.Hour)) && a == 0 {
			a = k.Close
		}
		if !k.Time.After(to) {
			b = k.Close
		}
	}
	if a == 0 || b == 0 {
		return 0, false
	}
	return (b/a - 1) * 100, true
}

// Summary aggregates trades.
type Summary struct {
	Trades       int     `json:"trades"`
	Wins         int     `json:"wins"`
	WinRate      float64 `json:"win_rate_pct"`
	AvgReturnPct float64 `json:"avg_return_pct"`
	AvgAlphaPct  float64 `json:"avg_alpha_pct"` // average beat over the Nifty ETF on the same dates
	ProfitFactor float64 `json:"profit_factor"` // gross wins / gross losses
	AvgDays      float64 `json:"avg_days_held"`
}

func Summarize(ts []BTTrade) Summary {
	s := Summary{Trades: len(ts)}
	if len(ts) == 0 {
		return s
	}
	var ret, alpha, days, gw, gl float64
	for _, t := range ts {
		ret += t.ReturnPct
		alpha += t.AlphaPct
		days += float64(t.Days)
		if t.ReturnPct > 0 {
			s.Wins++
			gw += t.ReturnPct
		} else {
			gl -= t.ReturnPct
		}
	}
	n := float64(len(ts))
	s.WinRate, s.AvgReturnPct, s.AvgAlphaPct, s.AvgDays = round2(float64(s.Wins)/n*100), round2(ret/n), round2(alpha/n), round2(days/n)
	if gl > 0 {
		s.ProfitFactor = round2(gw / gl)
	}
	return s
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// baselineUniverse is a fixed set of large, liquid NSE stocks. It is fixed on
// purpose: picking today's top-ranked names would leak the future into the test.
var baselineUniverse = []string{"RELIANCE", "TCS", "HDFCBANK", "INFY", "ICICIBANK", "HINDUNILVR", "ITC", "SBIN", "BHARTIARTL", "KOTAKBANK",
	"LT", "AXISBANK", "ASIANPAINT", "MARUTI", "SUNPHARMA", "TITAN", "BAJFINANCE", "ULTRACEMCO", "WIPRO", "HCLTECH",
	"POWERGRID", "NTPC", "ONGC", "TATASTEEL", "COALINDIA", "TECHM", "NESTLEIND", "JSWSTEEL", "ADANIPORTS", "CIPLA"}

// Scoreboard is the report card.
type Scoreboard struct {
	GeneratedAt time.Time `json:"generated_at"`
	AI          Summary   `json:"ai"`
	AIOpen      int       `json:"ai_open_positions"`
	Baseline    Summary   `json:"technical_only"`
	BaselineFor string    `json:"technical_only_period"`
	BenchSymbol string    `json:"benchmark"`
	BenchPct    float64   `json:"benchmark_return_pct"` // buy-and-hold over the baseline period
	Verdict     string    `json:"verdict"`
	Caveats     []string  `json:"caveats"`
}

type evalCache struct {
	mu sync.Mutex
	at time.Time
	sb *Scoreboard
}

const benchSymbol = "NIFTYBEES"

// Scoreboard compares the AI's closed trades with the Nifty ETF and with the
// technical-only rule backtested over the last ~year. Cached for six hours.
func (t *Trader) Scoreboard(ctx context.Context) (*Scoreboard, error) {
	t.ev.mu.Lock()
	if t.ev.sb != nil && time.Since(t.ev.at) < 6*time.Hour {
		sb := t.ev.sb
		t.ev.mu.Unlock()
		return sb, nil
	}
	t.ev.mu.Unlock()
	if t.History == nil {
		return nil, fmt.Errorf("price history is not available")
	}
	bench, err := t.History(ctx, benchSymbol, 420)
	if err != nil || len(bench) < 100 {
		return nil, fmt.Errorf("could not load the %s benchmark: %v", benchSymbol, err)
	}

	// 1) the AI trader's closed trades, each measured against the benchmark
	var aiTrades []BTTrade
	open := 0
	decs, _ := t.Journal.RecentTraderDecisions(ctx, 500)
	for _, d := range decs {
		if d.Action != "buy" {
			continue
		}
		if d.ClosedAt == nil || d.OutcomePct == nil {
			open++
			continue
		}
		bt := BTTrade{Symbol: d.Symbol, Entry: d.TS, Exit: *d.ClosedAt, EntryPx: d.Price, ReturnPct: *d.OutcomePct, Reason: d.OutcomeReason}
		if d.OutcomeDays != nil {
			bt.Days = int(math.Round(*d.OutcomeDays))
		}
		if b, ok := windowReturn(bench, d.TS, *d.ClosedAt); ok {
			bt.AlphaPct = round2(bt.ReturnPct - b)
		}
		aiTrades = append(aiTrades, bt)
	}

	// 2) the technical-only baseline over the last ~250 trading days
	p := DefaultBTParams()
	var base []BTTrade
	used := 0
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for _, sym := range baselineUniverse {
		wg.Add(1)
		go func(sym string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			c, err := t.History(ctx, sym, 420)
			if err != nil || len(c) < 120 {
				return
			}
			trades := Backtest(sym, c, p)
			for i := range trades {
				if b, ok := windowReturn(bench, trades[i].Entry, trades[i].Exit); ok {
					trades[i].AlphaPct = round2(trades[i].ReturnPct - b)
				}
			}
			mu.Lock()
			base = append(base, trades...)
			used++
			mu.Unlock()
		}(sym)
	}
	wg.Wait()
	sort.Slice(base, func(i, j int) bool { return base[i].Entry.Before(base[j].Entry) })

	sb := &Scoreboard{GeneratedAt: time.Now(), AI: Summarize(aiTrades), AIOpen: open, Baseline: Summarize(base), BenchSymbol: benchSymbol}
	if len(base) > 0 {
		from, to := base[0].Entry, base[len(base)-1].Exit
		sb.BaselineFor = fmt.Sprintf("%s to %s, %d stocks", from.Format("2 Jan 2006"), to.Format("2 Jan 2006"), used)
		if b, ok := windowReturn(bench, from, to); ok {
			sb.BenchPct = round2(b)
		}
	}
	sb.Verdict, sb.Caveats = verdict(sb)

	t.ev.mu.Lock()
	t.ev.sb, t.ev.at = sb, time.Now()
	t.ev.mu.Unlock()
	return sb, nil
}

func verdict(sb *Scoreboard) (string, []string) {
	cav := []string{
		"The technical-only baseline is backtested on a fixed set of large liquid stocks; it cannot include news or the AI's judgement (no historical headlines), so it isolates what the indicators alone would have done.",
		"Backtests ignore market impact and use a flat 0.2% round-trip cost; they are still optimistic.",
	}
	switch {
	case sb.AI.Trades < 20:
		cav = append(cav, fmt.Sprintf("Only %d closed AI trades so far — far too few to judge skill. Aim for 30+ before drawing conclusions.", sb.AI.Trades))
		return "Not enough closed AI trades yet to say anything reliable.", cav
	case sb.AI.AvgAlphaPct > 0 && sb.AI.AvgAlphaPct > sb.Baseline.AvgAlphaPct:
		return "The AI trader is beating both the Nifty ETF and the technical-only rule so far.", cav
	case sb.AI.AvgAlphaPct > 0:
		return "The AI trader beats the Nifty ETF but not the simple technical-only rule — the AI isn't adding value over indicators yet.", cav
	}
	return "The AI trader is not beating simply holding the Nifty ETF so far.", cav
}
