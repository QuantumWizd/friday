package trader

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/raghulr/voice-research-assistant/internal/stocks"
	"github.com/raghulr/voice-research-assistant/internal/storage"
)

type fakeBrain struct {
	mu       sync.Mutex
	uni      []stocks.Instrument
	rows     map[string]*stocks.ScreenRow
	analyses map[string]*stocks.Analysis
	sum      stocks.PaperSummary
	orders   []stocks.PaperOrder
}

func (f *fakeBrain) Universe() []stocks.Instrument { return f.uni }
func (f *fakeBrain) Screen(_ context.Context, in stocks.Instrument) (*stocks.ScreenRow, error) {
	if r, ok := f.rows[in.Symbol]; ok {
		return r, nil
	}
	return nil, fmt.Errorf("no data")
}
func (f *fakeBrain) Analyze(_ context.Context, s string, _ bool) (*stocks.Analysis, error) {
	if a, ok := f.analyses[s]; ok {
		return a, nil
	}
	return nil, fmt.Errorf("no analysis")
}
func (f *fakeBrain) PaperSummary(context.Context) (stocks.PaperSummary, []stocks.PaperTrade) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sum, nil
}
func (f *fakeBrain) Technical(context.Context, string) (*stocks.Technical, error) {
	return &stocks.Technical{Return1M: 2}, nil
}
func (f *fakeBrain) PaperOrder(_ context.Context, o stocks.PaperOrder) (*stocks.PaperTrade, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.orders = append(f.orders, o)
	if o.Side == "BUY" {
		f.sum.Positions = append(f.sum.Positions, stocks.PaperHolding{PaperPosition: stocks.PaperPosition{Symbol: o.Symbol, Qty: 10, OpenedAt: time.Now()}})
		return &stocks.PaperTrade{Symbol: o.Symbol, Side: "BUY", Qty: 10, Price: 100, Value: 1000}, nil
	}
	return &stocks.PaperTrade{Symbol: o.Symbol, Side: "SELL", Qty: 10, Price: 110, Value: 1100, Realised: 100}, nil
}

type fakeJournal struct {
	mu       sync.Mutex
	decs     []*storage.TraderDecision
	outcomes map[string]storage.TraderOutcome
	short    []storage.ShortlistRow
}

func (j *fakeJournal) SaveTraderDecision(_ context.Context, d *storage.TraderDecision) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.decs = append(j.decs, d)
	return nil
}
func (j *fakeJournal) LabelTraderOutcome(_ context.Context, s string, o storage.TraderOutcome) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.outcomes == nil {
		j.outcomes = map[string]storage.TraderOutcome{}
	}
	j.outcomes[s] = o
	return nil
}
func (j *fakeJournal) RecentTraderDecisions(context.Context, int) ([]storage.TraderDecision, error) {
	return nil, nil
}
func (j *fakeJournal) SaveShortlist(_ context.Context, r []storage.ShortlistRow) error {
	j.short = r
	return nil
}
func (j *fakeJournal) LoadShortlist(context.Context) ([]storage.ShortlistRow, time.Time, error) {
	return j.short, time.Now(), nil
}

func buyAnalysis(sym string) *stocks.Analysis {
	return &stocks.Analysis{Symbol: sym, Name: sym, FinalSignal: "BUY", RiskReward: 2, CombinedScore: 60, Model: "m",
		Technical: &stocks.Technical{Price: 100},
		AI:        &stocks.AIView{Confidence: 0.8, StopLoss: 95, Target: 110, Reasons: []string{"trend up"}, Prompt: "PROMPT", Raw: `{"verdict":"BUY"}`}}
}

func newTestTrader(b *fakeBrain, j *fakeJournal) *Trader {
	t := New(b, j, "", true, zap.NewNop())
	t.Now = func() time.Time { return time.Date(2026, 12, 15, 10, 0, 0, 0, ist) }
	return t
}

func baseBrain() *fakeBrain {
	return &fakeBrain{sum: stocks.PaperSummary{StartingCash: 100000, Cash: 100000, Equity: 100000}, analyses: map[string]*stocks.Analysis{}, rows: map[string]*stocks.ScreenRow{}}
}

func TestCanBuy(t *testing.T) {
	l := DefaultLimits()
	ok := GuardState{Equity: 100000, StartingCash: 100000, DayOpenEquity: 100000}
	cases := []struct {
		name string
		mut  func(g *GuardState)
		want bool
	}{
		{"fine", func(g *GuardState) {}, true},
		{"paused", func(g *GuardState) { g.Paused = true }, false},
		{"max positions", func(g *GuardState) { g.OpenPositions = 5 }, false},
		{"daily buys", func(g *GuardState) { g.BuysToday = 3 }, false},
		{"daily loss", func(g *GuardState) { g.Equity = 97900 }, false},
		{"small loss ok", func(g *GuardState) { g.Equity = 98500 }, true},
		{"drawdown", func(g *GuardState) { g.Equity = 89000; g.DayOpenEquity = 89000 }, false},
	}
	for _, c := range cases {
		g := ok
		c.mut(&g)
		if got, why := l.CanBuy(g); got != c.want {
			t.Errorf("%s: got %v (%s), want %v", c.name, got, why, c.want)
		}
	}
}

