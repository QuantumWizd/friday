package intraday

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"
)

// ── a small, fully hand-written market ──────────────────────────────────
// Symbol ABC (long fixture). Every session has 75 five-minute bars. The first
// six bars (09:15–09:40) form a 100–101 opening range; bar 7 (09:50) closes
// at 101.3 on 3× volume: a fresh breakout. What bars 8+ do is the scenario.

const (
	scNone = "none" // no breakout at all
	scWin  = "win"  // target hit on bar 9
	scLoss = "loss" // stop hit on bar 8
	scBoth = "both" // bar 8 touches stop AND target
	scGap  = "gap"  // bar 9 gaps down through the stop
	scHold = "hold" // never stops, never reaches target: squared off at 15:10
)

func fixtureDays() []string {
	return []string{"2026-11-30", "2026-12-01", "2026-12-02", "2026-12-03", "2026-12-04", // history only
		"2026-12-07", "2026-12-08", "2026-12-09", "2026-12-10", "2026-12-11", "2026-12-14"}
}

func bar5(day string, i int, o, h, l, c, v float64) Candle {
	return Candle{Time: dayTime(day, 9, 15).Add(time.Duration(i) * 5 * time.Minute), Open: o, High: h, Low: l, Close: c, Volume: v}
}

func symBars(day, scenario string) []Candle {
	const vol = 150000
	var out []Candle
	for i := 0; i < 75; i++ {
		var o, h, l, c, v float64
		switch {
		case scenario == scNone:
			o, h, l, c, v = 100.4, 101.2, 99.8, 100.5, vol // wide enough for the daily ATR filter, no breakout
		case i < 6:
			o, h, l, c, v = 100.4, 101, 100, 100.5, vol
		case i == 6:
			o, h, l, c, v = 100.6, 100.9, 100.4, 100.8, vol
		case i == 7:
			o, h, l, c, v = 100.9, 101.4, 100.8, 101.3, 3*vol
		case i == 8:
			switch scenario {
			case scWin:
				o, h, l, c, v = 101.3, 102, 101.2, 101.9, vol
			case scLoss:
				o, h, l, c, v = 101.3, 101.5, 99.9, 100, vol
			case scBoth:
				o, h, l, c, v = 101.3, 104, 99.9, 101, vol
			case scGap:
				o, h, l, c, v = 101.3, 101.6, 101.2, 101.5, vol
			case scHold:
				o, h, l, c, v = 101.3, 102, 101.5, 101.8, vol
			}
		case i == 9:
			switch scenario {
			case scWin:
				o, h, l, c, v = 101.9, 103.8, 101.8, 103.5, vol
			case scGap:
				o, h, l, c, v = 99, 99.2, 98.8, 99, vol
			default:
				o, h, l, c, v = 101.8, 101.9, 101.6, 101.8, vol
			}
		default:
			switch scenario {
			case scHold:
				o, h, l, c, v = 101.8, 101.9, 101.6, 101.8, vol
			case scWin:
				o, h, l, c, v = 103.5, 103.6, 103.4, 103.5, vol
			default:
				o, h, l, c, v = 100.5, 100.8, 100.2, 100.5, vol
			}
		}
		out = append(out, bar5(day, i, o, h, l, c, v))
	}
	return out
}

func indexBars(day string, start float64) []Candle {
	var out []Candle
	for i := 0; i < 75; i++ {
		p := start + float64(i)*0.2
		out = append(out, bar5(day, i, p, p+0.15, p-0.05, p+0.12, 1000))
	}
	return out
}

func fixture(scen map[string]string) BTData {
	d := BTData{}
	start := 1000.0
	for _, day := range fixtureDays() {
		sc := scen[day]
		if sc == "" {
			sc = scNone
		}
		d["ABC"] = append(d["ABC"], symBars(day, sc)...)
		ib := indexBars(day, start)
		d[IndexSymbol] = append(d[IndexSymbol], ib...)
		start = ib[len(ib)-1].Close
	}
	return d
}

func btParams() BTParams {
	p := DefaultBTParams()
	p.From, p.To = "2026-11-30", "2026-12-14"
	p.CodeVersion = "test"
	return p
}

func scenarioMap() map[string]string {
	return map[string]string{"2026-12-07": scWin, "2026-12-08": scLoss, "2026-12-09": scBoth, "2026-12-10": scGap, "2026-12-11": scHold, "2026-12-14": scNone}
}

