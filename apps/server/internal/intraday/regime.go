package intraday

import (
	"fmt"
	"math"
	"time"
)

const (
	RegimeTrending    = "trending"
	RegimeRange       = "range_bound"
	RegimeHighVol     = "high_volatility"
	RegimeEventDriven = "event_driven"
	RegimeUnclear     = "unclear"
)

// RegimeReading is the market's classified state, from the Nifty proxy.
type RegimeReading struct {
	Regime    string    `json:"regime"`
	Direction string    `json:"direction"` // up | down | flat (side of VWAP)
	Why       string    `json:"why"`
	VWAP      float64   `json:"vwap"`
	Price     float64   `json:"price"`
	ADX       float64   `json:"adx,omitempty"`
	At        time.Time `json:"at"`
}

// ClassifyRegime reads the index's completed 5-minute bars for the day.
// prevClose is yesterday's close (0 = unknown). eventSoon marks a scheduled
// announcement in the next 30 minutes.
func ClassifyRegime(bars []Candle, prevClose float64, eventSoon bool, now time.Time) RegimeReading {
	r := RegimeReading{Regime: RegimeUnclear, Direction: "flat", At: now}
	if len(bars) < 3 {
		r.Why = "not enough bars yet"
		return r
	}
	vs := vwapSeries(bars)
	last := bars[len(bars)-1]
	r.VWAP, r.Price = round2(vs[len(vs)-1]), last.Close
	switch {
	case last.Close > vs[len(vs)-1]:
		r.Direction = "up"
	case last.Close < vs[len(vs)-1]:
		r.Direction = "down"
	}
	// one-sided check over the last 6 bars, and VWAP crossings over the last 12
	n := len(bars)
	from := n - 12
	if from < 1 {
		from = 1
	}
	cross := 0
	for i := from; i < n; i++ {
		a, b := bars[i-1].Close-vs[i-1], bars[i].Close-vs[i]
		if a*b < 0 {
			cross++
		}
	}
	side := 0
	oneSided := n >= 6
	for i := n - 6; i < n && i >= 0; i++ {
		s := 1
		if bars[i].Close < vs[i] {
			s = -1
		}
		if side == 0 {
			side = s
		} else if s != side {
			oneSided = false
		}
	}
	adx, hasADX := ADX(bars, 14)
	r.ADX = round2(adx)

	dayHi, dayLo := bars[0].High, bars[0].Low
	for _, k := range bars {
		dayHi, dayLo = math.Max(dayHi, k.High), math.Min(dayLo, k.Low)
	}
	gap := 0.0
	if prevClose > 0 {
		gap = (bars[0].Open/prevClose - 1) * 100
	}
	rangePct := 0.0
	if prevClose > 0 {
		rangePct = (dayHi - dayLo) / prevClose * 100
	}
	switch {
	case eventSoon:
		r.Regime, r.Why = RegimeEventDriven, "a scheduled announcement is due within 30 minutes"
	case math.Abs(gap) > 1 || rangePct > 2.5:
		r.Regime, r.Why = RegimeHighVol, fmt.Sprintf("gap %.1f%%, day range %.1f%% of previous close", gap, rangePct)
	case hasADX && adx < 20, cross >= 3:
		r.Regime, r.Why = RegimeRange, fmt.Sprintf("price crossed VWAP %d times in the last 12 bars (ADX %.0f)", cross, adx)
	case hasADX && adx > 25 && oneSided, !hasADX && oneSided && cross <= 1 && r.Direction != "flat":
		r.Regime, r.Why = RegimeTrending, fmt.Sprintf("%s of VWAP for the last 6 bars, %d crossings", map[string]string{"up": "above", "down": "below"}[r.Direction], cross)
	default:
		r.Why = "signals are mixed"
	}
	return r
}
