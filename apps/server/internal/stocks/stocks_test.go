package stocks

import (
	"encoding/json"
	"math"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func synth(n int, drift float64) []Candle {
	r := rand.New(rand.NewSource(1))
	p := 1000.0
	out := make([]Candle, n)
	t0 := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range out {
		o := p
		p = p * (1 + drift + r.NormFloat64()*0.012)
		out[i] = Candle{Time: t0.AddDate(0, 0, i), Open: o, High: math.Max(o, p) * 1.005, Low: math.Min(o, p) * 0.995, Close: p, Volume: 1e6 + r.Float64()*5e5}
	}
	return out
}

func TestRSIMonotonic(t *testing.T) {
	v := make([]float64, 40)
	for i := range v {
		v[i] = float64(i + 1)
	}
	if got := last(rsi(v, 14)); got != 100 {
		t.Fatalf("rsi of rising series = %v", got)
	}
}

func TestAnalyzeUpAndDown(t *testing.T) {
	up, err := Analyze(synth(300, 0.004))
	if err != nil {
		t.Fatal(err)
	}
	down, _ := Analyze(synth(300, -0.004))
	t.Logf("up: score=%d %s trend=%s rsi=%.1f", up.Score, up.Signal, up.Trend, up.RSI14)
	t.Logf("down: score=%d %s trend=%s rsi=%.1f", down.Score, down.Signal, down.Trend, down.RSI14)
	if up.Score <= down.Score {
		t.Fatalf("uptrend score %d should beat downtrend %d", up.Score, down.Score)
	}
	// short history: SMA200 NaN must still encode
	short, _ := Analyze(synth(60, 0))
	if _, err := json.Marshal(short); err != nil {
		t.Fatal(err)
	}
	if _, err := json.Marshal(ComputeSeries(synth(60, 0))); err != nil {
		t.Fatal(err)
	}
}

func TestUpstoxParse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":"success","data":{"candles":[["2026-10-23T00:00:00+05:30",10,12,9,11,1000,0],["2026-10-22T00:00:00+05:30",9,10,8,10,900,0]]}}`))
	}))
	defer srv.Close()
	u := NewUpstox("")
	c, err := u.fetchURL(t.Context(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(c) != 2 || c[0].Close != 10 || c[1].Close != 11 {
		t.Fatalf("bad parse %+v", c)
	}
	if res := u.Search("rel", 5); len(res) == 0 || !strings.HasPrefix(res[0].Symbol, "REL") {
		t.Fatalf("search: %+v", res)
	}
}

func TestGate(t *testing.T) {
	s := &Service{Analyst: NewAnalyst("", "m")}
	tech, _ := Analyze(synth(300, 0.004))
	a := &Analysis{Technical: tech, AI: &AIView{Verdict: "BUY", NewsScore: 0.5, Confidence: 0.4, Entry: 100, StopLoss: 95, Target: 103}}
	s.gate(a)
	t.Logf("combined=%d final=%s rr=%.2f notes=%v", a.CombinedScore, a.FinalSignal, a.RiskReward, a.GateNotes)
	if a.FinalSignal != "HOLD" {
		t.Fatal("low confidence + bad R:R must HOLD")
	}
}