func mirror(d BTData) BTData {
	out := BTData{}
	for sym, bars := range d {
		for _, b := range bars {
			c := 200.0
			if sym == IndexSymbol { // mirror the index around 2000 so it falls through the day
				c = 2000
			}
			out[sym] = append(out[sym], Candle{Time: b.Time, Open: c - b.Open, High: c - b.Low, Low: c - b.High, Close: c - b.Close, Volume: b.Volume})
		}
	}
	return out
}

func runOrFail(t *testing.T, d BTData, p BTParams) *BTResult {
	t.Helper()
	r, err := RunBacktest(d, p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func ledgerOn(r *BTResult, day string) []BTTrade {
	var out []BTTrade
	for _, tr := range r.Ledger {
		if dayOf(tr.ExitedAt) == day {
			out = append(out, tr)
		}
	}
	return out
}

func TestBacktestFixtureScenarios(t *testing.T) {
	r := runOrFail(t, fixture(scenarioMap()), btParams())
	if len(r.Ledger) != 5 {
		t.Fatalf("want 5 trades (win, loss, both, gap, hold), got %d: %s", len(r.Ledger), r.Summary())
	}
	win := ledgerOn(r, "2026-12-07")[0]
	if win.ExitReason != "target" || win.Net <= 0 || win.Side != SideLong {
		t.Fatalf("win day: %+v", win)
	}
	if !win.EnteredAt.Equal(dayTime("2026-12-07", 9, 55)) || !win.SignalBar.Equal(dayTime("2026-12-07", 9, 50)) {
		t.Fatalf("signal bar 09:50 must fill at the OPEN of the next bar 09:55: signal %v entered %v", win.SignalBar, win.EnteredAt)
	}
	if loss := ledgerOn(r, "2026-12-08")[0]; loss.ExitReason != "stop-loss" || loss.Net >= 0 {
		t.Fatalf("loss day: %+v", loss)
	}
	both := ledgerOn(r, "2026-12-09")[0]
	if both.ExitReason != "stop-loss" || !both.Ambiguous || r.Counts.StopAndTarget != 1 {
		t.Fatalf("a bar touching stop and target must count as a stop, and be counted: %+v counts %+v", both, r.Counts)
	}
	gap := ledgerOn(r, "2026-12-10")[0]
	if gap.Exit > 99.05 || r.Counts.GapThroughStop != 1 {
		t.Fatalf("a gap through the stop fills at the open, not at the stop: exit %.2f counts %+v", gap.Exit, r.Counts)
	}
	hold := ledgerOn(r, "2026-12-11")[0]
	if hold.ExitReason != "square-off" || !hold.ExitedAt.Equal(dayTime("2026-12-11", 15, 10)) {
		t.Fatalf("15:10 exit: %+v", hold)
	}
	// the history days and the flat day produce no trades
	for _, s := range r.Sessions {
		if s.Day <= "2026-12-04" && s.Trades != 0 {
			t.Fatalf("history day traded: %+v", s)
		}
	}
	if r.Counts.Signals < 5 {
		t.Fatalf("signals: %+v", r.Counts)
	}
}

func TestBacktestIsReproducible(t *testing.T) {
	a := runOrFail(t, fixture(scenarioMap()), btParams())
	b := runOrFail(t, fixture(scenarioMap()), btParams())
	ja, _ := json.Marshal(a.Ledger)
	jb, _ := json.Marshal(b.Ledger)
	ma, _ := json.Marshal(a.Metrics)
	mb, _ := json.Marshal(b.Metrics)
	if string(ja) != string(jb) || string(ma) != string(mb) || a.InputHash != b.InputHash || a.InputHash == "" {
		t.Fatal("same input and parameters must give identical trades and metrics")
	}
	// a different input has a different fingerprint
	c := fixture(scenarioMap())
	c["ABC"][500].Close += 0.01
	if runOrFail(t, c, btParams()).InputHash == a.InputHash {
		t.Fatal("input hash must change when a candle changes")
	}
}

// Changing candles AFTER a decision must not change that decision.
func TestBacktestHasNoLookAhead(t *testing.T) {
	base := runOrFail(t, fixture(scenarioMap()), btParams())
	d := fixture(scenarioMap())
	cut := dayTime("2026-12-07", 10, 0) // the 12-07 entry (09:55 fill) happened before this
	for sym, bars := range d {
		for i := range bars {
			if !bars[i].Time.Before(cut) && dayOf(bars[i].Time) >= "2026-12-07" {
				bars[i].High *= 1.3
				bars[i].Low *= 0.7
				bars[i].Close *= 1.2
				bars[i].Volume *= 5
			}
		}
		d[sym] = bars
	}
	alt := runOrFail(t, d, btParams())
	a, b := ledgerOn(base, "2026-12-07"), ledgerOn(alt, "2026-12-07")
	if len(a) != 1 || len(b) != 1 {
		t.Fatalf("expected one 12-07 trade in both runs: %d %d", len(a), len(b))
	}
	if !a[0].EnteredAt.Equal(b[0].EnteredAt) || a[0].Entry != b[0].Entry || a[0].Stop != b[0].Stop || a[0].Qty != b[0].Qty || a[0].Target != b[0].Target {
		t.Fatalf("future candles changed an earlier decision:\n%+v\n%+v", a[0], b[0])
	}
	// and the days before the cut are untouched entirely
	for _, day := range []string{"2026-12-01", "2026-12-04"} {
		if len(ledgerOn(base, day)) != len(ledgerOn(alt, day)) {
			t.Fatal("earlier days changed")
		}
	}
}

// Independent hand calculation of one long and one short, fees included.
func TestBacktestHandCheckLongAndShortWithFees(t *testing.T) {
	check := func(t *testing.T, r *BTResult, wantSide string) {
		tr := ledgerOn(r, "2026-12-07")[0]
		if tr.Side != wantSide || tr.ExitReason != "target" {
			t.Fatalf("%s: %+v", wantSide, tr)
		}
		slip := r.Params.Limits.SlippagePct / 100
		var entry, exit, gross float64
		if wantSide == SideLong {
			entry = round2(tr.SignalPx * (1 + slip)) // signal price == next open here
			exit = round2(tr.Target * (1 - slip))
			gross = (exit - entry) * float64(tr.Qty)
		} else {
			entry = round2(tr.SignalPx * (1 - slip))
			exit = round2(tr.Target * (1 + slip))
			gross = (entry - exit) * float64(tr.Qty)
		}
		costs := r.Params.Costs.RoundTrip(wantSide, tr.Qty, entry, exit)
		if math.Abs(tr.Entry-entry) > 0.011 || math.Abs(tr.Exit-exit) > 0.011 {
			t.Fatalf("fills: entry %.2f want %.2f, exit %.2f want %.2f", tr.Entry, entry, tr.Exit, exit)
		}
		if math.Abs(tr.Gross-gross) > 0.5 || math.Abs(tr.Costs-costs) > 0.5 || math.Abs(tr.Net-(gross-costs)) > 1 {
			t.Fatalf("%s money: gross %.2f want %.2f, costs %.2f want %.2f, net %.2f want %.2f", wantSide, tr.Gross, gross, tr.Costs, costs, tr.Net, gross-costs)
		}
		if tr.Costs <= 0 || tr.Net >= tr.Gross {
			t.Fatal("costs must be charged")
		}
	}
	long := runOrFail(t, fixture(map[string]string{"2026-12-07": scWin}), btParams())
	check(t, long, SideLong)
	short := runOrFail(t, mirror(fixture(map[string]string{"2026-12-07": scWin})), btParams())
	check(t, short, SideShort)
}

func TestBacktestSurvivesHolidaysAndMissingCandles(t *testing.T) {
	d := fixture(scenarioMap())
	// drop the whole of 2026-12-08 (a "holiday") and one bar from 12-07
	var keep []Candle
	for _, b := range d["ABC"] {
		if dayOf(b.Time) != "2026-12-08" {
			keep = append(keep, b)
		}
	}
	d["ABC"] = keep
	var idx []Candle
	for _, b := range d[IndexSymbol] {
		if dayOf(b.Time) != "2026-12-08" {
			idx = append(idx, b)
		}
	}
	d[IndexSymbol] = idx
	var abc []Candle
	for _, b := range d["ABC"] {
		if !b.Time.Equal(dayTime("2026-12-07", 11, 0)) {
			abc = append(abc, b)
		}
	}
	d["ABC"] = abc
	r := runOrFail(t, d, btParams())
	found := false
	for _, s := range r.Skipped {
		if s.Day == "2026-12-08" && strings.Contains(s.Reason, "without index data") {
			found = true
		}
	}
	if !found || len(r.Coverage.WeekdaysNoData) == 0 {
		t.Fatalf("a weekday without data must be skipped and reported: %+v", r.Coverage.WeekdaysNoData)
	}
	if r.Coverage.MissingIntervals != 1 || r.Coverage.MissingBySymbol["ABC"] != 1 {
		t.Fatalf("missing candle must be reported, never invented: %+v", r.Coverage)
	}
	// the survivorship-bias warning is always present
	joined := strings.Join(r.Coverage.Warnings, " ")
	if !strings.Contains(joined, "survivorship") {
		t.Fatal("survivorship warning missing")
	}
}

func TestBacktestInsufficientDataIsExplicit(t *testing.T) {
	if _, err := RunBacktest(BTData{"ABC": symBars("2026-12-07", scWin)}, btParams()); err == nil {
		t.Fatal("no index data must be an explicit error")
	}
	p := btParams()
	p.From, p.To = "2026-12-07", "2026-12-14" // only 0 prior days of history in this slice
	d := BTData{}
	for sym, bars := range fixture(scenarioMap()) {
		for _, b := range bars {
			if dayOf(b.Time) >= "2026-12-07" {
				d[sym] = append(d[sym], b)
			}
		}
	}
	r := runOrFail(t, d, p)
	if len(r.Ledger) != 0 || len(r.Skipped) == 0 {
		t.Fatalf("no history: sessions must be skipped with a reason, not traded: %d trades, %d skipped", len(r.Ledger), len(r.Skipped))
	}
	if !strings.Contains(r.Skipped[0].Reason, "no earlier day") && !strings.Contains(r.Skipped[0].Reason, "empty watchlist") {
		t.Fatalf("reason: %q", r.Skipped[0].Reason)
	}
	if !r.Metrics.TooFew {
		t.Fatal("zero trades is 'too few to judge'")
	}
}

func TestBacktestSegmentsAndAssumptionsAreReported(t *testing.T) {
	r := runOrFail(t, fixture(scenarioMap()), btParams())
	for _, name := range []string{"tune", "test", "holdout"} {
		if len(r.SegmentDays[name]) == 0 {
			t.Fatalf("segment %s empty: %+v", name, r.SegmentDays)
		}
	}
	// segments never overlap and are in time order
	if r.SegmentDays["tune"][len(r.SegmentDays["tune"])-1] >= r.SegmentDays["test"][0] || r.SegmentDays["test"][len(r.SegmentDays["test"])-1] >= r.SegmentDays["holdout"][0] {
		t.Fatalf("segments overlap: %+v", r.SegmentDays)
	}
	if len(r.Assumptions) < 6 || len(r.Limitations) < 5 || r.CodeVersion != "test" {
		t.Fatal("assumptions, limitations and code version must be part of every result")
	}
}

// A replay must never write a paper book or touch disk.
func TestBacktestUsesAnIsolatedBook(t *testing.T) {
	b := NewMemBook(100000, DefaultCosts(), 0.02)
	if b.path != "" {
		t.Fatal("backtest books must not have a file")
	}
	if _, err := b.Open(OpenOrder{Symbol: "X", Side: SideLong, Qty: 1, Price: 100, Stop: 99, Target: 102}); err != nil {
		t.Fatal(err)
	}
}

func TestCSVRoundTripKeepsTheRunIdentical(t *testing.T) {
	d := fixture(scenarioMap())
	var sb strings.Builder
	if err := WriteCSV(&sb, d); err != nil {
		t.Fatal(err)
	}
	back, err := LoadCSV(strings.NewReader(sb.String()))
	if err != nil {
		t.Fatal(err)
	}
	a, b := runOrFail(t, d, btParams()), runOrFail(t, back, btParams())
	ja, _ := json.Marshal(a.Ledger)
	jb, _ := json.Marshal(b.Ledger)
	if a.InputHash != b.InputHash || string(ja) != string(jb) {
		t.Fatal("a saved input must reproduce the run exactly")
	}
	if _, err := LoadCSV(strings.NewReader("symbol,time,open,high,low,close,volume\nABC,2026-12-07T09:15:00,1,2,1,2,10\n")); err == nil {
		t.Fatal("a time without a timezone offset must be rejected, never guessed")
	}
}
