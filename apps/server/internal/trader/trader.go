package trader

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/raghulr/voice-research-assistant/internal/alerts"
	"github.com/raghulr/voice-research-assistant/internal/stocks"
	"github.com/raghulr/voice-research-assistant/internal/storage"
)

// Brain is the slice of stocks.Service the trader needs (so tests can fake it).
type Brain interface {
	Universe() []stocks.Instrument
	Screen(ctx context.Context, in stocks.Instrument) (*stocks.ScreenRow, error)
	Analyze(ctx context.Context, symbol string, force bool) (*stocks.Analysis, error)
	PaperSummary(ctx context.Context) (stocks.PaperSummary, []stocks.PaperTrade)
	PaperOrder(ctx context.Context, o stocks.PaperOrder) (*stocks.PaperTrade, error)
	Technical(ctx context.Context, symbol string) (*stocks.Technical, error)
}

// Journal is where decisions, outcomes and the shortlist are saved
// (implemented by *storage.Storage).
type Journal interface {
	SaveTraderDecision(ctx context.Context, d *storage.TraderDecision) error
	LabelTraderOutcome(ctx context.Context, symbol string, o storage.TraderOutcome) error
	RecentTraderDecisions(ctx context.Context, limit int) ([]storage.TraderDecision, error)
	SaveShortlist(ctx context.Context, rows []storage.ShortlistRow) error
	LoadShortlist(ctx context.Context) ([]storage.ShortlistRow, time.Time, error)
}

type Trader struct {
	Brain   Brain
	Journal Journal
	Limits  Limits
	// Notify sends a Telegram/ntfy message (title, text, link); optional.
	Notify  func(ctx context.Context, title, text, link string) error
	BaseURL string
	Log     *zap.Logger
	Now     func() time.Time

	mu   sync.Mutex // guards st, last, progress
	st   State
	path string
	last map[string]string
	prog string
	// History returns daily candles for evaluation (set from stocks.Service).
	History func(ctx context.Context, symbol string, days int) ([]stocks.Candle, error)
	ev      evalCache
	runMu   sync.Mutex // one job at a time
	active  bool       // FRIDAY_TRADER=on
}

// New builds a trader. dataDir holds its small state file; enabled mirrors
// FRIDAY_TRADER=on — when false the loop never trades.
func New(b Brain, j Journal, dataDir string, enabled bool, log *zap.Logger) *Trader {
	t := &Trader{Brain: b, Journal: j, Limits: DefaultLimits(), Log: log, Now: time.Now, active: enabled, last: map[string]string{}}
	if dataDir != "" {
		t.path = filepath.Join(dataDir, "trader_state.json")
	}
	t.load()
	return t
}

func (t *Trader) now() time.Time { return t.Now() }

var ist = time.FixedZone("IST", 5*3600+1800)

func (t *Trader) Enabled() bool { return t.active }

func (t *Trader) SetPaused(p bool) {
	t.mu.Lock()
	t.st.Paused = p
	if !p {
		t.st.Breaker = false
	}
	t.save()
	t.mu.Unlock()
}

// Run drives the schedule until ctx ends. Nothing happens unless enabled.
func (t *Trader) Run(ctx context.Context) {
	if !t.active {
		t.Log.Info("trader: off (set FRIDAY_TRADER=on to enable)")
		return
	}
	t.Log.Info("trader: started", zap.Bool("paused", t.paused()))
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			t.tick(ctx)
		}
	}
}

func (t *Trader) paused() bool { t.mu.Lock(); defer t.mu.Unlock(); return t.st.Paused }

type slot struct {
	name       string
	from, to   int // minutes since midnight IST
	needMarket bool
	run        func(ctx context.Context) (string, error)
}

func (t *Trader) slots() []slot {
	return []slot{
		{"scan1", 9*60 + 30, 11 * 60, true, t.scan},
		{"scan2", 13*60 + 30, 14*60 + 30, true, t.scan},
		{"review", 15 * 60, 15*60 + 25, true, t.review},
		{"screen", 16*60 + 30, 23 * 60, false, t.screen},
	}
}

