package intraday

import (
	"fmt"
	"math"
	"sort"
)

// MinTradesToJudge is the sample size below which no verdict is given.
const MinTradesToJudge = 30

// ReviewAfterTrades is when a non-positive net expectancy triggers an owner review.
const ReviewAfterTrades = 50

// minSharpeDays is how many trading days of returns Sharpe needs before it is shown.
const minSharpeDays = 20

// Metrics are the numbers Phase 2 asks for. Ratios that are undefined (no
// losing trade, too few days, ...) are nil and must be shown as unavailable.
// They are computed the same way for the live paper book, the shadow
// rules-only portfolio and the backtester.
type Metrics struct {
	ClosedTrades     int      `json:"closed_trades"`
	Wins             int      `json:"wins"`
	Losses           int      `json:"losses"`
	NetPnL           float64  `json:"net_pnl"`
	Costs            float64  `json:"costs"`
	Slippage         float64  `json:"slippage"`
	WinRatePct       *float64 `json:"win_rate_pct"`
	AvgWin           *float64 `json:"avg_win"`
	AvgLoss          *float64 `json:"avg_loss"` // negative number
	ProfitFactor     *float64 `json:"profit_factor"`
	NetExpectancy    *float64 `json:"net_expectancy"` // total net P&L after costs ÷ closed trades
	AvgR             *float64 `json:"avg_r"`
	MaxDrawdown      float64  `json:"max_drawdown"`     // ₹, on closed-trade equity
	MaxDrawdownPct   float64  `json:"max_drawdown_pct"` // of the peak equity
	Sharpe           *float64 `json:"sharpe"`
	SharpeNote       string   `json:"sharpe_note"`
	TooFew           bool     `json:"too_few_trades"`
	SampleNote       string   `json:"sample_note"`
	Unavailable      []string `json:"unavailable,omitempty"`
	StartingCapital  float64  `json:"starting_capital"`
	TradingDays      int      `json:"trading_days"`
	WindowFrom       string   `json:"window_from,omitempty"`
	WindowTo         string   `json:"window_to,omitempty"`
	ReviewNeeded     bool     `json:"review_needed"` // ≥50 trades and net expectancy ≤ 0
	ReviewNote       string   `json:"review_note,omitempty"`
	ExpectancyLast50 *float64 `json:"expectancy_last_50"`
}

func ptr(v float64) *float64 { v = round2(v); return &v }

// ComputeMetrics summarises closing trades (oldest first) for an account that
// started with startCap.
func ComputeMetrics(closed []Trade, startCap float64) Metrics {
	m := Metrics{ClosedTrades: len(closed), StartingCapital: startCap}
	var win, loss, sumR float64
	days := map[string]float64{}
	var dayOrder []string
	for _, c := range closed {
		m.NetPnL += c.Net
		m.Costs += c.Costs
		m.Slippage += c.Slippage
		sumR += c.R
		if c.Net > 0 {
			m.Wins++
			win += c.Net
		} else {
			m.Losses++
			loss += c.Net
		}
		d := c.Time.In(IST).Format("2006-01-02")
		if _, ok := days[d]; !ok {
			dayOrder = append(dayOrder, d)
		}
		days[d] += c.Net
	}
	m.NetPnL, m.Costs, m.Slippage = round2(m.NetPnL), round2(m.Costs), round2(m.Slippage)
	m.TradingDays = len(dayOrder)
	if len(dayOrder) > 0 {
		sort.Strings(dayOrder)
		m.WindowFrom, m.WindowTo = dayOrder[0], dayOrder[len(dayOrder)-1]
	}
	n := float64(len(closed))
	if len(closed) > 0 {
		m.WinRatePct = ptr(float64(m.Wins) / n * 100)
		m.NetExpectancy = ptr(m.NetPnL / n)
		m.AvgR = ptr(sumR / n)
	} else {
		m.Unavailable = append(m.Unavailable, "win rate, expectancy and average R need at least one closed trade")
	}
	if m.Wins > 0 {
		m.AvgWin = ptr(win / float64(m.Wins))
	}
	if m.Losses > 0 {
		m.AvgLoss = ptr(loss / float64(m.Losses))
	}
	switch {
	case loss < 0:
		m.ProfitFactor = ptr(win / -loss)
	case len(closed) > 0:
		m.Unavailable = append(m.Unavailable, "profit factor is undefined until there is a losing trade")
	}

	// Drawdown on closed-trade equity, starting from the starting capital.
	eq, peak := startCap, startCap
	for _, c := range closed {
		eq += c.Net
		if eq > peak {
			peak = eq
		}
		if dd := peak - eq; dd > m.MaxDrawdown {
			m.MaxDrawdown = dd
			if peak > 0 {
				m.MaxDrawdownPct = dd / peak * 100
			}
		}
	}
	m.MaxDrawdown, m.MaxDrawdownPct = round2(m.MaxDrawdown), round2(m.MaxDrawdownPct)

	// Sharpe: daily net P&L over the day's starting equity, annualised with √252.
	// Shown only with enough trading days (days with no trade are not counted,
	// which flatters the result: the note says so).
	if len(dayOrder) >= minSharpeDays {
		var rets []float64
		e := startCap
		for _, d := range dayOrder {
			if e > 0 {
				rets = append(rets, days[d]/e)
			}
			e += days[d]
		}
		mean, sd := meanStd(rets)
		if sd > 0 {
			m.Sharpe = ptr(mean / sd * math.Sqrt(252))
			m.SharpeNote = fmt.Sprintf("daily returns on %d trading days with trades (%s to %s), risk-free rate 0, annualised ×√252; days without trades are excluded", len(rets), m.WindowFrom, m.WindowTo)
		}
	}
	if m.Sharpe == nil {
		m.SharpeNote = fmt.Sprintf("unavailable: needs at least %d trading days with trades (have %d)", minSharpeDays, len(dayOrder))
	}

	last := closed
	if len(last) > ReviewAfterTrades {
		last = last[len(last)-ReviewAfterTrades:]
	}
	if len(last) > 0 {
		var s float64
		for _, c := range last {
			s += c.Net
		}
		m.ExpectancyLast50 = ptr(s / float64(len(last)))
	}
	m.TooFew = len(closed) < MinTradesToJudge
	if m.TooFew {
		m.SampleNote = fmt.Sprintf("Only %d closed trades: too few trades to judge. Aim for %d or more before drawing conclusions.", len(closed), ReviewAfterTrades)
	} else {
		m.SampleNote = fmt.Sprintf("%d closed trades over %d trading days.", len(closed), m.TradingDays)
	}
	if len(closed) >= ReviewAfterTrades && m.NetExpectancy != nil && *m.NetExpectancy <= 0 {
		m.ReviewNeeded = true
		m.ReviewNote = fmt.Sprintf("Net expectancy after costs is ₹%.2f per trade over %d closed trades (zero or negative). Review the strategy and consider pausing; nothing is paused until you confirm.", *m.NetExpectancy, len(closed))
	}
	return m
}

func meanStd(v []float64) (mean, sd float64) {
	if len(v) < 2 {
		return 0, 0
	}
	for _, x := range v {
		mean += x
	}
	mean /= float64(len(v))
	for _, x := range v {
		sd += (x - mean) * (x - mean)
	}
	return mean, math.Sqrt(sd / float64(len(v)-1))
}
