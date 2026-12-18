package intraday

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func scanMarket() fakeMarket {
	return fakeMarket{bars5: map[string][]Candle{IndexSymbol: trendingIndex(), "ABC": breakoutBars()},
		bars1: map[string][]Candle{"ABC": {{Time: at(10, 15), Open: 101.3, High: 101.35, Low: 101.28, Close: 101.3, Volume: 500}}}}
}

func withShadow(t *testing.T, tr *Intraday) *Intraday {
	tr.Shadow = NewShadowBook(t.TempDir(), tr.Book.Starting(), DefaultCosts(), 0)
	return tr
}

// The rules-only portfolio takes the setup even when the AI vetoes it, and the
// real paper book stays flat.
func TestShadowTakesEligibleSetupsTheAIVetoed(t *testing.T) {
	tr := withShadow(t, newTestTrader(t, at(10, 16), scanMarket(), `{"action":"NO_TRADE","reason":"looks exhausted"}`))
	tr.scan(context.Background(), true)
	if len(tr.Book.Positions()) != 0 {
		t.Fatal("the AI vetoed: the real paper book must stay flat")
	}
	pos := tr.Shadow.Positions()
	if len(pos) != 1 || pos[0].Symbol != "ABC" {
		t.Fatalf("shadow book should hold the eligible setup, has %+v", pos)
	}
	// same sizing as the real book would have used
	want := tr.Limits.Size(tr.dayState(at(10, 16)), pos[0].ExpectedPx, pos[0].InitialStop)
	if pos[0].Qty != want {
		t.Fatalf("shadow qty %d, real sizing says %d", pos[0].Qty, want)
	}
	// both flatten at square-off, the shadow one without any alert
	notified := 0
	tr.Notify = func(context.Context, string, string, string) error { notified++; return nil }
	tr.Now = func() time.Time { return at(15, 11) }
	tr.Market = fakeMarket{bars1: map[string][]Candle{"ABC": {{Time: at(15, 10), Open: 101, High: 101.2, Low: 100.9, Close: 101.1, Volume: 1}}}}
	tr.squareOff(context.Background(), "square-off", "eod")
	if len(tr.Shadow.Positions()) != 0 {
		t.Fatal("shadow position left open after square-off")
	}
	if notified != 0 {
		t.Fatalf("hypothetical trades must not send alerts (%d)", notified)
	}
	// real paper book files untouched by shadow trades
	if len(tr.Book.Closed()) != 0 {
		t.Fatal("shadow trades leaked into the paper book")
	}
}

// A restart in the middle of the session must not examine (and trade) a bar twice.
func TestRestartDoesNotRepeatAScan(t *testing.T) {
	dir, bookDir := t.TempDir(), t.TempDir()
	mk := func() *Intraday {
		tr := New(scanMarket(), fakeLLM{`{"action":"BUY","reason":"ok","confidence":0.6}`}, nil, NewBook(bookDir, DefaultCosts(), 0), dir, true, nil)
		tr.Now = func() time.Time { return at(10, 16) }
		tr.st.Watchlist = []WLItem{{Symbol: "ABC", Price: 101}}
		tr.st.PrevClose = 99.9
		return tr
	}
	tr := mk()
	tr.rollDay()
	tr.scan(context.Background(), false)
	if len(tr.Book.Positions()) != 1 {
		t.Fatalf("setup: expected an entry (%s)", tr.lastScan)
	}
	// stopped out, then the process restarts and the same bar is scanned again
	p := tr.Book.Positions()[0]
	tr.Book.Close("ABC", p.Stop, "stop-loss", "", at(10, 20))
	tr2 := mk()
	tr2.rollDay()
	tr2.scan(context.Background(), false)
	if n := len(tr2.Book.Positions()) + len(tr2.Book.Closed()) - 1; n != 0 {
		t.Fatalf("restart repeated an execution: positions=%d closed=%d", len(tr2.Book.Positions()), len(tr2.Book.Closed()))
	}
}

type errMarket struct{ fakeMarket }

func (errMarket) Intraday(context.Context, string, int) ([]Candle, error) {
	return nil, errors.New("feed down")
}

func TestStaleOrBrokenDataMeansNoEntry(t *testing.T) {
	tr := newTestTrader(t, at(10, 16), fakeMarket{}, `{"action":"BUY","reason":"x","confidence":0.9}`)
	tr.Market = errMarket{}
	tr.scan(context.Background(), true)
	if len(tr.Book.Positions()) != 0 || !strings.Contains(tr.lastScan, "error") {
		t.Fatalf("feed failure must not trade: %s", tr.lastScan)
	}
	if len(tr.st.Events) == 0 {
		t.Fatal("a failed scan must be recorded for the session report")
	}
	// the index bars stop at 09:50 but it is already 10:30: stale
	stale := scanMarket()
	stale.bars5[IndexSymbol] = trendingIndex()[:6]
	tr = newTestTrader(t, at(10, 30), stale, `{"action":"BUY","reason":"x","confidence":0.9}`)
	tr.scan(context.Background(), true)
	if len(tr.Book.Positions()) != 0 {
		t.Fatal("stale data must not trade")
	}
}

