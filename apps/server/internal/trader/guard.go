// Package trader is Friday's autonomous paper trader. It screens the whole NSE
// market with code, asks the AI analyst about the best candidates, and places
// paper orders within hard limits the AI cannot override. Every decision —
// including the ones it declines — is journaled with its full inputs and
// reasoning for later model training. It never touches real money and never
// changes the paper capital (only the user can reset that).
package trader

import (
	"fmt"
	"time"

	"github.com/raghulr/voice-research-assistant/internal/stocks"
)

// Limits are the rules the trader obeys.
type Limits struct {
	MaxPositions   int     `json:"max_positions"`
	MaxBuysPerDay  int     `json:"max_buys_per_day"`
	DailyLossPct   float64 `json:"daily_loss_pct"` // stop buying after losing this much in a day
	DrawdownPct    float64 `json:"drawdown_pct"`   // pause entirely below this drawdown from starting capital
	MinConfidence  float64 `json:"min_confidence"`
	MinRiskReward  float64 `json:"min_risk_reward"`
	MaxHoldDays    int     `json:"max_hold_days"` // time stop, in trading days
	Candidates     int     `json:"candidates"`    // shortlist names analysed per scan
	ShortlistSize  int     `json:"shortlist_size"`
	MinPrice       float64 `json:"min_price"`
	MinTradedValue float64 `json:"min_traded_value"` // 20-day avg ₹ traded; skips illiquid names
}

func DefaultLimits() Limits {
	return Limits{MaxPositions: 5, MaxBuysPerDay: 3, DailyLossPct: 2, DrawdownPct: 10,
		MinConfidence: 0.6, MinRiskReward: 1.5, MaxHoldDays: 15, Candidates: 8,
		ShortlistSize: 150, MinPrice: 50, MinTradedValue: 5e7}
}

// GuardState is the account snapshot the limits are checked against.
type GuardState struct {
	Paused        bool
	OpenPositions int
	BuysToday     int
	Equity        float64
	DayOpenEquity float64
	StartingCash  float64
}

// CanBuy reports whether a new position may be opened right now.
func (l Limits) CanBuy(g GuardState) (bool, string) {
	switch {
	case g.Paused:
		return false, "trader is paused"
	case g.StartingCash > 0 && g.Equity <= g.StartingCash*(1-l.DrawdownPct/100):
		return false, fmt.Sprintf("drawdown breaker: equity is %.0f%% below starting capital", l.DrawdownPct)
	case g.DayOpenEquity > 0 && g.Equity <= g.DayOpenEquity*(1-l.DailyLossPct/100):
		return false, fmt.Sprintf("daily loss stop: down %.0f%% today", l.DailyLossPct)
	case g.OpenPositions >= l.MaxPositions:
		return false, fmt.Sprintf("already holding the maximum %d positions", l.MaxPositions)
	case g.BuysToday >= l.MaxBuysPerDay:
		return false, fmt.Sprintf("daily buy limit (%d) reached", l.MaxBuysPerDay)
	}
	return true, ""
}

// Breaker reports whether the drawdown breaker has tripped.
func (l Limits) Breaker(g GuardState) bool {
	return g.StartingCash > 0 && g.Equity <= g.StartingCash*(1-l.DrawdownPct/100)
}

// Qualifies checks a gated analysis against the entry rules.
func (l Limits) Qualifies(a *stocks.Analysis) (bool, string) {
	if a == nil || a.AI == nil {
		return false, "no AI analysis available"
	}
	if a.FinalSignal != "BUY" && a.FinalSignal != "STRONG BUY" {
		return false, fmt.Sprintf("signal is %s, not a buy", a.FinalSignal)
	}
	if a.AI.Confidence < l.MinConfidence {
		return false, fmt.Sprintf("AI confidence %.0f%% below the %.0f%% minimum", a.AI.Confidence*100, l.MinConfidence*100)
	}
	if a.RiskReward < l.MinRiskReward {
		return false, fmt.Sprintf("risk/reward %.2f below the %.1f minimum", a.RiskReward, l.MinRiskReward)
	}
	if a.Technical != nil && a.AI.StopLoss >= a.Technical.Price {
		return false, "AI stop-loss is not below the current price"
	}
	return true, ""
}

// TradingDaysSince counts weekdays from a up to b (holidays ignored).
func TradingDaysSince(a, b time.Time) int {
	n := 0
	for d := a.Truncate(24 * time.Hour); d.Before(b.Truncate(24 * time.Hour)); d = d.Add(24 * time.Hour) {
		if wd := d.Weekday(); wd != time.Saturday && wd != time.Sunday {
			n++
		}
	}
	return n
}