func (t *Trader) tick(ctx context.Context) {
	now := t.now().In(ist)
	day := now.Format("2006-01-02")
	min := now.Hour()*60 + now.Minute()
	weekday := now.Weekday() != time.Saturday && now.Weekday() != time.Sunday

	t.mu.Lock()
	if t.st.Day != day {
		t.st.Day, t.st.BuysToday, t.st.DayOpenEquity = day, 0, 0
		t.save()
	}
	t.mu.Unlock()

	if weekday && min >= 9*60+15 && min <= 16*60 {
		t.syncOutcomes(ctx)
	}
	if now.Weekday() == time.Sunday && min >= 18*60 && min < 23*60 {
		t.runOnce(ctx, day+"/weekly", t.weekly)
	}
	if !weekday || t.paused() {
		return
	}
	for _, s := range t.slots() {
		if min < s.from || min > s.to || (s.needMarket && !alerts.MarketOpen(now)) {
			continue
		}
		t.runOnce(ctx, day+"/"+s.name, s.run)
	}
}

// runOnce runs a job at most once per key, one job at a time.
func (t *Trader) runOnce(ctx context.Context, key string, fn func(context.Context) (string, error)) {
	t.mu.Lock()
	_, done := t.st.Done[key]
	t.mu.Unlock()
	if done || !t.runMu.TryLock() {
		return
	}
	defer t.runMu.Unlock()
	res, err := fn(ctx)
	if err != nil {
		res = "error: " + err.Error()
		t.Log.Warn("trader: job failed", zap.String("job", key), zap.Error(err))
	}
	t.mu.Lock()
	t.st.Done[key] = res
	t.last[key[strings.Index(key, "/")+1:]] = t.now().In(ist).Format("2 Jan 15:04") + " — " + res
	t.save()
	t.mu.Unlock()
}

// RunNow starts a job (scan | review | screen | weekly) in the background and
// returns immediately; progress and the result show up in Status. scan/review
// only run while the market is open unless force is set (then they use the last
// close prices — handy for testing).
func (t *Trader) RunNow(job string, force bool) error {
	var fn func(context.Context) (string, error)
	needMarket := false
	switch job {
	case "scan":
		fn, needMarket = t.scan, true
	case "review":
		fn, needMarket = t.review, true
	case "screen":
		fn = t.screen
	case "weekly":
		fn = t.weekly
	default:
		return fmt.Errorf("unknown job %q (use scan, review, screen or weekly)", job)
	}
	if needMarket && !force && !alerts.MarketOpen(t.now()) {
		return fmt.Errorf("the market is closed — %s only runs during NSE hours (use force=1 to test on last close prices)", job)
	}
	if !t.runMu.TryLock() {
		return fmt.Errorf("another trader job is already running")
	}
	go func() {
		defer t.runMu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		res, err := fn(ctx)
		r := res
		if err != nil {
			r = "error: " + err.Error()
			t.Log.Warn("trader: manual job failed", zap.String("job", job), zap.Error(err))
		}
		t.mu.Lock()
		t.last[job+" (manual)"] = t.now().In(ist).Format("2 Jan 15:04") + " — " + r
		t.mu.Unlock()
	}()
	return nil
}

func (t *Trader) guardState(sum stocks.PaperSummary) GuardState {
	t.mu.Lock()
	defer t.mu.Unlock()
	return GuardState{Paused: t.st.Paused, OpenPositions: len(sum.Positions), BuysToday: t.st.BuysToday,
		Equity: sum.Equity, DayOpenEquity: t.st.DayOpenEquity, StartingCash: sum.StartingCash}
}

func (t *Trader) ensureDayOpen(equity float64) {
	t.mu.Lock()
	if t.st.DayOpenEquity == 0 {
		t.st.DayOpenEquity = equity
		t.save()
	}
	t.mu.Unlock()
}

// ── scan: look for new buys ───────────────────────────────────────────────

