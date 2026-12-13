package stocks

import (
	"fmt"
	"math"
	"strconv"
)

// Line is an indicator series; NaN (not enough data yet) encodes as null,
// since encoding/json rejects NaN.
type Line []float64

func (l Line) MarshalJSON() ([]byte, error) {
	b := make([]byte, 0, len(l)*8+2)
	b = append(b, '[')
	for i, v := range l {
		if i > 0 {
			b = append(b, ',')
		}
		if math.IsNaN(v) || math.IsInf(v, 0) {
			b = append(b, "null"...)
		} else {
			b = strconv.AppendFloat(b, math.Round(v*100)/100, 'f', -1, 64)
		}
	}
	return append(b, ']'), nil
}

func clean(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

// Technical is the computed indicator snapshot for the latest bar, plus a
// rule-based score. The numbers are exact; the AI only interprets them.
type Technical struct {
	Price       float64  `json:"price"`
	PrevClose   float64  `json:"prev_close"`
	Change      float64  `json:"change"`
	ChangePct   float64  `json:"change_pct"`
	EMA20       float64  `json:"ema20"`
	EMA50       float64  `json:"ema50"`
	SMA200      float64  `json:"sma200"`
	RSI14       float64  `json:"rsi14"`
	MACD        float64  `json:"macd"`
	MACDSignal  float64  `json:"macd_signal"`
	MACDHist    float64  `json:"macd_hist"`
	BBUpper     float64  `json:"bb_upper"`
	BBMiddle    float64  `json:"bb_middle"`
	BBLower     float64  `json:"bb_lower"`
	ATR14       float64  `json:"atr14"`
	VolumeRatio float64  `json:"volume_ratio"` // today's volume / 20-day average
	Support     float64  `json:"support"`      // 20-day low
	Resistance  float64  `json:"resistance"`   // 20-day high
	High52W     float64  `json:"high_52w"`
	Low52W      float64  `json:"low_52w"`
	Return1M    float64  `json:"return_1m_pct"`
	Return3M    float64  `json:"return_3m_pct"`
	Trend       string   `json:"trend"` // uptrend | downtrend | sideways
	Score       int      `json:"score"` // -100 (strong sell) .. +100 (strong buy)
	Signal      string   `json:"signal"`
	Signals     []string `json:"signals"` // human-readable reasons behind the score
}

// Series holds per-bar indicator lines for the chart (NaN where undefined).
type Series struct {
	EMA20 Line `json:"ema20"`
	EMA50 Line `json:"ema50"`
	RSI   Line `json:"rsi"`
	MACD  Line `json:"macd"`
	Sig   Line `json:"macd_signal"`
	Hist  Line `json:"macd_hist"`
	BBU   Line `json:"bb_upper"`
	BBL   Line `json:"bb_lower"`
}

func closes(c []Candle) []float64 {
	out := make([]float64, len(c))
	for i, x := range c {
		out[i] = x.Close
	}
	return out
}

func sma(v []float64, n int) []float64 {
	out := nanSlice(len(v))
	sum := 0.0
	for i := range v {
		sum += v[i]
		if i >= n {
			sum -= v[i-n]
		}
		if i >= n-1 {
			out[i] = sum / float64(n)
		}
	}
	return out
}

func ema(v []float64, n int) []float64 {
	out := nanSlice(len(v))
	if len(v) < n {
		return out
	}
	k := 2.0 / float64(n+1)
	seed := 0.0
	for i := 0; i < n; i++ {
		seed += v[i]
	}
	out[n-1] = seed / float64(n)
	for i := n; i < len(v); i++ {
		out[i] = v[i]*k + out[i-1]*(1-k)
	}
	return out
}

// rsi uses Wilder's smoothing.
func rsi(v []float64, n int) []float64 {
	out := nanSlice(len(v))
	if len(v) <= n {
		return out
	}
	var gain, loss float64
	for i := 1; i <= n; i++ {
		d := v[i] - v[i-1]
		if d > 0 {
			gain += d
		} else {
			loss -= d
		}
	}
	gain /= float64(n)
	loss /= float64(n)
	out[n] = rsiVal(gain, loss)
	for i := n + 1; i < len(v); i++ {
		d := v[i] - v[i-1]
		g, l := 0.0, 0.0
		if d > 0 {
			g = d
		} else {
			l = -d
		}
		gain = (gain*float64(n-1) + g) / float64(n)
		loss = (loss*float64(n-1) + l) / float64(n)
		out[i] = rsiVal(gain, loss)
	}
	return out
}

func rsiVal(g, l float64) float64 {
	if l == 0 {
		return 100
	}
	return 100 - 100/(1+g/l)
}

func macd(v []float64) (line, signal, hist []float64) {
	e12, e26 := ema(v, 12), ema(v, 26)
	line = nanSlice(len(v))
	start := -1
	for i := range v {
		if !math.IsNaN(e12[i]) && !math.IsNaN(e26[i]) {
			line[i] = e12[i] - e26[i]
			if start < 0 {
				start = i
			}
		}
	}
	signal, hist = nanSlice(len(v)), nanSlice(len(v))
	if start < 0 {
		return
	}
	sig := ema(line[start:], 9)
	for i := range sig {
		signal[start+i] = sig[i]
		if !math.IsNaN(sig[i]) {
			hist[start+i] = line[start+i] - sig[i]
		}
	}
	return
}

func bollinger(v []float64, n int, k float64) (upper, mid, lower []float64) {
	mid = sma(v, n)
	upper, lower = nanSlice(len(v)), nanSlice(len(v))
	for i := n - 1; i < len(v); i++ {
		var ss float64
		for j := i - n + 1; j <= i; j++ {
			d := v[j] - mid[i]
			ss += d * d
		}
		sd := math.Sqrt(ss / float64(n))
		upper[i], lower[i] = mid[i]+k*sd, mid[i]-k*sd
	}
	return
}

func atr(c []Candle, n int) float64 {
	if len(c) <= n {
		return math.NaN()
	}
	tr := make([]float64, len(c))
	for i := 1; i < len(c); i++ {
		tr[i] = math.Max(c[i].High-c[i].Low, math.Max(math.Abs(c[i].High-c[i-1].Close), math.Abs(c[i].Low-c[i-1].Close)))
	}
	a := 0.0
	for i := 1; i <= n; i++ {
		a += tr[i]
	}
	a /= float64(n)
	for i := n + 1; i < len(c); i++ {
		a = (a*float64(n-1) + tr[i]) / float64(n)
	}
	return a
}

func nanSlice(n int) []float64 {
	s := make([]float64, n)
	for i := range s {
		s[i] = math.NaN()
	}
	return s
}

func last(v []float64) float64 {
	if len(v) == 0 {
		return math.NaN()
	}
	return v[len(v)-1]
}

func pctReturn(v []float64, bars int) float64 {
	if len(v) <= bars || v[len(v)-1-bars] == 0 {
		return math.NaN()
	}
	return (v[len(v)-1]/v[len(v)-1-bars] - 1) * 100
}

// ComputeSeries returns indicator lines aligned with the candles.
func ComputeSeries(c []Candle) Series {
	v := closes(c)
	m, s, h := macd(v)
	bu, _, bl := bollinger(v, 20, 2)
	return Series{EMA20: ema(v, 20), EMA50: ema(v, 50), RSI: rsi(v, 14), MACD: m, Sig: s, Hist: h, BBU: bu, BBL: bl}
}

// Analyze computes the latest indicator values and a rule-based score.
func Analyze(c []Candle) (*Technical, error) {
	if len(c) < 30 {
		return nil, fmt.Errorf("need at least 30 daily candles, got %d", len(c))
	}
	v := closes(c)
	n := len(c)
	t := &Technical{Price: v[n-1], PrevClose: v[n-2]}
	t.Change = t.Price - t.PrevClose
	if t.PrevClose != 0 {
		t.ChangePct = t.Change / t.PrevClose * 100
	}
	t.EMA20, t.EMA50, t.SMA200 = last(ema(v, 20)), last(ema(v, 50)), last(sma(v, 200))
	rs := rsi(v, 14)
	t.RSI14 = last(rs)
	m, s, h := macd(v)
	t.MACD, t.MACDSignal, t.MACDHist = last(m), last(s), last(h)
	bu, bm, bl := bollinger(v, 20, 2)
	t.BBUpper, t.BBMiddle, t.BBLower = last(bu), last(bm), last(bl)
	t.ATR14 = atr(c, 14)

	var vsum float64
	look := 20
	if n-1 < look {
		look = n - 1
	}
	for i := n - 1 - look; i < n-1; i++ {
		vsum += c[i].Volume
	}
	if vsum > 0 {
		t.VolumeRatio = c[n-1].Volume / (vsum / float64(look))
	}

	t.Support, t.Resistance = c[n-1].Low, c[n-1].High
	for i := n - 20; i < n; i++ {
		if i < 0 {
			continue
		}
		t.Support = math.Min(t.Support, c[i].Low)
		t.Resistance = math.Max(t.Resistance, c[i].High)
	}
	t.High52W, t.Low52W = c[n-1].High, c[n-1].Low
	for i := n - 252; i < n; i++ {
		if i < 0 {
			continue
		}
		t.High52W = math.Max(t.High52W, c[i].High)
		t.Low52W = math.Min(t.Low52W, c[i].Low)
	}
	t.Return1M, t.Return3M = pctReturn(v, 21), pctReturn(v, 63)

	score := 0
	add := func(pts int, msg string) {
		score += pts
		t.Signals = append(t.Signals, fmt.Sprintf("%+d  %s", pts, msg))
	}

	// Trend
	switch {
	case t.Price > t.EMA20 && t.EMA20 > t.EMA50:
		t.Trend = "uptrend"
		add(20, "Price above 20 EMA, 20 EMA above 50 EMA (uptrend)")
	case t.Price < t.EMA20 && t.EMA20 < t.EMA50:
		t.Trend = "downtrend"
		add(-20, "Price below 20 EMA, 20 EMA below 50 EMA (downtrend)")
	default:
		t.Trend = "sideways"
		add(0, "EMAs mixed — no clear trend")
	}
	if !math.IsNaN(t.SMA200) {
		if t.Price > t.SMA200 {
			add(10, "Above 200-day average (long-term bullish)")
		} else {
			add(-10, "Below 200-day average (long-term bearish)")
		}
	}

	// Momentum
	switch {
	case t.RSI14 >= 75:
		add(-15, fmt.Sprintf("RSI %.0f — overbought, pullback risk", t.RSI14))
	case t.RSI14 >= 55:
		add(10, fmt.Sprintf("RSI %.0f — bullish momentum", t.RSI14))
	case t.RSI14 <= 25:
		add(10, fmt.Sprintf("RSI %.0f — deeply oversold, bounce possible", t.RSI14))
	case t.RSI14 <= 45:
		add(-10, fmt.Sprintf("RSI %.0f — weak momentum", t.RSI14))
	default:
		add(0, fmt.Sprintf("RSI %.0f — neutral", t.RSI14))
	}
	if !math.IsNaN(t.MACDHist) {
		prevHist := h[n-2]
		switch {
		case t.MACDHist > 0 && (math.IsNaN(prevHist) || prevHist <= 0):
			add(20, "MACD just crossed above signal (bullish crossover)")
		case t.MACDHist < 0 && (math.IsNaN(prevHist) || prevHist >= 0):
			add(-20, "MACD just crossed below signal (bearish crossover)")
		case t.MACDHist > 0:
			add(10, "MACD above signal")
		default:
			add(-10, "MACD below signal")
		}
	}

	// Bollinger position
	if !math.IsNaN(t.BBUpper) {
		switch {
		case t.Price > t.BBUpper:
			add(-5, "Closed above upper Bollinger band (stretched)")
		case t.Price < t.BBLower:
			add(5, "Closed below lower Bollinger band (stretched down)")
		}
	}

	// Volume confirmation
	if t.VolumeRatio >= 1.5 {
		if t.Change >= 0 {
			add(10, fmt.Sprintf("Volume %.1f× average on an up day (buying interest)", t.VolumeRatio))
		} else {
			add(-10, fmt.Sprintf("Volume %.1f× average on a down day (selling pressure)", t.VolumeRatio))
		}
	}

	// Near 52-week extremes
	if t.High52W > 0 && t.Price >= t.High52W*0.98 {
		add(5, "Trading near 52-week high")
	}
	if t.Low52W > 0 && t.Price <= t.Low52W*1.02 {
		add(-5, "Trading near 52-week low")
	}

	if score > 100 {
		score = 100
	}
	if score < -100 {
		score = -100
	}
	t.Score = score
	t.Signal = SignalFor(score)
	for _, f := range []*float64{&t.Price, &t.PrevClose, &t.Change, &t.ChangePct, &t.EMA20, &t.EMA50, &t.SMA200,
		&t.RSI14, &t.MACD, &t.MACDSignal, &t.MACDHist, &t.BBUpper, &t.BBMiddle, &t.BBLower, &t.ATR14,
		&t.VolumeRatio, &t.Support, &t.Resistance, &t.High52W, &t.Low52W, &t.Return1M, &t.Return3M} {
		*f = clean(*f)
	}
	return t, nil
}

// SignalFor maps a -100..100 score to a label.
func SignalFor(score int) string {
	switch {
	case score >= 50:
		return "STRONG BUY"
	case score >= 20:
		return "BUY"
	case score <= -50:
		return "STRONG SELL"
	case score <= -20:
		return "SELL"
	}
	return "HOLD"
}