func TestQualifies(t *testing.T) {
	l := DefaultLimits()
	if ok, why := l.Qualifies(buyAnalysis("X")); !ok {
		t.Fatalf("should qualify: %s", why)
	}
	a := buyAnalysis("X")
	a.AI.Confidence = 0.5
	if ok, _ := l.Qualifies(a); ok {
		t.Error("low confidence must not qualify")
	}
	a = buyAnalysis("X")
	a.RiskReward = 1.2
	if ok, _ := l.Qualifies(a); ok {
		t.Error("low risk/reward must not qualify")
	}
	a = buyAnalysis("X")
	a.FinalSignal = "HOLD"
	if ok, _ := l.Qualifies(a); ok {
		t.Error("HOLD must not qualify")
	}
	if ok, _ := l.Qualifies(&stocks.Analysis{FinalSignal: "BUY"}); ok {
		t.Error("no AI view must not qualify")
	}
}

func TestScanBuysWithinDailyLimitAndJournalsEverything(t *testing.T) {
	b, j := baseBrain(), &fakeJournal{}
	for i, s := range []string{"A", "B", "C", "D", "E", "F"} {
		j.short = append(j.short, storage.ShortlistRow{Symbol: s, Rank: i + 1})
		b.analyses[s] = buyAnalysis(s)
	}
	weak := buyAnalysis("B")
	weak.AI.Confidence = 0.4
	b.analyses["B"] = weak
	tr := newTestTrader(b, j)
	var msgs []string
	tr.Notify = func(_ context.Context, title, text, link string) error { msgs = append(msgs, title); return nil }

	res, err := tr.scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	buys := 0
	for _, o := range b.orders {
		if o.Side == "BUY" && o.Source == "ai" && o.StopLoss == 95 {
			buys++
		}
	}
	if buys != 3 {
		t.Fatalf("want exactly 3 buys (daily cap), got %d; %s", buys, res)
	}
	var holds, journalBuys int
	for _, d := range j.decs {
		if d.Action == "hold" && d.Symbol == "B" && strings.Contains(d.GuardReason, "confidence") {
			holds++
		}
		if d.Action == "buy" {
			journalBuys++
			if d.Prompt == "" || d.Response == "" || len(d.Inputs) == 0 {
				t.Error("buy decision must carry prompt, response and inputs for training")
			}
		}
	}
	if holds != 1 || journalBuys != 3 {
		t.Errorf("journal: holds=%d buys=%d", holds, journalBuys)
	}
	if len(msgs) != 3 {
		t.Errorf("want 3 telegram messages, got %d", len(msgs))
	}
}

func TestScanDoesNothingWhenPaused(t *testing.T) {
	b, j := baseBrain(), &fakeJournal{short: []storage.ShortlistRow{{Symbol: "A", Rank: 1}}}
	b.analyses["A"] = buyAnalysis("A")
	tr := newTestTrader(b, j)
	tr.SetPaused(true)
	res, _ := tr.scan(context.Background())
	if len(b.orders) != 0 || !strings.Contains(res, "paused") {
		t.Fatalf("paused trader must not trade: %q orders=%d", res, len(b.orders))
	}
}

func TestScanSkipsHeldAndStoppedOut(t *testing.T) {
	b, j := baseBrain(), &fakeJournal{short: []storage.ShortlistRow{{Symbol: "HELD", Rank: 1}, {Symbol: "STOP", Rank: 2}, {Symbol: "NEW", Rank: 3}}}
	for _, s := range []string{"HELD", "STOP", "NEW"} {
		b.analyses[s] = buyAnalysis(s)
	}
	b.sum.Positions = []stocks.PaperHolding{{PaperPosition: stocks.PaperPosition{Symbol: "HELD"}}}
	tr := newTestTrader(b, j)
	tr.st.StoppedOut["STOP"] = tr.now().Add(-24 * time.Hour)
	if _, err := tr.scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(b.orders) != 1 || b.orders[0].Symbol != "NEW" {
		t.Fatalf("only NEW should be bought, got %+v", b.orders)
	}
}

