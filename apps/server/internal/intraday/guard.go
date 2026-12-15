package intraday

import (
	"fmt"
	"math"
	"time"
)

// Check names, as they appear in the decision JSON.
const (
	ChkWindow  = "window"
	ChkLimits  = "limits"
	ChkFilter  = "filters"
	ChkRegime  = "regime"
	ChkConfirm = "confirmation"
	ChkRR      = "rr"
	ChkCosts   = "costs"
)

// Proposal is a candidate entry, before any order.
type Proposal struct {
	Symbol string
	Side   string
	Entry  float64
	Stop   float64
	Target float64
	Qty    int
}

// OpenPos is what the guard needs to know about an open position.
type OpenPos struct {
	Symbol string
	Value  float64 // qty × price
}

// State is the account situation at decision time.
type State struct {
	Now           time.Time
	Capital       float64 // trading capital: equity at the start of the day
	Positions     []OpenPos
	EntriesToday  int
	ConsecLosses  int
	DayPnL        float64 // realised + open, net
	Peak, Equity  float64
	Paused        bool
	Halted        string // non-empty = no new trades today (reason)
	Regime        string
	StaleData     bool
	SymbolRejects int // rejected orders for this symbol today
}

// Risk budget multiplier: half size in the high-volatility regime or after the
// daily profit lock is reached.
func (l Limits) sizeMultiplier(s State) float64 {
	m := 1.0
	if s.Regime == RegimeHighVol {
		m *= 0.5
	}
	if s.Capital > 0 && s.DayPnL >= s.Capital*l.ProfitLockPct/100 {
		m *= 0.5
	}
	return m
}

// Size is the position size from the stop distance, capped by per-stock
// exposure and the remaining total exposure. Zero means skip the trade.
func (l Limits) Size(s State, entry, stop float64) int {
	risk := math.Abs(entry - stop)
	if entry <= 0 || risk <= 0 || s.Capital <= 0 {
		return 0
	}
	budget := s.Capital * l.RiskPerTradePct / 100 * l.sizeMultiplier(s)
	q := math.Floor(budget / risk)
	q = math.Min(q, math.Floor(s.Capital*l.MaxStockPct/100/entry))
	var used float64
	for _, p := range s.Positions {
		used += p.Value
	}
	q = math.Min(q, math.Floor((s.Capital*l.MaxTotalExposure-used)/entry))
	if q < 0 {
		q = 0
	}
	return int(q)
}

// Validate returns what failed. Empty = every check passed. It is the last
// word before an order, whatever the model said.
func (l Limits) Validate(p Proposal, s State, c Costs) (passed, failed []string) {
	add := func(ok bool, name, why string) {
		if ok {
			passed = append(passed, name)
		} else {
			failed = append(failed, name+": "+why)
		}
	}
	// window
	w := l.WindowAt(s.Now)
	add(w == WinEntry, ChkWindow, fmt.Sprintf("outside the entry window (%s)", w))

	// hard limits
	var lim []string
	if s.Paused {
		lim = append(lim, "trading is paused")
	}
	if s.Halted != "" {
		lim = append(lim, "halted for today: "+s.Halted)
	}
	if s.StaleData {
		lim = append(lim, "market data is stale")
	}
	if s.Capital > 0 && s.DayPnL <= -s.Capital*l.DailyLossPct/100 {
		lim = append(lim, "daily loss limit reached")
	}
	if s.ConsecLosses >= l.MaxConsecLosses {
		lim = append(lim, fmt.Sprintf("%d losing trades in a row", s.ConsecLosses))
	}
	if s.EntriesToday >= l.MaxTradesPerDay {
		lim = append(lim, "max trades per day reached")
	}
	if len(s.Positions) >= l.MaxOpenPositions {
		lim = append(lim, "max open positions reached")
	}
	if s.Peak > 0 && (s.Peak-s.Equity)/s.Peak*100 >= l.DrawdownPausePct {
		lim = append(lim, "drawdown limit reached")
	}
	if s.SymbolRejects >= 2 {
		lim = append(lim, "order rejected twice today for this stock")
	}
	for _, o := range s.Positions {
		if o.Symbol == p.Symbol {
			lim = append(lim, "already in this stock (no adding to positions)")
		}
	}
	long := p.Side == SideLong
	if p.Entry <= 0 || p.Stop <= 0 || long && p.Stop >= p.Entry || !long && p.Stop <= p.Entry {
		lim = append(lim, "stop-loss must be set on the losing side of the entry")
	}
	if p.Qty <= 0 {
		lim = append(lim, "size is zero")
	} else {
		if s.Capital > 0 && float64(p.Qty)*p.Entry > s.Capital*l.MaxStockPct/100+0.01 {
			lim = append(lim, "over the single-stock exposure cap")
		}
		if s.Capital > 0 && float64(p.Qty)*math.Abs(p.Entry-p.Stop) > s.Capital*l.RiskPerTradePct/100+0.01 {
			lim = append(lim, "risk per trade is over budget")
		}
	}
	add(len(lim) == 0, ChkLimits, join(lim))

	// regime
	add(s.Regime == RegimeTrending, ChkRegime, "regime is "+s.Regime+", only trending days are traded")

	// reward : risk and costs, after costs
	if p.Qty > 0 && p.Entry > 0 && p.Stop > 0 && p.Target > 0 {
		cost := c.Estimate(p.Side, p.Qty, p.Entry, p.Target, l.SlippagePct)
		gross := math.Abs(p.Target-p.Entry) * float64(p.Qty)
		risk := math.Abs(p.Entry-p.Stop)*float64(p.Qty) + cost // the loss also pays costs
		rr := 0.0
		if risk > 0 {
			rr = (gross - cost) / risk
		}
		add(rr >= l.MinRewardRisk, ChkRR, fmt.Sprintf("reward:risk after costs is %.2f, need %.1f", rr, l.MinRewardRisk))
		add(cost > 0 && gross >= l.MinProfitToCosts*cost, ChkCosts, fmt.Sprintf("profit at target ₹%.0f is under %.0f× costs ₹%.0f", gross, l.MinProfitToCosts, cost))
	} else {
		failed = append(failed, ChkRR+": missing entry, stop, target or size")
	}
	return passed, failed
}

func join(s []string) string {
	out := ""
	for i, x := range s {
		if i > 0 {
			out += "; "
		}
		out += x
	}
	return out
}
