package intraday

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/raghulr/voice-research-assistant/internal/storage"
)

// Journal is where decisions and outcomes are saved (*storage.Storage).
type Journal interface {
	SaveIntradayDecision(ctx context.Context, d *storage.IntradayDecision) error
	LabelIntradayOutcome(ctx context.Context, id uuid.UUID, o storage.IntradayOutcome) error
	RecentIntradayDecisions(ctx context.Context, limit int, since time.Time) ([]storage.IntradayDecision, error)
	SaveIntradayDaily(ctx context.Context, day string, summary any, note string) error
}

type persisted struct {
	Paused    bool              `json:"paused"`
	PauseWhy  string            `json:"pause_why,omitempty"`
	Day       string            `json:"day"`
	Halted    string            `json:"halted,omitempty"` // reason; cleared on a new day
	Watchlist []WLItem          `json:"watchlist"`
	WatchDay  string            `json:"watch_day"`
	Note      string            `json:"premarket_note,omitempty"`
	Regime    RegimeReading     `json:"regime"`
	Done      map[string]string `json:"done"`    // job -> day it last ran
	Rejects   map[string]int    `json:"rejects"` // symbol -> rejected today
	PrevClose float64           `json:"index_prev_close"`
	// Seen survives a restart so a bar that was already examined today is not
	// examined (and traded) twice.
	Seen           []string `json:"seen,omitempty"`
	Events         []string `json:"events,omitempty"` // today's exclusions, data gaps and failed jobs
	ReviewNotified bool     `json:"review_notified,omitempty"`
}

// Intraday is the intraday paper trader.
type Intraday struct {
	Market  Market
	LLM     LLM
	Journal Journal
	Book    *Book
	// Shadow is the hypothetical rules-only book (nil = off). Never real paper money.
	Shadow *Book
	// History serves past candles for backtests (nil = backtests unavailable).
	History History
	// CodeVersion is recorded in every backtest result.
	CodeVersion string
	Limits      Limits
	Costs       Costs
	Notify      func(ctx context.Context, title, text, link string) error
	BaseURL     string
	Log         *zap.Logger
	Now         func() time.Time
	// EventTimes are scheduled high-impact announcements (e.g. RBI policy), IST.
	EventTimes []time.Time

	active   bool
	path     string
	mu       sync.Mutex
	st       persisted
	prog     string
	lastScan string
	seen     map[string]bool    // symbol|bar already examined
	lastPx   map[string]float64 // last known price per held symbol
	fails    int                // consecutive failed price fetches while holding positions
	runMu    sync.Mutex
}

// New builds the trader. enabled mirrors FRIDAY_INTRADAY=on.
func New(m Market, l LLM, j Journal, b *Book, dataDir string, enabled bool, log *zap.Logger) *Intraday {
	t := &Intraday{Market: m, LLM: l, Journal: j, Book: b, Limits: DefaultLimits(), Costs: DefaultCosts(), Log: log, Now: time.Now,
		active: enabled, seen: map[string]bool{}, lastPx: map[string]float64{}}
	t.st.Done, t.st.Rejects = map[string]string{}, map[string]int{}
	if dataDir != "" {
		t.path = filepath.Join(dataDir, "intraday_state.json")
		if raw, err := os.ReadFile(t.path); err == nil {
			_ = json.Unmarshal(raw, &t.st)
		}
		if t.st.Done == nil {
			t.st.Done = map[string]string{}
		}
		if t.st.Rejects == nil {
			t.st.Rejects = map[string]int{}
		}
	}
	return t
}

func (t *Intraday) Enabled() bool  { return t.active }
func (t *Intraday) now() time.Time { return t.Now().In(IST) }
func (t *Intraday) save() {
	if t.path == "" {
		return
	}
	raw, _ := json.MarshalIndent(t.st, "", " ")
	_ = os.MkdirAll(filepath.Dir(t.path), 0o755)
	_ = os.WriteFile(t.path, raw, 0o600)
}

func (t *Intraday) logf(msg string, f ...zap.Field) {
	if t.Log != nil {
		t.Log.Info("intraday: "+msg, f...)
	}
}

func (t *Intraday) notify(ctx context.Context, title, text string) {
	if t.Notify == nil {
		return
	}
	link := ""
	if t.BaseURL != "" {
		link = t.BaseURL + "/stocks"
	}
	_ = t.Notify(ctx, title, text, link)
}

// rollDay clears per-day state when the date changes.
func (t *Intraday) rollDay() {
	day := t.now().Format("2006-01-02")
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.st.Day != day {
		t.st.Day, t.st.Halted = day, ""
		t.st.Rejects = map[string]int{}
		t.st.PrevClose = 0
		t.st.Seen, t.st.Events = nil, nil
		t.seen = map[string]bool{}
		t.fails = 0
		t.save()
		return
	}
	// Same day after a restart: bars already examined stay examined, so a
	// scan can never run (and trade) twice.
	if len(t.seen) == 0 {
		for _, k := range t.st.Seen {
			t.seen[k] = true
		}
	}
}