func (t *Trader) scan(ctx context.Context) (string, error) {
	sum, _ := t.Brain.PaperSummary(ctx)
	t.ensureDayOpen(sum.Equity)

	gs := t.guardState(sum)
	if t.Limits.Breaker(gs) {
		t.mu.Lock()
		first := !t.st.Breaker
		t.st.Paused, t.st.Breaker = true, true
		t.save()
		t.mu.Unlock()
		if first {
			t.notify(ctx, "Friday AI trader paused", fmt.Sprintf("Equity %s is more than %.0f%% below your starting capital. The AI trader has paused itself; resume it from the Paper tab when you're ready.", inr(sum.Equity), t.Limits.DrawdownPct), "/stocks")
		}
		return "drawdown breaker tripped — paused", nil
	}
	if ok, why := t.Limits.CanBuy(gs); !ok {
		t.record(ctx, &storage.TraderDecision{Symbol: "-", Action: "blocked", GuardReason: why})
		return "no new buys: " + why, nil
	}

	short, at, err := t.Journal.LoadShortlist(ctx)
	if err != nil {
		return "", fmt.Errorf("load shortlist: %w", err)
	}
	if len(short) == 0 || t.now().Sub(at) > 5*24*time.Hour {
		if _, err := t.screen(ctx); err != nil {
			return "", fmt.Errorf("no shortlist and the screen failed: %w", err)
		}
		if short, _, err = t.Journal.LoadShortlist(ctx); err != nil || len(short) == 0 {
			return "", fmt.Errorf("shortlist is empty")
		}
	}

	held := map[string]bool{}
	for _, p := range sum.Positions {
		held[p.Symbol] = true
	}
	t.mu.Lock()
	var cands []storage.ShortlistRow
	for _, r := range short {
		if held[r.Symbol] {
			continue
		}
		if ts, ok := t.st.StoppedOut[r.Symbol]; ok && t.now().Sub(ts) < 3*24*time.Hour {
			continue
		}
		cands = append(cands, r)
		if len(cands) >= t.Limits.Candidates {
			break
		}
	}
	t.mu.Unlock()

	bought, looked := 0, 0
	for _, c := range cands {
		gs = t.guardState(sum)
		if ok, why := t.Limits.CanBuy(gs); !ok {
			t.record(ctx, &storage.TraderDecision{Symbol: c.Symbol, Action: "blocked", GuardReason: why})
			break
		}
		a, err := t.analyze(ctx, c.Symbol)
		looked++
		if err != nil {
			t.record(ctx, &storage.TraderDecision{Symbol: c.Symbol, Action: "skip", GuardReason: "analysis failed: " + err.Error()})
			continue
		}
		d := decisionFrom(a)
		if ok, why := t.Limits.Qualifies(a); !ok {
			d.Action, d.GuardReason = "hold", why
			t.record(ctx, d)
			continue
		}
		o := stocks.PaperOrder{Symbol: c.Symbol, Name: a.Name, Side: "BUY", Source: "ai",
			Note: fmt.Sprintf("AI %s, confidence %.0f%%: %s", a.FinalSignal, a.AI.Confidence*100, firstOf(a.AI.Reasons))}
		if a.AI.StopLoss > 0 && a.Technical != nil && a.AI.StopLoss < a.Technical.Price {
			o.StopLoss, o.Target = a.AI.StopLoss, a.AI.Target
		}
		tr, err := t.Brain.PaperOrder(ctx, o)
		if err != nil {
			d.Action, d.GuardReason = "blocked", "order rejected: "+err.Error()
			t.record(ctx, d)
			continue
		}
		d.Action, d.Price, d.Qty = "buy", tr.Price, tr.Qty
		t.record(ctx, d)
		t.mu.Lock()
		t.st.BuysToday++
		t.save()
		t.mu.Unlock()
		bought++
		t.notify(ctx, "Friday AI bought "+tr.Symbol,
			fmt.Sprintf("🟢 Bought %d × %s at %s (%s)\nStop %s · Target %s · confidence %.0f%%\nWhy: %s",
				tr.Qty, tr.Symbol, inr(tr.Price), inr(tr.Value), inr(o.StopLoss), inr(o.Target), a.AI.Confidence*100, firstOf(a.AI.Reasons)), "/stocks")
		sum, _ = t.Brain.PaperSummary(ctx)
	}
	return fmt.Sprintf("analysed %d, bought %d", looked, bought), nil
}

// ── review: sell what the AI no longer likes ──────────────────────────────