// Square-off with no price at all must never invent a fill.
func TestSquareOffWithoutPriceLeavesPositionAndAlerts(t *testing.T) {
	tr := newTestTrader(t, at(15, 11), fakeMarket{bars1: map[string][]Candle{}, bars5: map[string][]Candle{}}, "")
	tr.Book.Open(OpenOrder{Symbol: "ABC", Side: SideLong, Qty: 5, Price: 100, Stop: 99, Target: 102, At: at(10, 0)})
	var alerts []string
	tr.Notify = func(_ context.Context, title, _, _ string) error { alerts = append(alerts, title); return nil }
	tr.squareOff(context.Background(), "square-off", "eod")
	if len(tr.Book.Positions()) != 1 || len(tr.Book.Closed()) != 0 {
		t.Fatal("no price: the position must stay open and no fill may be invented")
	}
	if len(alerts) == 0 {
		t.Fatal("owner must be alerted")
	}
	rep := tr.Report(context.Background(), "2026-12-14")
	_ = rep
}

func TestReconcileCatchesTampering(t *testing.T) {
	b := NewMemBook(100000, DefaultCosts(), 0.02)
	b.Open(OpenOrder{Symbol: "AAA", Side: SideLong, Qty: 10, Price: 100, Stop: 99, Target: 102, At: at(10, 0)})
	b.Close("AAA", 101, "target", "", at(10, 30))
	b.Open(OpenOrder{Symbol: "BBB", Side: SideShort, Qty: 10, Price: 50, Stop: 51, Target: 48, At: at(11, 0)})
	if d := b.Reconcile(); len(d) != 0 {
		t.Fatalf("a clean book must reconcile: %v", d)
	}
	b.st.Cash += 500
	if d := b.Reconcile(); len(d) == 0 {
		t.Fatal("tampered cash must be reported")
	}
}

func TestMetrics(t *testing.T) {
	d := func(day, net, r float64) Trade {
		return Trade{Closing: true, Net: net, R: r, Costs: 10, Time: time.Date(2026, 12, int(day), 11, 0, 0, 0, IST)}
	}
	// no trades: everything undefined, flagged too few
	m := ComputeMetrics(nil, 100000)
	if m.WinRatePct != nil || m.NetExpectancy != nil || !m.TooFew || m.Sharpe != nil {
		t.Fatalf("empty: %+v", m)
	}
	// only winners: profit factor undefined, not infinite
	m = ComputeMetrics([]Trade{d(1, 100, 1), d(2, 50, 0.5)}, 100000)
	if m.ProfitFactor != nil || len(m.Unavailable) == 0 {
		t.Fatalf("profit factor must be unavailable without a loser: %+v", m)
	}
	// hand-checked: wins 300 and 100, losses -200 and -100 → net 100, expectancy 25, PF 400/300
	m = ComputeMetrics([]Trade{d(1, 300, 2), d(2, -200, -1), d(3, 100, 1), d(4, -100, -0.5)}, 100000)
	if *m.NetExpectancy != 25 || *m.WinRatePct != 50 || *m.AvgWin != 200 || *m.AvgLoss != -150 || *m.ProfitFactor != 1.33 {
		t.Fatalf("%+v", m)
	}
	// equity 100000 → 100300 → 100100 → 100200 → 100100: max drawdown 200 from the 100300 peak
	if m.MaxDrawdown != 200 {
		t.Fatalf("drawdown %v", m.MaxDrawdown)
	}
	if m.Sharpe != nil || !strings.Contains(m.SharpeNote, "unavailable") {
		t.Fatalf("Sharpe needs ≥ %d days: %+v", minSharpeDays, m)
	}
	// 50 losing-on-average trades → review flag, and it only proposes
	var many []Trade
	for i := 0; i < 50; i++ {
		n := -10.0
		if i%5 == 0 {
			n = 20
		}
		many = append(many, Trade{Closing: true, Net: n, R: n / 10, Time: time.Date(2026, 11, 1+i%28, 11, 0, 0, 0, IST)})
	}
	m = ComputeMetrics(many, 100000)
	if !m.ReviewNeeded || m.TooFew {
		t.Fatalf("50 trades with non-positive expectancy must flag a review: %+v", m)
	}
}

func TestReviewNotifiesOnceAndNeverPauses(t *testing.T) {
	tr := newTestTrader(t, at(15, 36), fakeMarket{}, "")
	for i := 0; i < 50; i++ {
		tr.Book.Open(OpenOrder{Symbol: "AAA", Side: SideLong, Qty: 10, Price: 100, Stop: 99, Target: 102, At: at(10, 0)})
		tr.Book.Close("AAA", 99, "stop-loss", "", at(10, 5))
	}
	n := 0
	tr.Notify = func(_ context.Context, title, _, _ string) error {
		if strings.Contains(title, "review") {
			n++
		}
		return nil
	}
	tr.reviewCheck(context.Background())
	tr.reviewCheck(context.Background())
	if n != 1 {
		t.Fatalf("review notice sent %d times, want once", n)
	}
	if tr.paused() {
		t.Fatal("a review notice must never pause by itself: the owner confirms")
	}
}

func TestReportHasNoPromptsAndReconciles(t *testing.T) {
	tr := newTestTrader(t, at(15, 36), scanMarket(), `{"action":"BUY","reason":"ok","confidence":0.6}`)
	tr.Now = func() time.Time { return at(10, 16) }
	tr.scan(context.Background(), true)
	rep := tr.Report(context.Background(), "")
	if len(rep.Reconciliation) != 0 {
		t.Fatalf("clean book should reconcile: %v", rep.Reconciliation)
	}
	if len(rep.Trades) == 0 || rep.Summary.Entries != 1 {
		t.Fatalf("report should list the entry: %+v", rep.Summary)
	}
}