// SetPaused is the operator's pause / resume. Resuming clears a drawdown halt.
func (t *Intraday) SetPaused(p bool) {
	t.mu.Lock()
	t.st.Paused = p
	if !p {
		t.st.PauseWhy, t.st.Halted = "", ""
	}
	t.save()
	t.mu.Unlock()
}

// Run drives the schedule until ctx ends. Nothing happens unless enabled.
func (t *Intraday) Run(ctx context.Context) {
	if !t.active {
		if t.Log != nil {
			t.Log.Info("intraday: off (set FRIDAY_INTRADAY=on to enable)")
		}
		return
	}
	if t.Log != nil {
		t.Log.Info("intraday: started", zap.Bool("paused", t.paused()))
	}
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

func (t *Intraday) paused() bool { t.mu.Lock(); defer t.mu.Unlock(); return t.st.Paused }

func (t *Intraday) doneToday(job string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.st.Done[job] == t.now().Format("2006-01-02")
}

func (t *Intraday) markDone(job string) {
	t.mu.Lock()
	t.st.Done[job] = t.now().Format("2006-01-02")
	t.save()
	t.mu.Unlock()
}

func (t *Intraday) tick(ctx context.Context) {
	if !t.runMu.TryLock() {
		return
	}
	defer t.runMu.Unlock()
	now := t.now()
	if wd := now.Weekday(); wd == time.Saturday || wd == time.Sunday {
		return
	}
	t.rollDay()
	m := now.Hour()*60 + now.Minute()
	l := t.Limits
	switch {
	case m >= l.PremarketFrom && m < l.ObserveFrom && !t.doneToday("premarket"):
		t.markDone("premarket")
		t.premarket(ctx)
	case m >= l.ObserveFrom && m < l.SquareOffAt:
		if len(t.Book.Positions()) > 0 {
			t.manage(ctx)
		}
		if !t.paused() && (l.WindowAt(now) == WinEntry || l.WindowAt(now) == WinObserve) {
			t.scan(ctx, false)
		}
	}
	if m >= l.SquareOffAt && m < l.SummaryAt+60 && len(t.Book.Positions()) > 0 {
		t.squareOff(ctx, "square-off", "end-of-day square-off")
	}
	if m >= l.SummaryAt && m < l.SummaryAt+120 && !t.doneToday("summary") {
		t.markDone("summary")
		t.summary(ctx)
	}
}

// ResetCapital wipes the intraday paper account and sets new capital. Only
// the operator can call this (never the trader itself); refused while open.
func (t *Intraday) ResetCapital(capital float64) error {
	if len(t.Book.Positions()) > 0 {
		return fmt.Errorf("close the open positions first (use the kill switch)")
	}
	if err := t.Book.Reset(capital); err != nil {
		return err
	}
	if t.Shadow != nil { // the hypothetical book must start from the same capital
		return t.Shadow.Reset(capital)
	}
	return nil
}

// RunNow runs a job in the background: premarket | scan | manage | squareoff | summary.
func (t *Intraday) RunNow(job string, force bool) error {
	if !t.active {
		return fmt.Errorf("the intraday trader is switched off on this server (set FRIDAY_INTRADAY=on)")
	}
	run := map[string]func(context.Context){
		"premarket": t.premarket,
		"scan":      func(c context.Context) { t.scan(c, force) },
		"manage":    t.manage,
		"squareoff": func(c context.Context) { t.squareOff(c, "square-off", "manual square-off") },
		"summary":   t.summary,
	}[job]
	if run == nil {
		return fmt.Errorf("unknown job %q (premarket, scan, manage, squareoff, summary)", job)
	}
	if !t.runMu.TryLock() {
		return fmt.Errorf("another intraday job is running")
	}
	go func() {
		defer t.runMu.Unlock()
		t.rollDay()
		run(context.Background())
	}()
	return nil
}

func (t *Intraday) setProg(s string) { t.mu.Lock(); t.prog = s; t.mu.Unlock() }

// ── pre-market ──────────────────────────────────────────────────────────

func (t *Intraday) premarket(ctx context.Context) {
	t.setProg("building today's watchlist…")
	defer t.setProg("")
	var skipped []string
	wl := BuildWatchlist(ctx, t.Market, 100, 50, 20, func(s string) { skipped = append(skipped, s) })
	note := fmt.Sprintf("Watchlist %d stocks (liquid, ₹50+, ATR 1–4%%). Spread, ASM/GSM and circuit lists are not available from the data feed, so large caps only.", len(wl))
	if len(wl) < 10 {
		note += " Fewer than 10 passed the filters: trading only these."
	}
	if len(skipped) > 0 {
		note += " Skipped for events: " + strings.Join(skipped, "; ") + "."
	}
	for _, s := range skipped {
		t.event("premarket exclusion: " + s)
	}
	if len(wl) == 0 {
		t.event("premarket: watchlist is empty (no data or nothing passed the filters)")
	}
	var prev float64
	if d, err := t.Market.Daily(ctx, IndexSymbol, 10); err == nil && len(d) > 0 {
		for i := len(d) - 1; i >= 0; i-- {
			if d[i].Time.In(IST).Format("2006-01-02") < t.now().Format("2006-01-02") {
				prev = d[i].Close
				break
			}
		}
	}
	t.mu.Lock()
	t.st.Watchlist, t.st.WatchDay, t.st.Note, t.st.PrevClose = wl, t.now().Format("2006-01-02"), note, prev
	t.save()
	t.mu.Unlock()
	names := make([]string, 0, len(wl))
	for _, w := range wl {
		names = append(names, w.Symbol)
	}
	t.notify(ctx, "Intraday: watchlist ready", fmt.Sprintf("%d stocks: %s", len(wl), strings.Join(names, ", ")))
}

// ── helpers ─────────────────────────────────────────────────────────────

// lastPrice is the newest 1-minute close (the forming bar counts: it is the
// freshest price). ok=false when the feed has nothing from the last 3 minutes.
func (t *Intraday) lastPrice(ctx context.Context, sym string) (float64, []Candle, bool) {
	bars, err := t.Market.Intraday(ctx, sym, 1)
	if err != nil || len(bars) == 0 {
		return 0, nil, false
	}
	bars = sessionOnly(bars, t.now())
	if len(bars) == 0 {
		return 0, nil, false
	}
	last := bars[len(bars)-1]
	if t.now().Sub(last.Time) > 4*time.Minute && t.Limits.WindowAt(t.now()) != WinClosed {
		return last.Close, bars, false // stale
	}
	return last.Close, bars, true
}

func (t *Intraday) prices() map[string]float64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := map[string]float64{}
	for k, v := range t.lastPx {
		out[k] = v
	}
	return out
}

