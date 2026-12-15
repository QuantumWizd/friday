// Package intraday is Friday's intraday paper trader. It is separate from the
// swing trader (internal/trader) and has its own paper book. Everything here
// is paper money only: no broker orders are ever placed.
//
// The hard limits live in code (guard.go), the way the operating rules say:
// a language model can misread an instruction, a coded check cannot. The AI
// only confirms or vetoes a setup that code found, and code recomputes every
// number before a paper order is filled.
package intraday

import (
	"math"
	"time"
)

// IST is the exchange's time zone.
var IST = time.FixedZone("IST", 5*3600+1800)

// Limits are the operator's risk settings (the "[SET]" values of the rules).
type Limits struct {
	RiskPerTradePct   float64 `json:"risk_per_trade_pct"` // of trading capital, entry→stop × qty
	DailyLossPct      float64 `json:"daily_loss_pct"`     // realised + open, then stop for the day
	MaxConsecLosses   int     `json:"max_consecutive_losses"`
	MaxTradesPerDay   int     `json:"max_trades_per_day"`
	MaxOpenPositions  int     `json:"max_open_positions"`
	MaxStockPct       float64 `json:"max_stock_exposure_pct"` // of capital in one stock
	MaxTotalExposure  float64 `json:"max_total_exposure"`     // × capital (1 = no leverage)
	ProfitLockPct     float64 `json:"profit_lock_pct"`        // after this, trade at half size
	DrawdownPausePct  float64 `json:"drawdown_pause_pct"`     // from equity peak → pause, operator review
	MinRewardRisk     float64 `json:"min_reward_risk"`        // after costs
	MinProfitToCosts  float64 `json:"min_profit_to_costs"`    // expected profit ≥ this × round-trip costs
	TimeStopMinutes   int     `json:"time_stop_minutes"`      // exit if +0.5R not reached
	EntryTimeoutSecs  int     `json:"entry_timeout_secs"`
	MaxDriftPct       float64 `json:"max_entry_drift_pct"`
	MinVolumeMultiple float64 `json:"min_volume_multiple"` // breakout bar volume vs average
	SlippagePct       float64 `json:"slippage_pct"`        // assumed per leg, applied to paper fills

	// Minutes since midnight IST.
	ObserveFrom   int `json:"-"` // 09:15
	EntryFrom     int `json:"-"` // 09:30
	EntryTo       int `json:"-"` // 14:45
	SquareOffAt   int `json:"-"` // 15:10
	MarketClose   int `json:"-"` // 15:30
	SummaryAt     int `json:"-"` // 15:35
	PremarketFrom int `json:"-"` // 08:45
}

func hm(h, m int) int { return h*60 + m }

// DefaultLimits are the conservative defaults from the operating rules.
func DefaultLimits() Limits {
	return Limits{
		RiskPerTradePct: 0.5, DailyLossPct: 2, MaxConsecLosses: 3, MaxTradesPerDay: 5, MaxOpenPositions: 2,
		MaxStockPct: 20, MaxTotalExposure: 1, ProfitLockPct: 3, DrawdownPausePct: 10,
		MinRewardRisk: 1.5, MinProfitToCosts: 3, TimeStopMinutes: 45, EntryTimeoutSecs: 60, MaxDriftPct: 0.1,
		MinVolumeMultiple: 1.5, SlippagePct: 0.02,
		ObserveFrom: hm(9, 15), EntryFrom: hm(9, 30), EntryTo: hm(14, 45), SquareOffAt: hm(15, 10),
		MarketClose: hm(15, 30), SummaryAt: hm(15, 35), PremarketFrom: hm(8, 45),
	}
}

// Window is which part of the session a time falls in.
type Window string

const (
	WinClosed   Window = "closed"
	WinPre      Window = "pre-market"
	WinObserve  Window = "observe"   // opening volatility: look, don't trade
	WinEntry    Window = "entry"     // new entries allowed
	WinWindDown Window = "wind-down" // manage and tighten only
	WinSquare   Window = "square-off"
)

func (l Limits) WindowAt(t time.Time) Window {
	m := t.In(IST).Hour()*60 + t.In(IST).Minute()
	switch {
	case m < l.PremarketFrom || m >= l.MarketClose:
		return WinClosed
	case m < l.ObserveFrom:
		return WinPre
	case m < l.EntryFrom:
		return WinObserve
	case m < l.EntryTo:
		return WinEntry
	case m < l.SquareOffAt:
		return WinWindDown
	default:
		return WinSquare
	}
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