func (t *Trader) review(ctx context.Context) (string, error) {
	sum, _ := t.Brain.PaperSummary(ctx)
	sold, kept := 0, 0
	for _, p := range sum.Positions {
		held := TradingDaysSince(p.OpenedAt.In(ist), t.now().In(ist))
		timeStop := held >= t.Limits.MaxHoldDays
		a, err := t.analyze(ctx, p.Symbol)
		var d *storage.TraderDecision
		if err != nil {
			d = &storage.TraderDecision{Symbol: p.Symbol, Action: "skip", GuardReason: "analysis failed: " + err.Error()}
		} else {
			d = decisionFrom(a)
		}
		sellSignal := a != nil && (a.FinalSignal == "SELL" || a.FinalSignal == "STRONG SELL")
		if !sellSignal && !timeStop {
			if err == nil {
				d.Action, d.GuardReason = "hold", fmt.Sprintf("keeping %s: signal %s, held %d trading days", p.Symbol, a.FinalSignal, held)
			}
			t.record(ctx, d)
			kept++
			continue
		}
		src, why := "ai", "AI signal turned "+func() string {
			if a != nil {
				return a.FinalSignal
			}
			return "negative"
		}()
		if timeStop && !sellSignal {
			src, why = "time-stop", fmt.Sprintf("held %d trading days (limit %d)", held, t.Limits.MaxHoldDays)
		}
		tr, err := t.Brain.PaperOrder(ctx, stocks.PaperOrder{Symbol: p.Symbol, Side: "SELL", Source: src, Note: why})
		if err != nil {
			d.Action, d.GuardReason = "blocked", "sell rejected: "+err.Error()
			t.record(ctx, d)
			continue
		}
		d.Action, d.Price, d.Qty, d.GuardReason = "sell", tr.Price, tr.Qty, why
		t.record(ctx, d)
		sold++
		icon := "🔴"
		if tr.Realised >= 0 {
			icon = "🟢"
		}
		t.notify(ctx, "Friday AI sold "+tr.Symbol,
			fmt.Sprintf("%s Sold %d × %s at %s — P&L %s\nWhy: %s", icon, tr.Qty, tr.Symbol, inr(tr.Price), inr(tr.Realised), why), "/stocks")
	}
	return fmt.Sprintf("reviewed %d positions, sold %d, kept %d", len(sum.Positions), sold, kept), nil
}

// ── screen: shortlist the whole market without any LLM ────────────────────

func (t *Trader) setProgress(s string) { t.mu.Lock(); t.prog = s; t.mu.Unlock() }

func (t *Trader) screen(ctx context.Context) (string, error) {
	uni := t.Brain.Universe()
	var cand []stocks.Instrument
	for _, in := range uni {
		if in.Series == "BE" { // trade-to-trade segment: illiquid, skip
			continue
		}
		cand = append(cand, in)
	}
	if len(cand) == 0 {
		return "", fmt.Errorf("instrument master not loaded yet")
	}
	t.setProgress(fmt.Sprintf("screening 0/%d", len(cand)))
	defer t.setProgress("")

	var (
		mu     sync.Mutex
		rows   []*stocks.ScreenRow
		fails  int
		done   int
		wg     sync.WaitGroup
		feed   = make(chan stocks.Instrument)
		failed int
	)
	for w := 0; w < 3; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for in := range feed {
				cctx, cancel := context.WithTimeout(ctx, 25*time.Second)
				r, err := t.Brain.Screen(cctx, in)
				cancel()
				mu.Lock()
				done++
				if err != nil {
					fails++
				} else if r.Price >= t.Limits.MinPrice && r.TradedValue >= t.Limits.MinTradedValue {
					rows = append(rows, r)
				}
				n := done
				mu.Unlock()
				if n%100 == 0 {
					t.setProgress(fmt.Sprintf("screening %d/%d", n, len(cand)))
				}
				time.Sleep(120 * time.Millisecond) // stay inside Upstox rate limits
			}
		}()
	}
	for _, in := range cand {
		select {
		case feed <- in:
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			break
		}
	}
	close(feed)
	wg.Wait()
	failed = fails
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if failed*10 > len(cand)*8 { // >80% failed: data source is down — keep yesterday's list
		return "", fmt.Errorf("%d of %d price lookups failed; kept the previous shortlist", failed, len(cand))
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Score != rows[j].Score {
			return rows[i].Score > rows[j].Score
		}
		return rows[i].TradedValue > rows[j].TradedValue
	})
	if len(rows) > t.Limits.ShortlistSize {
		rows = rows[:t.Limits.ShortlistSize]
	}
	out := make([]storage.ShortlistRow, len(rows))
	for i, r := range rows {
		out[i] = storage.ShortlistRow{Symbol: r.Symbol, Name: r.Name, Rank: i + 1, Score: r.Score, Price: r.Price, TradedValue: r.TradedValue}
	}
	if err := t.Journal.SaveShortlist(ctx, out); err != nil {
		return "", fmt.Errorf("save shortlist: %w", err)
	}
	return fmt.Sprintf("screened %d stocks, shortlisted %d (%d lookups failed)", len(cand), len(out), failed), nil
}