func (t *Intraday) setPx(sym string, px float64) { t.mu.Lock(); t.lastPx[sym] = px; t.mu.Unlock() }

func (t *Intraday) dayState(now time.Time) State { return t.dayStateFor(t.Book, now) }

// dayStateFor is the account situation of a book (the paper book or the shadow one).
func (t *Intraday) dayStateFor(bk *Book, now time.Time) State {
	prices := t.prices()
	ds := bk.Day(now)
	capital := bk.DayStartEquity(now)
	var unreal float64
	var open []OpenPos
	for _, p := range bk.Positions() {
		px := prices[p.Symbol]
		if px == 0 {
			px = p.Entry
		}
		if p.Side == SideShort {
			unreal += (p.Entry - px) * float64(p.Qty)
		} else {
			unreal += (px - p.Entry) * float64(p.Qty)
		}
		open = append(open, OpenPos{p.Symbol, px * float64(p.Qty)})
	}
	t.mu.Lock()
	halted, paused, reg := t.st.Halted, t.st.Paused, t.st.Regime.Regime
	t.mu.Unlock()
	eq := bk.Equity(prices)
	peak := math.Max(bk.Peak(), eq)
	return State{Now: now, Capital: capital, Positions: open, EntriesToday: ds.Entries, ConsecLosses: ds.ConsecLosses,
		DayPnL: ds.RealisedNet + unreal, Peak: peak, Equity: eq, Paused: paused, Halted: halted, Regime: reg}
}

func (t *Intraday) save1(ctx context.Context, d *storage.IntradayDecision) {
	if t.Journal == nil {
		return
	}
	if err := t.Journal.SaveIntradayDecision(ctx, d); err != nil && t.Log != nil {
		t.Log.Warn("intraday: could not save decision", zap.Error(err))
	}
}

// ── scanning and entries ───────────────────────────────────────────────

