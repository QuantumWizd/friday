package intraday

import (
	"fmt"
	"math"
	"time"
)

// SetupORB is the one setup implemented: opening-range breakout.
const SetupORB = "opening_range_breakout"

// Setup is a candidate entry found by code.
type Setup struct {
	Symbol    string    `json:"symbol"`
	Name      string    `json:"name,omitempty"`
	Setup     string    `json:"setup"`
	Side      string    `json:"side"`
	Entry     float64   `json:"entry"`
	Stop      float64   `json:"stop_loss"`
	Target    float64   `json:"target"`
	ORHigh    float64   `json:"or_high"`
	ORLow     float64   `json:"or_low"`
	VWAP      float64   `json:"vwap"`
	ATR       float64   `json:"atr5"`
	VolMult   float64   `json:"volume_multiple"`
	BarTime   time.Time `json:"bar_time"`
	Confirmed []string  `json:"confirmations"`
}

// FindORB looks for a fresh breakout on the latest completed 5-minute bar.
//   - long: the bar closes above the opening-range high (the bar before did not),
//     above VWAP, on volume ≥ minVol× the day's earlier average, with the index
//     above its VWAP. Short is the mirror image.
//   - stop: the closer of the opposite end of the range and 1.5 ATR; target 1.8R.
//   - no chasing: the breakout may not already be more than 0.75 ATR past the level.
//
// `bars` are the symbol's completed session bars; indexDir is "up"/"down"/"flat".
func FindORB(sym string, bars []Candle, indexDir string, minVol float64) (*Setup, string) {
	if len(bars) < 5 {
		return nil, "not enough bars"
	}
	hi, lo, ok := OpeningRange(bars, 3)
	if !ok {
		return nil, "opening range not complete"
	}
	n := len(bars)
	last, prev := bars[n-1], bars[n-2]
	atr := ATR(bars, 14)
	if atr <= 0 {
		return nil, "no ATR"
	}
	vw := VWAP(bars)
	avgV := AvgVolume(bars[:n-1])
	volMult := 0.0
	if avgV > 0 {
		volMult = last.Volume / avgV
	}
	var side string
	switch {
	case last.Close > hi && prev.Close <= hi:
		side = SideLong
	case last.Close < lo && prev.Close >= lo:
		side = SideShort
	default:
		return nil, "no fresh breakout of the opening range"
	}
	long := side == SideLong
	level := hi
	if !long {
		level = lo
	}
	if math.Abs(last.Close-level) > 0.75*atr {
		return nil, "breakout already extended (would be chasing)"
	}
	var conf []string
	if long && last.Close <= vw || !long && last.Close >= vw {
		return nil, "price is on the wrong side of VWAP"
	}
	conf = append(conf, "VWAP aligned")
	if volMult < minVol {
		return nil, fmt.Sprintf("breakout volume is only %.1f× average (need %.1f×)", volMult, minVol)
	}
	conf = append(conf, fmt.Sprintf("volume %.1f× average", volMult))
	if long && indexDir != "up" || !long && indexDir != "down" {
		return nil, "the index is not moving the same way"
	}
	conf = append(conf, "index aligned")

	entry := last.Close
	var stop float64
	if long {
		stop = math.Max(lo, entry-1.5*atr)
	} else {
		stop = math.Min(hi, entry+1.5*atr)
	}
	risk := math.Abs(entry - stop)
	if risk < 0.3*atr {
		return nil, "stop would be too tight to be meaningful"
	}
	target := entry + 1.8*risk
	if !long {
		target = entry - 1.8*risk
	}
	return &Setup{Symbol: sym, Setup: SetupORB, Side: side, Entry: round2(entry), Stop: round2(stop), Target: round2(target),
		ORHigh: round2(hi), ORLow: round2(lo), VWAP: round2(vw), ATR: round2(atr), VolMult: round2(volMult), BarTime: last.Time, Confirmed: conf}, ""
}
