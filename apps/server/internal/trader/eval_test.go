package trader

import (
	"math"
	"math/rand"
	"testing"
	"time"

	"github.com/raghulr/voice-research-assistant/internal/stocks"
)

// synth builds a noisy, deterministic series with a mild drift so RSI stays sane.
func synth(n int, drift float64) []stocks.Candle {
	r := rand.New(rand.NewSource(7))
	out := make([]stocks.Candle, n)
	t0 := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	px := 100.0
	for i := range out {
		open := px * (1 + r.NormFloat64()*0.004)
		px = open * (1 + drift + r.NormFloat64()*0.015)
		hi, lo := math.Max(open, px)*1.006, math.Min(open, px)*0.994
		out[i] = stocks.Candle{Time: t0.AddDate(0, 0, i), Open: open, High: hi, Low: lo, Close: px, Volume: 1e6}
	}
	return out
}

func testParams() BTParams { p := DefaultBTParams(); p.EntryScore = 10; return p }

func TestBacktestTradesObeyTheRules(t *testing.T) {
	c := synth(300, 0.004)
	p := testParams()
	trades := Backtest("X", c, p)
	if len(trades) == 0 {
		t.Fatal("a steady uptrend should produce trades")
	}
	for _, tr := range trades {
		if tr.Entry.Before(c[60].Time) {
			t.Errorf("entered during warm-up: %v", tr.Entry)
		}
		if tr.Days > p.MaxHoldDays {
			t.Errorf("held %d days, limit %d", tr.Days, p.MaxHoldDays)
		}
		if !tr.Exit.After(tr.Entry) && tr.Days != 0 {
			t.Errorf("exit before entry: %+v", tr)
		}
	}
	for i := 1; i < len(trades); i++ {
		if trades[i].Entry.Before(trades[i-1].Exit) {
			t.Errorf("overlapping trades: %+v / %+v", trades[i-1], trades[i])
		}
	}
}

// Trades that finish before a cut-off must not change when later data is
// removed — i.e. nothing in the future influences earlier decisions.
func TestBacktestHasNoLookAhead(t *testing.T) {
	c := synth(300, 0.004)
	full := Backtest("X", c, testParams())
	cut := 200
	part := Backtest("X", c[:cut], testParams())
	if len(part) == 0 {
		t.Fatal("expected some trades in the first 200 days")
	}
	for i, tr := range part {
		if i >= len(full) || full[i] != tr {
			t.Fatalf("trade %d differs when future data is removed:\n full=%+v\n part=%+v", i, full[min(i, len(full)-1)], tr)
		}
	}
}

func TestBacktestStopBeatsTargetOnSameDay(t *testing.T) {
	c := synth(200, 0.004)
	// find a first trade, then widen the following day so it touches both stop and target
	p := testParams()
	base := Backtest("X", c, p)
	if len(base) == 0 {
		t.Skip("no trade to perturb")
	}
	var idx int
	for i, k := range c {
		if k.Time.Equal(base[0].Entry) {
			idx = i
		}
	}
	c[idx].High, c[idx].Low = c[idx].Open*1.5, c[idx].Open*0.5
	got := Backtest("X", c, p)
	if got[0].Reason != "stop-loss" {
		t.Fatalf("when both levels are touched the stop must win, got %q", got[0].Reason)
	}
}

func TestWindowReturnAndSummarize(t *testing.T) {
	b := synth(50, 0.01)
	r, ok := windowReturn(b, b[10].Time, b[30].Time)
	if !ok || math.Abs(r-(b[30].Close/b[10].Close-1)*100) > 1e-6 {
		t.Fatalf("windowReturn %v %v", r, ok)
	}
	if _, ok := windowReturn(nil, time.Now(), time.Now()); ok {
		t.Fatal("empty benchmark must report not-ok")
	}
	s := Summarize([]BTTrade{{ReturnPct: 4, AlphaPct: 1, Days: 3}, {ReturnPct: -2, AlphaPct: -1, Days: 5}, {ReturnPct: 6, AlphaPct: 3, Days: 4}})
	if s.Trades != 3 || s.Wins != 2 || s.WinRate != 66.67 || s.AvgReturnPct != 2.67 || s.ProfitFactor != 5 || s.AvgDays != 4 {
		t.Fatalf("summary: %+v", s)
	}
	if Summarize(nil).Trades != 0 {
		t.Fatal("empty summary")
	}
}

func TestVerdictIsHonestWithFewTrades(t *testing.T) {
	v, cav := verdict(&Scoreboard{AI: Summary{Trades: 5, AvgAlphaPct: 9}})
	if v == "" || len(cav) < 3 {
		t.Fatalf("verdict %q caveats %v", v, cav)
	}
	if got, _ := verdict(&Scoreboard{AI: Summary{Trades: 40, AvgAlphaPct: 2}, Baseline: Summary{AvgAlphaPct: 0.5}}); got != "The AI trader is beating both the Nifty ETF and the technical-only rule so far." {
		t.Fatalf("got %q", got)
	}
	if got, _ := verdict(&Scoreboard{AI: Summary{Trades: 40, AvgAlphaPct: -1}}); got != "The AI trader is not beating simply holding the Nifty ETF so far." {
		t.Fatalf("got %q", got)
	}
}