func (t *Intraday) scan(ctx context.Context, force bool) {
	now := t.now()
	t.setProg("scanning…")
	defer t.setProg("")
	say := func(s string) { t.mu.Lock(); t.lastScan = now.Format("15:04") + " " + s; t.mu.Unlock() }
	defer t.persistSeen()

	idx, err := t.Market.Intraday(ctx, IndexSymbol, 5)
	if err != nil {
		say("index data error: " + err.Error())
		t.event("scan failed: index data error")
		return
	}
	idx = completed(sessionOnly(idx, now), 5, now)
	if len(idx) == 0 {
		say("no index bars yet (market closed or not open)")
		return
	}
	barKey := idx[len(idx)-1].Time.Format("15:04")
	if !force && t.seenKey("scan|"+barKey) {
		return
	}
	t.markSeen("scan|" + barKey)
	stale := now.Sub(idx[len(idx)-1].Time.Add(5*time.Minute)) > 6*time.Minute
	if stale {
		t.event(fmt.Sprintf("%s stale index data: last bar %s", now.Format("15:04"), idx[len(idx)-1].Time.In(IST).Format("15:04")))
	}

	t.mu.Lock()
	prev, wl := t.st.PrevClose, append([]WLItem(nil), t.st.Watchlist...)
	t.mu.Unlock()
	soon := false
	for _, e := range t.EventTimes {
		if d := e.Sub(now); d > 0 && d <= 30*time.Minute {
			soon = true
		}
	}
	reg := ClassifyRegime(idx, prev, soon, now)
	t.mu.Lock()
	t.st.Regime = reg
	t.save()
	t.mu.Unlock()

	if t.Limits.WindowAt(now) != WinEntry {
		say(fmt.Sprintf("regime %s; outside the entry window (%s)", reg.Regime, t.Limits.WindowAt(now)))
		return
	}
	if len(wl) == 0 {
		say("watchlist is empty (run premarket)")
		return
	}
	if reg.Regime != RegimeTrending {
		say(fmt.Sprintf("regime %s (%s): no entries", reg.Regime, reg.Why))
		return
	}
	st := t.dayState(now)
	st.StaleData = stale
	if st.Paused || st.Halted != "" || stale {
		say("not trading: paused/halted/stale data")
		return
	}

	held := map[string]bool{}
	for _, p := range t.Book.Positions() {
		held[p.Symbol] = true
	}
	type cand struct {
		s    *Setup
		bars []Candle
	}
	var cands []cand
	var scanned int
	for _, w := range wl {
		if held[w.Symbol] || ctx.Err() != nil {
			continue
		}
		bars, err := t.Market.Intraday(ctx, w.Symbol, 5)
		if err != nil {
			continue
		}
		scanned++
		bars = completed(sessionOnly(bars, now), 5, now)
		if len(bars) < 5 {
			continue
		}
		key := w.Symbol + "|" + bars[len(bars)-1].Time.Format("15:04")
		if !force && t.seenKey(key) {
			continue
		}
		t.markSeen(key)
		if s, _ := FindORB(w.Symbol, bars, reg.Direction, t.Limits.MinVolumeMultiple); s != nil {
			s.Name = w.Name
			cands = append(cands, cand{s, bars})
		}
		time.Sleep(80 * time.Millisecond)
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].s.VolMult > cands[j].s.VolMult })
	if len(cands) > 3 {
		cands = cands[:3]
	}
	say(fmt.Sprintf("regime trending (%s); scanned %d, %d setup(s)", reg.Direction, scanned, len(cands)))
	for _, c := range cands {
		t.consider(ctx, c.s, c.bars, reg)
	}
}

func (t *Intraday) seenKey(k string) bool { t.mu.Lock(); defer t.mu.Unlock(); return t.seen[k] }
func (t *Intraday) markSeen(k string)     { t.mu.Lock(); t.seen[k] = true; t.mu.Unlock() }

func actionFor(side string) string {
	if side == SideShort {
		return "SELL_SHORT"
	}
	return "BUY"
}