// ── outcomes ──────────────────────────────────────────────────────────────

// syncOutcomes labels each AI buy with how it ended, whatever closed it
// (AI sell, stop-loss, target, time stop or the user).
func (t *Trader) syncOutcomes(ctx context.Context) {
	sum, _ := t.Brain.PaperSummary(ctx)
	t.mu.Lock()
	wm := t.st.LastSellID
	t.mu.Unlock()
	var sells []stocks.PaperTrade
	for _, tr := range sum.Trades {
		if tr.Side == "SELL" && tr.ID > wm {
			sells = append(sells, tr)
		}
	}
	if len(sells) == 0 {
		return
	}
	sort.Slice(sells, func(i, j int) bool { return sells[i].ID < sells[j].ID })
	for _, tr := range sells {
		cost := tr.Value - tr.Realised
		pct := 0.0
		if cost > 0 {
			pct = tr.Realised / cost * 100
		}
		_ = t.Journal.LabelTraderOutcome(ctx, tr.Symbol, storage.TraderOutcome{PnL: tr.Realised, Pct: pct, Reason: tr.Source, At: tr.Time})
		t.mu.Lock()
		if tr.Source == "stop-loss" {
			t.st.StoppedOut[tr.Symbol] = tr.Time
		}
		if tr.ID > t.st.LastSellID {
			t.st.LastSellID = tr.ID
		}
		t.mu.Unlock()
	}
	t.mu.Lock()
	t.save()
	t.mu.Unlock()
}

// ── weekly summary ────────────────────────────────────────────────────────

