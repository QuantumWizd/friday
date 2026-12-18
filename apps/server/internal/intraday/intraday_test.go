package intraday

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"
)

func at(h, m int) time.Time { return time.Date(2026, 12, 15, h, m, 0, 0, IST) }

func baseState(now time.Time) State {
	return State{Now: now, Capital: 500000, Regime: RegimeTrending, Equity: 500000, Peak: 500000}
}

func TestSizeMatchesWorkedExample(t *testing.T) {
	// ₹5,00,000, 0.5% risk, entry 1000 stop 990: risk-sized 250, capped at 20% = 100 shares.
	if q := DefaultLimits().Size(baseState(at(10, 0)), 1000, 990); q != 100 {
		t.Fatalf("qty %d, want 100", q)
	}
	// tighter cap by risk: wide stop → fewer shares
	if q := DefaultLimits().Size(baseState(at(10, 0)), 1000, 900); q != 25 {
		t.Fatalf("qty %d, want 25", q)
	}
	// high volatility halves the risk budget
	s := baseState(at(10, 0))
	s.Regime = RegimeHighVol
	if q := DefaultLimits().Size(s, 1000, 900); q != 12 {
		t.Fatalf("half size qty %d, want 12", q)
	}
	// profit lock halves it too
	s = baseState(at(10, 0))
	s.DayPnL = 16000
	if q := DefaultLimits().Size(s, 1000, 900); q != 12 {
		t.Fatalf("profit-lock qty %d, want 12", q)
	}
}

func goodProposal() Proposal {
	return Proposal{Symbol: "TCS", Side: SideLong, Entry: 1000, Stop: 990, Target: 1030, Qty: 100}
}

func TestValidateEachHardLimit(t *testing.T) {
	l, c := DefaultLimits(), DefaultCosts()
	if _, failed := l.Validate(goodProposal(), baseState(at(10, 0)), c); len(failed) != 0 {
		t.Fatalf("a clean proposal failed: %v", failed)
	}
	cases := map[string]func(*State, *Proposal){
		"window":        func(s *State, p *Proposal) { s.Now = at(9, 20) },
		"windown":       func(s *State, p *Proposal) { s.Now = at(14, 50) },
		"paused":        func(s *State, p *Proposal) { s.Paused = true },
		"halted":        func(s *State, p *Proposal) { s.Halted = "x" },
		"stale":         func(s *State, p *Proposal) { s.StaleData = true },
		"daily loss":    func(s *State, p *Proposal) { s.DayPnL = -10001 },
		"consec":        func(s *State, p *Proposal) { s.ConsecLosses = 3 },
		"trades":        func(s *State, p *Proposal) { s.EntriesToday = 5 },
		"positions":     func(s *State, p *Proposal) { s.Positions = []OpenPos{{"A", 1}, {"B", 1}} },
		"drawdown":      func(s *State, p *Proposal) { s.Equity = 440000 },
		"same stock":    func(s *State, p *Proposal) { s.Positions = []OpenPos{{"TCS", 1}} },
		"regime":        func(s *State, p *Proposal) { s.Regime = RegimeRange },
		"no stop":       func(s *State, p *Proposal) { p.Stop = 0 },
		"stop wrong":    func(s *State, p *Proposal) { p.Stop = 1010 },
		"zero size":     func(s *State, p *Proposal) { p.Qty = 0 },
		"over exposure": func(s *State, p *Proposal) { p.Qty = 150; p.Stop = 999 },
		"over risk":     func(s *State, p *Proposal) { p.Stop = 980 },
		"rr":            func(s *State, p *Proposal) { p.Target = 1012 },
		"rejects":       func(s *State, p *Proposal) { s.SymbolRejects = 2 },
	}
	for name, mut := range cases {
		s, p := baseState(at(10, 0)), goodProposal()
		mut(&s, &p)
		if _, failed := l.Validate(p, s, c); len(failed) == 0 {
			t.Errorf("%s: expected a failed check", name)
		}
	}
}

func TestWindowEdges(t *testing.T) {
	l := DefaultLimits()
	for tm, want := range map[time.Time]Window{
		at(8, 0): WinClosed, at(8, 50): WinPre, at(9, 20): WinObserve, at(9, 30): WinEntry, at(14, 44): WinEntry,
		at(14, 45): WinWindDown, at(15, 10): WinSquare, at(15, 30): WinClosed,
	} {
		if got := l.WindowAt(tm); got != want {
			t.Errorf("%s: %s, want %s", tm.Format("15:04"), got, want)
		}
	}
}