// consider runs one candidate through sizing, the guard, the model and, if
// everything agrees, fills a paper order.
func (t *Intraday) consider(ctx context.Context, s *Setup, bars []Candle, reg RegimeReading) {
	now := t.now()
	st := t.dayState(now)
	t.mu.Lock()
	st.SymbolRejects = t.st.Rejects[s.Symbol]
	t.mu.Unlock()

	qty := t.Limits.Size(st, s.Entry, s.Stop)
	prop := Proposal{Symbol: s.Symbol, Side: s.Side, Entry: s.Entry, Stop: s.Stop, Target: s.Target, Qty: qty}
	passed, failed := t.Limits.Validate(prop, st, t.Costs)
	cost := t.Costs.Estimate(s.Side, qty, s.Entry, s.Target, t.Limits.SlippagePct)
	risk := math.Abs(s.Entry-s.Stop) * float64(qty)
	rr := 0.0
	if risk+cost > 0 {
		rr = (math.Abs(s.Target-s.Entry)*float64(qty) - cost) / (risk + cost)
	}
	d := &storage.IntradayDecision{ID: uuid.New(), TS: now, Symbol: s.Symbol, Side: s.Side, Setup: s.Setup, Regime: reg.Regime,
		Entry: s.Entry, StopLoss: s.Stop, Target: s.Target, Qty: qty, RiskRupees: round2(risk), RewardRisk: round2(rr),
		EstCosts: round2(cost), ChecksPassed: passed, ChecksFailed: failed}
	if len(failed) > 0 {
		d.Action, d.Reason = "NO_TRADE", "Code checks failed: "+strings.Join(failed, " | ")
		t.save1(ctx, d)
		return
	}

	// Eligible by code: the hypothetical rules-only portfolio takes it whatever the AI says.
	t.shadowEnter(s, d.ID.String())

	ds := t.dayStateBrief(st)
	b := brief{Now: now.Format("2006-01-02 15:04"), Symbol: "NSE:" + s.Symbol, Setup: s, Qty: qty, RiskRupees: round2(risk), RewardRisk: round2(rr),
		EstCosts: round2(cost), Regime: reg, LastBars: barViews(bars, 8), OpenPositons: ds.open, TradesToday: st.EntriesToday, DayPnL: round2(st.DayPnL)}
	for _, k := range bars {
		b.DayHigh = math.Max(b.DayHigh, k.High)
		if b.DayLow == 0 || k.Low < b.DayLow {
			b.DayLow = k.Low
		}
	}
	dec, prompt, raw, err := Ask(ctx, t.LLM, b)
	d.Prompt, d.Response = prompt, raw
	if t.LLM != nil {
		d.Model = t.LLM.Model()
	}
	if err != nil {
		d.Action, d.Reason = "NO_TRADE", "AI decision unavailable ("+err.Error()+"): staying flat"
		d.ChecksFailed = append(d.ChecksFailed, "ai: "+err.Error())
		t.save1(ctx, d)
		return
	}
	dj, _ := json.Marshal(dec)
	d.Decision, d.Confidence, d.Reason, d.Invalidation = dj, dec.Confidence, dec.Reason, dec.Invalidation
	if dec.Action != actionFor(s.Side) {
		d.Action = "NO_TRADE"
		if dec.Action != "NO_TRADE" {
			d.Reason = fmt.Sprintf("AI answered %s but the candidate was %s: treated as a veto. %s", dec.Action, actionFor(s.Side), dec.Reason)
		}
		d.ChecksFailed = append(d.ChecksFailed, dec.ChecksFailed...)
		t.save1(ctx, d)
		return
	}

	// Fresh price, no chasing.
	px, _, ok := t.lastPrice(ctx, s.Symbol)
	if !ok || px <= 0 {
		d.Action, d.Reason = "NO_TRADE", "no fresh price at entry time: staying flat"
		t.save1(ctx, d)
		return
	}
	if drift := math.Abs(px-s.Entry) / s.Entry * 100; drift > t.Limits.MaxDriftPct {
		d.Action, d.Reason = "NO_TRADE", fmt.Sprintf("price moved %.2f%% from the signal (limit %.2f%%): not chasing", drift, t.Limits.MaxDriftPct)
		t.save1(ctx, d)
		return
	}
	// Re-validate at the live price with fresh state, then fill.
	st = t.dayState(t.now())
	prop.Entry, prop.Qty = px, t.Limits.Size(st, px, s.Stop)
	if _, failed2 := t.Limits.Validate(prop, st, t.Costs); len(failed2) > 0 {
		d.Action, d.Reason, d.ChecksFailed = "NO_TRADE", "Re-check at the live price failed: "+strings.Join(failed2, " | "), failed2
		t.save1(ctx, d)
		return
	}
	tr, err := t.Book.Open(OpenOrder{Symbol: s.Symbol, Name: s.Name, Side: s.Side, Setup: s.Setup, DecisionID: d.ID.String(), Qty: prop.Qty,
		Price: px, Stop: s.Stop, Target: s.Target, ORHigh: s.ORHigh, ORLow: s.ORLow, At: t.now(), Note: dec.Reason})
	if err != nil {
		t.mu.Lock()
		t.st.Rejects[s.Symbol]++
		t.save()
		t.mu.Unlock()
		d.Action, d.Reason = "NO_TRADE", "paper order rejected: "+err.Error()
		t.save1(ctx, d)
		return
	}
	t.setPx(s.Symbol, px)
	d.Action, d.Qty, d.Entry = actionFor(s.Side), prop.Qty, tr.Price
	d.RiskRupees = round2(math.Abs(tr.Price-s.Stop) * float64(prop.Qty))
	t.save1(ctx, d)
	verb := "Bought"
	if s.Side == SideShort {
		verb = "Shorted"
	}
	t.notify(ctx, "Intraday paper trade: "+s.Symbol, fmt.Sprintf("%s %d %s at ₹%.2f · stop ₹%.2f · target ₹%.2f · risk ₹%.0f\n%s", verb, prop.Qty, s.Symbol, tr.Price, s.Stop, s.Target, d.RiskRupees, dec.Reason))
}

type dayBrief struct{ open []string }

func (t *Intraday) dayStateBrief(st State) dayBrief {
	var b dayBrief
	for _, p := range t.Book.Positions() {
		b.open = append(b.open, fmt.Sprintf("%s %s %d @ %.2f", p.Side, p.Symbol, p.Qty, p.Entry))
	}
	return b
}

// ── managing open positions ────────────────────────────────────────────