func (t *Trader) weekly(ctx context.Context) (string, error) {
	sum, _ := t.Brain.PaperSummary(ctx)
	decs, _ := t.Journal.RecentTraderDecisions(ctx, 500)
	cut := t.now().Add(-7 * 24 * time.Hour)
	var buys, sells, holds int
	var wins, closed int
	var pnl float64
	for _, d := range decs {
		if d.TS.Before(cut) {
			continue
		}
		switch d.Action {
		case "buy":
			buys++
		case "sell":
			sells++
		case "hold":
			holds++
		}
		if d.ClosedAt != nil && d.ClosedAt.After(cut) && d.OutcomePnL != nil {
			closed++
			pnl += *d.OutcomePnL
			if *d.OutcomePnL > 0 {
				wins++
			}
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "📊 AI trader — week in review\nEquity %s (%+.2f%% since you started)\n", inr(sum.Equity), sum.TotalPnLPct)
	fmt.Fprintf(&b, "This week: %d buys, %d AI sells, %d considered-and-passed\n", buys, sells, holds)
	if closed > 0 {
		fmt.Fprintf(&b, "Closed AI trades: %d, %d winners (%.0f%%), P&L %s\n", closed, wins, float64(wins)/float64(closed)*100, inr(pnl))
	}
	if tech, err := t.Brain.Technical(ctx, "NIFTYBEES"); err == nil {
		fmt.Fprintf(&b, "For comparison, the Nifty 50 ETF moved %+.1f%% over the last month.", tech.Return1M)
	}
	t.notify(ctx, "Friday AI trader — weekly report", b.String(), "/stocks")
	return "weekly report sent", nil
}

// analyze runs a fresh analysis, retrying once if the AI call failed (the
// service reports that as a missing AI view, not an error).
func (t *Trader) analyze(ctx context.Context, symbol string) (*stocks.Analysis, error) {
	a, err := t.Brain.Analyze(ctx, symbol, true)
	if err == nil && a != nil && a.AI == nil {
		select {
		case <-time.After(3 * time.Second):
		case <-ctx.Done():
			return a, nil
		}
		if a2, err2 := t.Brain.Analyze(ctx, symbol, true); err2 == nil && a2 != nil {
			a = a2
		}
	}
	return a, err
}

// ── helpers ───────────────────────────────────────────────────────────────

func (t *Trader) record(ctx context.Context, d *storage.TraderDecision) {
	if err := t.Journal.SaveTraderDecision(ctx, d); err != nil {
		t.Log.Warn("trader: journal write failed", zap.String("symbol", d.Symbol), zap.Error(err))
	}
}

func (t *Trader) notify(ctx context.Context, title, text, link string) {
	if t.Notify == nil {
		return
	}
	if link != "" && strings.HasPrefix(link, "/") {
		link = strings.TrimRight(t.BaseURL, "/") + link
	}
	if err := t.Notify(ctx, title, text, link); err != nil {
		t.Log.Warn("trader: notify failed", zap.Error(err))
	}
}

// decisionFrom captures everything the AI saw and said.
func decisionFrom(a *stocks.Analysis) *storage.TraderDecision {
	d := &storage.TraderDecision{Symbol: a.Symbol, Signal: a.FinalSignal, CombinedScore: a.CombinedScore, Model: a.Model}
	if a.Technical != nil {
		d.Price = a.Technical.Price
	}
	inputs := map[string]any{"technical": a.Technical, "news": a.News, "gate_notes": a.GateNotes, "risk_reward": a.RiskReward, "ai": a.AI}
	d.Inputs, _ = json.Marshal(inputs)
	if a.AI != nil {
		d.Confidence = a.AI.Confidence
		d.Reasons = append(append([]string{}, a.AI.Reasons...), a.GateNotes...)
		d.Prompt, d.Response = a.AI.Prompt, a.AI.Raw
	} else {
		d.Reasons = a.GateNotes
	}
	return d
}

func firstOf(s []string) string {
	if len(s) == 0 {
		return "(no reason given)"
	}
	return s[0]
}

func inr(v float64) string { return fmt.Sprintf("₹%.2f", v) }

// Status is what the UI shows.
type Status struct {
	Enabled       bool                     `json:"enabled"` // FRIDAY_TRADER=on
	Paused        bool                     `json:"paused"`
	Breaker       bool                     `json:"breaker_tripped"`
	Limits        Limits                   `json:"limits"`
	BuysToday     int                      `json:"buys_today"`
	DayOpenEquity float64                  `json:"day_open_equity"`
	Progress      string                   `json:"progress,omitempty"`
	LastRuns      map[string]string        `json:"last_runs"`
	ShortlistSize int                      `json:"shortlist_size"`
	ShortlistAt   *time.Time               `json:"shortlist_at,omitempty"`
	Top           []storage.ShortlistRow   `json:"shortlist_top"`
	Decisions     []storage.TraderDecision `json:"decisions"`
}

func (t *Trader) Status(ctx context.Context) Status {
	t.mu.Lock()
	s := Status{Enabled: t.active, Paused: t.st.Paused, Breaker: t.st.Breaker, Limits: t.Limits, BuysToday: t.st.BuysToday,
		DayOpenEquity: t.st.DayOpenEquity, Progress: t.prog, LastRuns: map[string]string{}}
	for k, v := range t.last {
		s.LastRuns[k] = v
	}
	t.mu.Unlock()
	if short, at, err := t.Journal.LoadShortlist(ctx); err == nil {
		s.ShortlistSize = len(short)
		if len(short) > 0 {
			s.ShortlistAt = &at
			n := min(10, len(short))
			s.Top = short[:n]
		}
	}
	s.Decisions, _ = t.Journal.RecentTraderDecisions(ctx, 40)
	return s
}