func TestCostsAreReasonable(t *testing.T) {
	c := DefaultCosts()
	// ₹2,00,000 turnover each side: brokerage capped at ₹20/leg, STT on sell, etc.
	cost := c.RoundTrip(SideLong, 100, 2000, 2010)
	if cost < 80 || cost > 200 {
		t.Fatalf("round-trip cost ₹%.2f outside the expected range", cost)
	}
	if c.Estimate(SideLong, 100, 2000, 2010, 0.02) <= cost {
		t.Fatal("estimate must include slippage")
	}
}

func TestBookLongShortAndStopOnlyTightens(t *testing.T) {
	b := NewBook(t.TempDir(), DefaultCosts(), 0)
	if _, err := b.Open(OpenOrder{Symbol: "TCS", Side: SideLong, Qty: 10, Price: 1000, Stop: 990, Target: 1030}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Open(OpenOrder{Symbol: "TCS", Side: SideLong, Qty: 10, Price: 1000, Stop: 990, Target: 1030}); err == nil {
		t.Fatal("adding to an existing position must be refused")
	}
	if b.TightenStop("TCS", 980) {
		t.Fatal("a stop must never be widened")
	}
	if !b.TightenStop("TCS", 995) {
		t.Fatal("tightening should work")
	}
	tr, err := b.Close("TCS", 1020, "target", "", time.Now())
	if err != nil || tr.Gross != 200 || tr.Net >= 200 || tr.R <= 0 {
		t.Fatalf("long close %+v %v", tr, err)
	}
	// short: profit when the price falls
	b.Open(OpenOrder{Symbol: "INFY", Side: SideShort, Qty: 10, Price: 1000, Stop: 1010, Target: 970})
	if p, _ := b.Position("INFY"); p.Side != SideShort {
		t.Fatal("short not opened")
	}
	if b.TightenStop("INFY", 1020) {
		t.Fatal("short stop widened")
	}
	tr, _ = b.Close("INFY", 980, "target", "", time.Now())
	if tr.Gross != 200 {
		t.Fatalf("short gross %v", tr.Gross)
	}
	if len(b.Positions()) != 0 {
		t.Fatal("book should be flat")
	}
	// capital only changes via Reset
	start := b.Starting()
	if start != DefaultCapital {
		t.Fatalf("starting %v", start)
	}
	if err := b.Reset(250000); err != nil || b.Starting() != 250000 {
		t.Fatal("reset")
	}
}

func TestBookPersists(t *testing.T) {
	dir := t.TempDir()
	b := NewBook(dir, DefaultCosts(), 0)
	b.Open(OpenOrder{Symbol: "TCS", Side: SideLong, Qty: 5, Price: 100, Stop: 99, Target: 103})
	b2 := NewBook(dir, DefaultCosts(), 0)
	if len(b2.Positions()) != 1 {
		t.Fatal("position lost on reload")
	}
}

// session builds 5-minute bars starting 09:15.
func session(n int, f func(i int) (o, h, l, c, v float64)) []Candle {
	out := make([]Candle, n)
	t0 := at(9, 15)
	for i := range out {
		o, h, l, c, v := f(i)
		out[i] = Candle{Time: t0.Add(time.Duration(i) * 5 * time.Minute), Open: o, High: h, Low: l, Close: c, Volume: v}
	}
	return out
}

func TestORBFindsFreshBreakoutAndRejectsWeakOnes(t *testing.T) {
	mk := func(lastClose, lastVol float64) []Candle {
		return session(8, func(i int) (o, h, l, c, v float64) {
			if i < 6 { // opening range 100..101 then drifting inside
				return 100.4, 101, 100, 100.5, 1000
			}
			if i == 6 {
				return 100.6, 100.9, 100.4, 100.8, 1000
			}
			return 100.9, lastClose + 0.1, 100.8, lastClose, lastVol
		})
	}
	s, why := FindORB("X", mk(101.3, 3000), "up", 1.5)
	if s == nil || s.Side != SideLong || s.Stop >= s.Entry || s.Target <= s.Entry {
		t.Fatalf("expected a long setup, got %+v (%s)", s, why)
	}
	if got := (s.Target - s.Entry) / (s.Entry - s.Stop); math.Abs(got-1.8) > 0.05 {
		t.Fatalf("target should be 1.8R, got %.2f", got)
	}
	if s, _ := FindORB("X", mk(101.3, 1100), "up", 1.5); s != nil {
		t.Fatal("low volume must not qualify")
	}
	if s, _ := FindORB("X", mk(101.3, 3000), "down", 1.5); s != nil {
		t.Fatal("index against the trade must not qualify")
	}
	if s, _ := FindORB("X", mk(100.7, 3000), "up", 1.5); s != nil {
		t.Fatal("no breakout must not qualify")
	}
}

func TestRegimeTrendingVsRange(t *testing.T) {
	up := session(12, func(i int) (o, h, l, c, v float64) {
		p := 100 + float64(i)*0.15
		return p, p + 0.2, p - 0.1, p + 0.12, 1000
	})
	if r := ClassifyRegime(up, 99.9, false, at(10, 20)); r.Regime != RegimeTrending || r.Direction != "up" {
		t.Fatalf("uptrend: %+v", r)
	}
	chop := session(12, func(i int) (o, h, l, c, v float64) {
		p := 100.0
		if i%2 == 0 {
			p = 100.2
		} else {
			p = 99.8
		}
		return 100, p + 0.1, p - 0.1, p, 1000
	})
	if r := ClassifyRegime(chop, 100, false, at(10, 20)); r.Regime != RegimeRange {
		t.Fatalf("chop: %+v", r)
	}
	if r := ClassifyRegime(up, 90, false, at(10, 20)); r.Regime != RegimeHighVol {
		t.Fatalf("big gap should be high volatility: %+v", r)
	}
	if r := ClassifyRegime(up, 99.9, true, at(10, 20)); r.Regime != RegimeEventDriven {
		t.Fatalf("event: %+v", r)
	}
}

func TestParseDecisionRejectsJunk(t *testing.T) {
	if _, err := ParseDecision(`not json`); err == nil {
		t.Fatal("junk accepted")
	}
	if _, err := ParseDecision(`{"action":"YOLO","reason":"x"}`); err == nil {
		t.Fatal("unknown action accepted")
	}
	if _, err := ParseDecision(`{"action":"BUY"}`); err == nil {
		t.Fatal("missing reason accepted")
	}
	d, err := ParseDecision(`{"action":"buy","reason":"ok","confidence":7}`)
	if err != nil || d.Action != "BUY" || d.Confidence != 0 {
		t.Fatalf("%+v %v", d, err)
	}
}

// ── trader flow with fakes ──────────────────────────────────────────────

type fakeMarket struct {
	bars5, bars1 map[string][]Candle
}

func (f fakeMarket) Intraday(_ context.Context, s string, m int) ([]Candle, error) {
	if m == 1 {
		return f.bars1[s], nil
	}
	return f.bars5[s], nil
}
func (f fakeMarket) Daily(context.Context, string, int) ([]Candle, error) { return nil, nil }
func (f fakeMarket) EventToday(context.Context, string) bool              { return false }

type fakeLLM struct{ answer string }

func (f fakeLLM) Complete(context.Context, string, string) (string, error) { return f.answer, nil }
func (f fakeLLM) Model() string                                            { return "fake" }
func (f fakeLLM) Configured() bool                                         { return true }

func newTestTrader(t *testing.T, now time.Time, m fakeMarket, answer string) *Intraday {
	tr := New(m, fakeLLM{answer}, nil, NewBook(t.TempDir(), DefaultCosts(), 0), t.TempDir(), true, nil)
	tr.Now = func() time.Time { return now }
	tr.Limits.MinVolumeMultiple = 1.5
	tr.st.Watchlist = []WLItem{{Symbol: "ABC", Price: 101}}
	tr.st.PrevClose = 99.9
	return tr
}

func trendingIndex() []Candle {
	return session(12, func(i int) (o, h, l, c, v float64) {
		p := 100 + float64(i)*0.15
		return p, p + 0.2, p - 0.1, p + 0.12, 1000
	})
}

func breakoutBars() []Candle {
	return session(8, func(i int) (o, h, l, c, v float64) {
		switch {
		case i < 6:
			return 100.4, 101, 100, 100.5, 1000
		case i == 6:
			return 100.6, 100.9, 100.4, 100.8, 1000
		default:
			return 100.9, 101.4, 100.8, 101.3, 3000
		}
	})
}

func TestScanOpensTradeOnlyWhenAIConfirms(t *testing.T) {
	now := at(10, 10) // bar 8 (10:00) completed at 10:05; 10:10 is just past 5 bars of 12 index bars -> use index of 12 bars => until 10:15
	now = at(10, 16)
	m := fakeMarket{bars5: map[string][]Candle{IndexSymbol: trendingIndex(), "ABC": breakoutBars()},
		bars1: map[string][]Candle{"ABC": {{Time: at(10, 15), Open: 101.3, High: 101.35, Low: 101.28, Close: 101.3, Volume: 500}}}}
	yes := `{"action":"BUY","reason":"clean breakout","confidence":0.6}`
	tr := newTestTrader(t, now, m, yes)
	tr.scan(context.Background(), true)
	if n := len(tr.Book.Positions()); n != 1 {
		t.Fatalf("expected 1 paper position after AI confirmation, got %d (%s)", n, tr.lastScan)
	}
	if p := tr.Book.Positions()[0]; p.Side != SideLong || p.Stop >= p.Entry {
		t.Fatalf("bad position %+v", p)
	}
	// a veto, or a malformed answer, must not trade
	for _, ans := range []string{`{"action":"NO_TRADE","reason":"looks exhausted"}`, `garbage`} {
		tr = newTestTrader(t, now, m, ans)
		tr.scan(context.Background(), true)
		if len(tr.Book.Positions()) != 0 {
			t.Fatalf("traded on %q", ans)
		}
	}
	// outside the entry window nothing happens even if forced
	tr = newTestTrader(t, at(14, 50), m, yes)
	tr.scan(context.Background(), true)
	if len(tr.Book.Positions()) != 0 {
		t.Fatal("traded outside the entry window")
	}
}

func TestManageStopFirstTargetAndSquareOff(t *testing.T) {
	now := at(10, 40)
	pos := func(tr *Intraday) {
		tr.Book.Open(OpenOrder{Symbol: "ABC", Side: SideLong, Qty: 10, Price: 100, Stop: 99, Target: 102, At: at(10, 20)})
	}
	bar := func(h, l, c float64) fakeMarket {
		return fakeMarket{bars1: map[string][]Candle{"ABC": {{Time: at(10, 39), Open: 100, High: h, Low: l, Close: c, Volume: 1}}}, bars5: map[string][]Candle{}}
	}
	// both stop and target touched in one bar → stop wins
	tr := newTestTrader(t, now, bar(102.5, 98.5, 100), "")
	pos(tr)
	tr.manage(context.Background())
	if len(tr.Book.Positions()) != 0 || tr.Book.Closed()[0].Source != "stop-loss" {
		t.Fatalf("stop must win when both are touched: %+v", tr.Book.Closed())
	}
	// target only
	tr = newTestTrader(t, now, bar(102.5, 99.5, 102), "")
	pos(tr)
	tr.manage(context.Background())
	if c := tr.Book.Closed(); len(c) != 1 || c[0].Source != "target" || c[0].Net <= 0 {
		t.Fatalf("target: %+v", c)
	}
	// time stop: 45+ minutes and never reached +0.5R
	tr = newTestTrader(t, at(11, 10), bar(100.2, 99.8, 100), "")
	pos(tr)
	tr.manage(context.Background())
	if c := tr.Book.Closed(); len(c) != 1 || c[0].Source != "time-stop" {
		t.Fatalf("time stop: %+v", c)
	}
	// square-off at 15:10 flattens everything
	tr = newTestTrader(t, at(15, 11), bar(100.4, 99.9, 100.3), "")
	pos(tr)
	tr.squareOff(context.Background(), "square-off", "eod")
	if len(tr.Book.Positions()) != 0 {
		t.Fatal("square-off left a position open")
	}
}

func TestKillSwitchBlocksTradingUntilResumed(t *testing.T) {
	tr := newTestTrader(t, at(10, 30), fakeMarket{bars1: map[string][]Candle{"ABC": {{Time: at(10, 29), Open: 100, High: 100.2, Low: 99.9, Close: 100.1, Volume: 1}}}, bars5: map[string][]Candle{}}, "")
	tr.Book.Open(OpenOrder{Symbol: "ABC", Side: SideLong, Qty: 1, Price: 100, Stop: 99, Target: 102})
	tr.Kill(context.Background())
	if len(tr.Book.Positions()) != 0 || !tr.paused() {
		t.Fatal("kill switch must flatten and pause")
	}
	st := tr.dayState(at(10, 31))
	if _, failed := tr.Limits.Validate(goodProposal(), st, tr.Costs); len(failed) == 0 {
		t.Fatal("orders must be blocked while killed")
	}
	tr.SetPaused(false)
	if tr.paused() {
		t.Fatal("operator resume should work")
	}
}

func TestScoreboardIsHonestWithFewTrades(t *testing.T) {
	tr := newTestTrader(t, at(10, 0), fakeMarket{}, "")
	if sb := tr.Scoreboard(); !strings.Contains(sb.Verdict, "too few") || len(sb.Caveats) < 3 || !sb.Metrics.TooFew {
		t.Fatalf("%+v", sb)
	}
}