func (t *Intraday) manage(ctx context.Context) {
	now := t.now()
	win := t.Limits.WindowAt(now)
	for _, p := range t.Book.Positions() {
		px, bars1, ok := t.lastPrice(ctx, p.Symbol)
		if px == 0 {
			t.fails++
			if t.fails == 3 && t.Log != nil {
				t.Log.Warn("intraday: no price for open position", zap.String("symbol", p.Symbol))
				t.event("no price for open position " + p.Symbol + " for 3 checks in a row")
				t.notify(ctx, "Intraday: data problem", fmt.Sprintf("No price for %s for 3 checks in a row. Stops are not being watched; check the feed.", p.Symbol))
			}
			continue
		}
		if ok {
			t.fails = 0
		}
		t.setPx(p.Symbol, px)
		t.managePos(ctx, t.Book, p, bars1, px, win, now)
	}
	t.manageShadow(ctx, win, now)
	t.riskMonitor(ctx)
}

func (t *Intraday) managePos(ctx context.Context, bk *Book, p Position, bars1 []Candle, px float64, win Window, now time.Time) {
	long := p.Side == SideLong
	dir := 1.0
	if !long {
		dir = -1
	}
	risk := p.RiskPerShare()
	if risk <= 0 {
		return
	}
	since := p.OpenedAt.Truncate(time.Minute)
	var hi, lo float64
	first := true
	for _, k := range bars1 {
		if k.Time.Before(since) {
			continue
		}
		if first {
			hi, lo, first = k.High, k.Low, false
		}
		hi, lo = math.Max(hi, k.High), math.Min(lo, k.Low)
	}
	if first {
		hi, lo = px, px
	}
	// 1. Stop first (when a bar touches both, assume the worse), then target.
	if long && lo <= p.Stop || !long && hi >= p.Stop {
		src := "stop-loss"
		if p.Trailing {
			src = "trailing-stop"
		}
		t.closePos(ctx, bk, p, p.Stop, src, fmt.Sprintf("stop ₹%.2f hit", p.Stop))
		return
	}
	if long && hi >= p.Target || !long && lo <= p.Target {
		t.closePos(ctx, bk, p, p.Target, "target", fmt.Sprintf("target ₹%.2f hit", p.Target))
		return
	}
	// 2. Best excursion so far, and the trailing rules.
	fav := (hi - p.Entry) / risk
	if !long {
		fav = (p.Entry - lo) / risk
	}
	trailing := false
	if fav >= 1 {
		be := p.Entry + dir*(t.Costs.RoundTrip(p.Side, p.Qty, p.Entry, p.Entry)/float64(p.Qty)+p.Entry*t.Limits.SlippagePct/100*2)
		if bk.TightenStop(p.Symbol, be) {
			trailing = true
		}
		// trail by the previous completed 5-minute bar once at breakeven
		if b5, err := t.Market.Intraday(ctx, p.Symbol, 5); err == nil {
			b5 = completed(sessionOnly(b5, now), 5, now)
			if n := len(b5); n >= 2 {
				prev := b5[n-1]
				trail := prev.Low
				if !long {
					trail = prev.High
				}
				if long && trail > p.Stop || !long && trail < p.Stop {
					bk.TightenStop(p.Symbol, trail)
				}
			}
		}
		trailing = true
	}
	if win == WinWindDown && (px-p.Entry)*dir > 0 {
		be := p.Entry + dir*(t.Costs.RoundTrip(p.Side, p.Qty, p.Entry, p.Entry)/float64(p.Qty))
		bk.TightenStop(p.Symbol, be)
	}
	bk.Touch(p.Symbol, fav, trailing)
	// 3. Time stop: +0.5R not reached within the time limit.
	if now.Sub(p.OpenedAt) >= time.Duration(t.Limits.TimeStopMinutes)*time.Minute && math.Max(fav, p.MaxFavR) < 0.5 {
		t.closePos(ctx, bk, p, px, "time-stop", fmt.Sprintf("+0.5R not reached within %d minutes", t.Limits.TimeStopMinutes))
		return
	}
	// 4. Signal invalidation: a completed 5-minute bar after entry closes back
	// inside the opening range or on the wrong side of VWAP.
	if p.ORHigh > 0 && p.ORLow > 0 {
		if b5, err := t.Market.Intraday(ctx, p.Symbol, 5); err == nil {
			all := completed(sessionOnly(b5, now), 5, now)
			vs := vwapSeries(all)
			for i, k := range all {
				if k.Time.Before(p.OpenedAt.Truncate(5 * time.Minute).Add(5 * time.Minute)) {
					continue
				}
				if long && (k.Close < p.ORHigh || k.Close < vs[i]) || !long && (k.Close > p.ORLow || k.Close > vs[i]) {
					t.closePos(ctx, bk, p, px, "invalidation", "closed back inside the opening range / wrong side of VWAP")
					return
				}
			}
		}
	}
}