func TestReviewSellsOnSellSignalAndTimeStop(t *testing.T) {
	b, j := baseBrain(), &fakeJournal{}
	old := time.Date(2026, 11, 1, 10, 0, 0, 0, ist)
	b.sum.Positions = []stocks.PaperHolding{
		{PaperPosition: stocks.PaperPosition{Symbol: "BAD", OpenedAt: time.Date(2026, 12, 14, 10, 0, 0, 0, ist)}},
		{PaperPosition: stocks.PaperPosition{Symbol: "OLD", OpenedAt: old}},
		{PaperPosition: stocks.PaperPosition{Symbol: "OK", OpenedAt: time.Date(2026, 12, 14, 10, 0, 0, 0, ist)}},
	}
	bad := buyAnalysis("BAD")
	bad.FinalSignal = "SELL"
	b.analyses["BAD"], b.analyses["OLD"], b.analyses["OK"] = bad, buyAnalysis("OLD"), buyAnalysis("OK")
	tr := newTestTrader(b, j)
	if _, err := tr.review(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, o := range b.orders {
		got[o.Symbol] = o.Source
	}
	if len(got) != 2 || got["BAD"] != "ai" || got["OLD"] != "time-stop" {
		t.Fatalf("unexpected sells: %v", got)
	}
}

func TestSyncOutcomesLabelsAndRemembersStopLoss(t *testing.T) {
	b, j := baseBrain(), &fakeJournal{}
	b.sum.Trades = []stocks.PaperTrade{
		{ID: 5, Symbol: "X", Side: "SELL", Value: 1100, Realised: 100, Source: "stop-loss", Time: time.Now()},
		{ID: 4, Symbol: "Y", Side: "BUY"},
	}
	tr := newTestTrader(b, j)
	tr.syncOutcomes(context.Background())
	o, ok := j.outcomes["X"]
	if !ok || o.Reason != "stop-loss" || o.PnL != 100 || o.Pct < 9.9 || o.Pct > 10.1 {
		t.Fatalf("bad outcome: %+v", o)
	}
	if _, ok := tr.st.StoppedOut["X"]; !ok || tr.st.LastSellID != 5 {
		t.Fatal("stop-loss exit should be remembered and watermark advanced")
	}
	// second sync must not relabel
	delete(j.outcomes, "X")
	tr.syncOutcomes(context.Background())
	if len(j.outcomes) != 0 {
		t.Fatal("already-synced sells must not be labelled again")
	}
}

func TestScreenFiltersAndRanks(t *testing.T) {
	b, j := baseBrain(), &fakeJournal{}
	b.uni = []stocks.Instrument{{Symbol: "GOOD1", Series: "EQ"}, {Symbol: "GOOD2", Series: "EQ"}, {Symbol: "PENNY", Series: "EQ"}, {Symbol: "THIN", Series: "EQ"}, {Symbol: "BEST", Series: "BE"}, {Symbol: "DOWN", Series: "EQ"}}
	b.rows = map[string]*stocks.ScreenRow{
		"GOOD1": {Symbol: "GOOD1", Price: 500, Score: 40, TradedValue: 9e8},
		"GOOD2": {Symbol: "GOOD2", Price: 300, Score: 70, TradedValue: 6e8},
		"PENNY": {Symbol: "PENNY", Price: 12, Score: 90, TradedValue: 9e9},
		"THIN":  {Symbol: "THIN", Price: 400, Score: 95, TradedValue: 1e6},
		"BEST":  {Symbol: "BEST", Price: 400, Score: 99, TradedValue: 9e9},
	}
	tr := newTestTrader(b, j)
	if _, err := tr.screen(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(j.short) != 2 || j.short[0].Symbol != "GOOD2" || j.short[1].Symbol != "GOOD1" || j.short[0].Rank != 1 {
		t.Fatalf("bad shortlist: %+v", j.short)
	}
}

func TestScreenKeepsOldListWhenDataSourceDown(t *testing.T) {
	b := baseBrain()
	for i := 0; i < 20; i++ {
		b.uni = append(b.uni, stocks.Instrument{Symbol: fmt.Sprintf("S%d", i), Series: "EQ"})
	}
	old := []storage.ShortlistRow{{Symbol: "OLD", Rank: 1}}
	j := &fakeJournal{short: old}
	tr := newTestTrader(b, j)
	if _, err := tr.screen(context.Background()); err == nil {
		t.Fatal("expected an error when every lookup fails")
	}
	if len(j.short) != 1 || j.short[0].Symbol != "OLD" {
		t.Fatal("previous shortlist must be kept")
	}
}

func TestTradingDaysSince(t *testing.T) {
	mon := time.Date(2026, 12, 14, 10, 0, 0, 0, ist)
	next := time.Date(2026, 12, 21, 10, 0, 0, 0, ist)
	if n := TradingDaysSince(mon, next); n != 5 {
		t.Fatalf("want 5 trading days, got %d", n)
	}
}
