package intraday

import (
	"math"
	"time"

	"github.com/raghulr/voice-research-assistant/internal/stocks"
)

type Candle = stocks.Candle

// completed drops the bar still forming at `now` (a bar is complete once its
// full interval has passed).
func completed(c []Candle, minutes int, now time.Time) []Candle {
	d := time.Duration(minutes) * time.Minute
	for len(c) > 0 && c[len(c)-1].Time.Add(d).After(now) {
		c = c[:len(c)-1]
	}
	return c
}

// sessionOnly keeps only the bars of the IST day of `now`.
func sessionOnly(c []Candle, now time.Time) []Candle {
	day := now.In(IST).Format("2006-01-02")
	var out []Candle
	for _, k := range c {
		if k.Time.In(IST).Format("2006-01-02") == day {
			out = append(out, k)
		}
	}
	return out
}

// VWAP over the given session bars (typical price weighted by volume).
func VWAP(c []Candle) float64 {
	var pv, v float64
	for _, k := range c {
		tp := (k.High + k.Low + k.Close) / 3
		pv += tp * k.Volume
		v += k.Volume
	}
	if v == 0 {
		return 0
	}
	return pv / v
}

// vwapSeries is the running VWAP at each bar.
func vwapSeries(c []Candle) []float64 {
	out := make([]float64, len(c))
	var pv, v float64
	for i, k := range c {
		tp := (k.High + k.Low + k.Close) / 3
		pv += tp * k.Volume
		v += k.Volume
		if v > 0 {
			out[i] = pv / v
		} else {
			out[i] = k.Close
		}
	}
	return out
}

// ATR (simple average of true range over the last n bars).
func ATR(c []Candle, n int) float64 {
	if len(c) < 2 {
		if len(c) == 1 {
			return c[0].High - c[0].Low
		}
		return 0
	}
	start := 1
	if len(c)-1 > n {
		start = len(c) - n
	}
	var sum float64
	var cnt int
	for i := start; i < len(c); i++ {
		tr := math.Max(c[i].High-c[i].Low, math.Max(math.Abs(c[i].High-c[i-1].Close), math.Abs(c[i].Low-c[i-1].Close)))
		sum += tr
		cnt++
	}
	if cnt == 0 {
		return 0
	}
	return sum / float64(cnt)
}

// ADX (Wilder, period n). Returns ok=false when there are too few bars
// (it needs about 2n).
func ADX(c []Candle, n int) (float64, bool) {
	if len(c) < 2*n+1 {
		return 0, false
	}
	var trS, pdS, mdS float64
	var dx []float64
	for i := 1; i < len(c); i++ {
		up, dn := c[i].High-c[i-1].High, c[i-1].Low-c[i].Low
		pd, md := 0.0, 0.0
		if up > dn && up > 0 {
			pd = up
		}
		if dn > up && dn > 0 {
			md = dn
		}
		tr := math.Max(c[i].High-c[i].Low, math.Max(math.Abs(c[i].High-c[i-1].Close), math.Abs(c[i].Low-c[i-1].Close)))
		if i <= n {
			trS += tr
			pdS += pd
			mdS += md
		} else {
			trS = trS - trS/float64(n) + tr
			pdS = pdS - pdS/float64(n) + pd
			mdS = mdS - mdS/float64(n) + md
		}
		if i >= n && trS > 0 {
			pdi, mdi := 100*pdS/trS, 100*mdS/trS
			if pdi+mdi > 0 {
				dx = append(dx, 100*math.Abs(pdi-mdi)/(pdi+mdi))
			}
		}
	}
	if len(dx) < n {
		return 0, false
	}
	adx := 0.0
	for i := 0; i < n; i++ {
		adx += dx[i]
	}
	adx /= float64(n)
	for i := n; i < len(dx); i++ {
		adx = (adx*float64(n-1) + dx[i]) / float64(n)
	}
	return adx, true
}

// OpeningRange is the high/low of the first `bars` 5-minute bars (09:15–09:30
// when bars=3). ok=false until all of them have completed.
func OpeningRange(c []Candle, bars int) (hi, lo float64, ok bool) {
	if len(c) < bars {
		return 0, 0, false
	}
	hi, lo = c[0].High, c[0].Low
	for _, k := range c[:bars] {
		hi, lo = math.Max(hi, k.High), math.Min(lo, k.Low)
	}
	return hi, lo, true
}

// AvgVolume is the mean volume of the bars (zero when none).
func AvgVolume(c []Candle) float64 {
	if len(c) == 0 {
		return 0
	}
	var v float64
	for _, k := range c {
		v += k.Volume
	}
	return v / float64(len(c))
}