func (t *Intraday) closePos(ctx context.Context, bk *Book, p Position, px float64, source, note string) {
	tr, err := bk.Close(p.Symbol, px, source, note, t.now())
	if err != nil {
		return
	}
	if bk != t.Book { // the hypothetical rules-only portfolio: no alerts, no training labels
		return
	}
	t.mu.Lock()
	delete(t.lastPx, p.Symbol)
	t.mu.Unlock()
	if id, err := uuid.Parse(p.DecisionID); err == nil && t.Journal != nil {
		_ = t.Journal.LabelIntradayOutcome(ctx, id, storage.IntradayOutcome{ExitPrice: tr.Price, Gross: tr.Gross, Costs: tr.Costs,
			Net: tr.Net, R: tr.R, Slippage: tr.Slippage, Reason: source, At: tr.Time})
	}
	icon := "✅"
	if tr.Net < 0 {
		icon = "🔻"
	}
	t.notify(ctx, fmt.Sprintf("Intraday exit: %s %s", p.Symbol, source), fmt.Sprintf("%s Closed %s %d %s at ₹%.2f · net ₹%.0f (%.1fR) after ₹%.0f costs\n%s",
		icon, p.Side, p.Qty, p.Symbol, tr.Price, tr.Net, tr.R, tr.Costs, note))
}

// riskMonitor enforces the daily-loss limit and the drawdown pause.
func (t *Intraday) riskMonitor(ctx context.Context) {
	st := t.dayState(t.now())
	switch {
	case st.Capital > 0 && st.DayPnL <= -st.Capital*t.Limits.DailyLossPct/100:
		t.halt(ctx, "daily loss limit reached", false)
	case st.Peak > 0 && (st.Peak-st.Equity)/st.Peak*100 >= t.Limits.DrawdownPausePct:
		t.halt(ctx, "drawdown limit reached: operator review needed", true)
	}
}

func (t *Intraday) halt(ctx context.Context, why string, pause bool) {
	t.mu.Lock()
	already := t.st.Halted != ""
	t.st.Halted = why
	if pause {
		t.st.Paused, t.st.PauseWhy = true, why
	}
	t.save()
	t.mu.Unlock()
	t.squareOff(ctx, "loss-limit", why)
	if !already {
		t.notify(ctx, "Intraday trading stopped", why+". All positions closed; no more trades today.")
	}
}

// squareOff closes every open position at the latest price.
func (t *Intraday) squareOff(ctx context.Context, source, note string) {
	for _, p := range t.Book.Positions() {
		px, _, _ := t.lastPrice(ctx, p.Symbol)
		if px == 0 {
			t.mu.Lock()
			px = t.lastPx[p.Symbol]
			t.mu.Unlock()
		}
		if px == 0 {
			// No price at all: never invent a fill. The position stays open and
			// the owner is told, so the feed can be checked.
			t.event("square-off: no price for " + p.Symbol + ", position left open")
			t.notify(ctx, "Intraday: cannot square off "+p.Symbol, "No price available for "+p.Symbol+". It is still open in the paper book; no fill was invented. Check the data feed.")
			continue
		}
		t.closePos(ctx, t.Book, p, px, source, note)
	}
	t.squareOffShadow(ctx, source, note)
	if source == "square-off" && t.Limits.WindowAt(t.now()) == WinSquare {
		if n := len(t.Book.Positions()); n > 0 {
			t.event(fmt.Sprintf("%d position(s) still open after the 15:10 square-off", n))
		}
	}
}

// Kill is the kill switch: close everything, block new orders, only the
// operator can resume.
func (t *Intraday) Kill(ctx context.Context) {
	t.mu.Lock()
	t.st.Paused, t.st.PauseWhy, t.st.Halted = true, "kill switch", "kill switch"
	t.save()
	t.mu.Unlock()
	t.squareOff(ctx, "kill-switch", "kill switch pressed")
	t.notify(ctx, "Intraday kill switch", "All positions closed and trading blocked until you resume it.")
}

// ── end of day ──────────────────────────────────────────────────────────

func (t *Intraday) summary(ctx context.Context) {
	now := t.now()
	rep := t.Report(ctx, now.Format("2006-01-02"))
	s := rep.Summary
	note := ""
	if s.Open > 0 {
		note = "WARNING: positions still open after close — check the feed."
		t.event("positions still open at the end of the session")
	}
	if len(rep.Reconciliation) > 0 {
		note += " Book does not reconcile: " + strings.Join(rep.Reconciliation, "; ")
	}
	if t.Journal != nil {
		_ = t.Journal.SaveIntradayDaily(ctx, s.Day, rep, strings.TrimSpace(note))
	}
	t.notify(ctx, "Intraday summary", fmt.Sprintf("%d entries, %d closed (%d wins) · net ₹%.0f after ₹%.0f costs · slippage ₹%.0f · equity ₹%.0f %s",
		s.Entries, s.Closed, s.Wins, s.RealisedNet, s.Costs, s.Slippage, s.Equity, strings.TrimSpace(note)))
	t.reviewCheck(ctx)
}

// reviewCheck flags (once) when 50 closed trades have a non-positive net
// expectancy. It only proposes a pause: the owner confirms it.
func (t *Intraday) reviewCheck(ctx context.Context) {
	m := ComputeMetrics(t.Book.Closed(), t.Book.Starting())
	if !m.ReviewNeeded {
		return
	}
	t.mu.Lock()
	done := t.st.ReviewNotified
	t.st.ReviewNotified = true
	t.save()
	t.mu.Unlock()
	if !done {
		t.notify(ctx, "Intraday: strategy review needed", m.ReviewNote+" To pause it, ask Friday to pause the intraday trader and reply yes.")
	}
}

// ── status and scoreboard ───────────────────────────────────────────────

type PosView struct {
	Position
	Price      float64 `json:"price"`
	Unrealised float64 `json:"unrealised"`
	RNow       float64 `json:"r_now"`
}

type Status struct {
	Enabled   bool                       `json:"enabled"`
	Paused    bool                       `json:"paused"`
	PauseWhy  string                     `json:"pause_why,omitempty"`
	Halted    string                     `json:"halted,omitempty"`
	Window    Window                     `json:"window"`
	Now       string                     `json:"now"`
	Regime    RegimeReading              `json:"regime"`
	Limits    Limits                     `json:"limits"`
	Capital   float64                    `json:"starting_capital"`
	Equity    float64                    `json:"equity"`
	Day       DayStats                   `json:"day"`
	DayPnL    float64                    `json:"day_pnl"`
	Positions []PosView                  `json:"positions"`
	Watchlist []WLItem                   `json:"watchlist"`
	Note      string                     `json:"premarket_note,omitempty"`
	LastScan  string                     `json:"last_scan,omitempty"`
	Progress  string                     `json:"progress,omitempty"`
	Decisions []storage.IntradayDecision `json:"decisions"`
	Trades    []Trade                    `json:"trades"`
}

func (t *Intraday) Status(ctx context.Context) Status {
	now := t.now()
	t.mu.Lock()
	s := Status{Enabled: t.active, Paused: t.st.Paused, PauseWhy: t.st.PauseWhy, Halted: t.st.Halted, Regime: t.st.Regime,
		Watchlist: t.st.Watchlist, Note: t.st.Note, LastScan: t.lastScan, Progress: t.prog}
	t.mu.Unlock()
	s.Window, s.Now, s.Limits = t.Limits.WindowAt(now), now.Format("2006-01-02 15:04 MST"), t.Limits
	s.Capital, s.Day = t.Book.Starting(), t.Book.Day(now)
	prices := t.prices()
	for _, p := range t.Book.Positions() {
		px := prices[p.Symbol]
		if px == 0 {
			px = p.Entry
		}
		un := (px - p.Entry) * float64(p.Qty)
		if p.Side == SideShort {
			un = -un
		}
		r := 0.0
		if rk := p.RiskPerShare() * float64(p.Qty); rk > 0 {
			r = un / rk
		}
		s.Positions = append(s.Positions, PosView{p, px, round2(un), round2(r)})
		s.DayPnL += un
	}
	s.DayPnL = round2(s.DayPnL + s.Day.RealisedNet)
	s.Equity = round2(t.Book.Equity(prices))
	if t.Journal != nil {
		midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, IST)
		s.Decisions, _ = t.Journal.RecentIntradayDecisions(ctx, 60, midnight)
	}
	s.Trades = t.Book.RecentTrades(20)
	return s
}

// Scoreboard summarises every closed intraday trade.
type Scoreboard struct {
	Metrics    Metrics          `json:"metrics"`
	Comparison ShadowComparison `json:"comparison"`
	Verdict    string           `json:"verdict"`
	Caveats    []string         `json:"caveats"`
}

func (t *Intraday) Scoreboard() Scoreboard {
	cmp := t.comparison()
	m := cmp.Paper
	sb := Scoreboard{Metrics: m, Comparison: cmp}
	switch {
	case m.TooFew:
		sb.Verdict = m.SampleNote
	case m.ReviewNeeded:
		sb.Verdict = m.ReviewNote
	default:
		sb.Verdict = "Net expectancy after costs is positive so far. That alone does not establish an edge: sample size and regime changes can still reverse it."
	}
	sb.Caveats = []string{
		"Paper fills assume the 1-minute bar price plus a flat slippage; real fills will be worse.",
		"About 7 in 10 individual intraday traders lose money (SEBI, FY23). Automation does not change those odds by itself.",
		"Only the opening-range-breakout setup is implemented; bid-ask spread and ASM/GSM checks are not available from the data feed.",
		"The rules-only comparison is hypothetical, not real paper trades.",
	}
	return sb
}
