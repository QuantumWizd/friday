package intraday

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// Backtest replays the current opening-range-breakout rules over recorded
// 5-minute candles. It answers one question — "how would these rules have
// performed over this date range?" — and nothing else.
//
// What is reused from the live trader: the setup finder (FindORB), the regime
// classifier, sizing, every hard limit (Validate), the cost model and the paper
// book (an in-memory one: nothing is written to disk, no schedules, alerts,
// model calls or training records are touched).
//
// What is re-implemented at bar level: the exit loop. Live exits look at 1-minute
// bars; here only 5-minute bars exist, so the same rules (stop, target,
// breakeven + trailing after +1R, wind-down tighten, 45-minute time stop,
// invalidation, 15:10 square-off) are applied per bar with the assumptions
// listed in BTResult.Assumptions.
//
// There is no AI in the replay: a model asked about the past already knows
// what happened. Compare AI against rules using the forward-recorded
// decisions (the live scoreboard and its hypothetical rules-only book).

// BTParams are the replay settings. The same params + same candles always
// give the same trades.
type BTParams struct {
	From        string  `json:"from"` // first day, yyyy-mm-dd (IST)
	To          string  `json:"to"`   // last day, inclusive
	Capital     float64 `json:"starting_capital"`
	Limits      Limits  `json:"limits"`
	Costs       Costs   `json:"costs"`
	MaxWatch    int     `json:"max_watchlist"`
	MinTradedCr float64 `json:"min_avg_traded_value_cr"`
	MinPrice    float64 `json:"min_price"`
	TuneFrac    float64 `json:"tune_fraction"` // first part of the days
	TestFrac    float64 `json:"test_fraction"` // next part; the rest is the final holdout
	CodeVersion string  `json:"code_version"`
	DataSource  string  `json:"data_source"`
}

// DefaultBTParams uses the live defaults.
func DefaultBTParams() BTParams {
	return BTParams{Capital: DefaultCapital, Limits: DefaultLimits(), Costs: DefaultCosts(), MaxWatch: 20, MinTradedCr: 100, MinPrice: 50, TuneFrac: 0.5, TestFrac: 0.25}
}

// BTSession is one trading day in the replay.
type BTSession struct {
	Day       string  `json:"day"`
	Status    string  `json:"status"` // traded | no-trade | skipped
	Reason    string  `json:"reason,omitempty"`
	Regime10  string  `json:"regime_at_10_00,omitempty"`
	Watchlist int     `json:"watchlist_size"`
	Signals   int     `json:"signals"`
	Trades    int     `json:"trades"`
	Net       float64 `json:"net"`
}

// BTTrade is one round trip in the ledger.
type BTTrade struct {
	Symbol     string    `json:"symbol"`
	Side       string    `json:"side"`
	Qty        int       `json:"qty"`
	SignalBar  time.Time `json:"signal_bar"` // the closed bar that produced the signal
	EnteredAt  time.Time `json:"entered_at"` // open of the next bar
	ExitedAt   time.Time `json:"exited_at"`
	SignalPx   float64   `json:"signal_price"`
	Entry      float64   `json:"entry"`
	Stop       float64   `json:"stop"`
	Target     float64   `json:"target"`
	Exit       float64   `json:"exit"`
	ExitReason string    `json:"exit_reason"`
	Gross      float64   `json:"gross"`
	Costs      float64   `json:"costs"`
	Slippage   float64   `json:"slippage"`
	Net        float64   `json:"net"`
	R          float64   `json:"r"`
	Ambiguous  bool      `json:"stop_and_target_in_one_bar"`
	DayRegime  string    `json:"day_regime_at_10_00"`
}

// BTCoverage reports what the input data does and does not cover.
type BTCoverage struct {
	Symbols           int            `json:"symbols"`
	Bars              int            `json:"bars"`
	DuplicatesIgnored int            `json:"duplicate_bars_ignored"`
	OutsideSession    int            `json:"bars_outside_09_15_to_15_30_ist"`
	MissingIntervals  int            `json:"missing_intervals"`
	MissingBySymbol   map[string]int `json:"missing_intervals_by_symbol,omitempty"`
	SymbolsNoData     []string       `json:"symbols_with_no_data,omitempty"`
	SuspectGaps       []string       `json:"suspect_overnight_gaps,omitempty"`
	SessionsWithData  int            `json:"sessions_with_index_data"`
	WeekdaysNoData    []string       `json:"weekdays_without_data"`
	Warnings          []string       `json:"warnings"`
}

// BTCounts are bookkeeping numbers a reader needs to judge the result.
type BTCounts struct {
	Signals        int            `json:"setups_found"`
	Blocked        map[string]int `json:"setups_blocked_by_check"`
	DriftSkips     int            `json:"skipped_price_moved_before_fill"`
	NoFillBar      int            `json:"skipped_no_next_bar"`
	StopAndTarget  int            `json:"bars_with_stop_and_target_both_hit"`
	GapThroughStop int            `json:"stops_filled_through_a_gap"`
	FallbackExits  int            `json:"exits_without_a_15_10_bar"`
	NotTrending    int            `json:"scan_steps_not_trending"`
	PausedAt       string         `json:"paused_by_drawdown_at,omitempty"`
}

// BTResult is everything needed to audit and reproduce a run.
type BTResult struct {
	Params         BTParams            `json:"params"`
	CodeVersion    string              `json:"code_version"`
	InputHash      string              `json:"input_sha256"`
	Sessions       []BTSession         `json:"sessions"`
	Skipped        []BTSession         `json:"skipped_sessions"`
	Ledger         []BTTrade           `json:"ledger"`
	Metrics        Metrics             `json:"metrics"`
	RegimeSessions map[string]int      `json:"sessions_by_regime_at_10_00"`
	ByDayRegime    map[string]Metrics  `json:"metrics_by_day_regime"`
	Segments       map[string]Metrics  `json:"segments"`
	SegmentDays    map[string][]string `json:"segment_days"`
	Counts         BTCounts            `json:"counts"`
	Coverage       BTCoverage          `json:"coverage"`
	Assumptions    []string            `json:"assumptions"`
	Limitations    []string            `json:"limitations"`
	FinalEquity    float64             `json:"final_equity"`
}

// Assumptions are listed in every result.
var btAssumptions = []string{
	"Bars are revealed in time order. A signal is read from a CLOSED 5-minute bar and the order fills at the OPEN of the next bar (the next executable price), with the same flat slippage per leg as the paper trader. Nothing after the signal can change the decision.",
	"Entry is skipped if the next bar opens more than the paper trader's drift limit away from the signal price (no chasing), or the stop would then be on the wrong side.",
	"Exits are checked bar by bar. If one bar's range touches both the stop and the target, the STOP is assumed to have hit first (conservative); these bars are counted. A stop is filled at the stop price, or at the bar's open if the bar gaps through it.",
	"After +1R the stop moves to breakeven plus costs, then trails the low (long) / high (short) of each completed bar. Inside the wind-down window a position in profit is tightened to breakeven. A position that has not reached +0.5R after the time limit exits at that bar's close. A completed bar closing back inside the opening range or on the wrong side of VWAP exits at that bar's close.",
	"Everything is squared off at the open of the 15:10 bar. If the data has no 15:10 bar the last bar's close is used and the exit is counted.",
	"Costs: NSE intraday charges in costs.go (brokerage, STT on the sell side, exchange and SEBI fees, stamp duty on the buy side, GST) plus the slippage assumption. Shorts are allowed and charged the same way. No margin interest, no borrow fees, no taxes on profit.",
	"The daily-loss, consecutive-loss, trades-per-day, open-position, exposure, risk-per-trade, reward:risk and cost-multiple limits are the live ones (Validate). A 10% drawdown from the equity peak stops the replay from taking further entries, as the live trader pauses for operator review.",
	"The watchlist for each day is rebuilt from the supplied universe using only candles from PRIOR days (liquidity, price and ATR filters). Event/results exclusions need headline data that does not exist for the past, so they are NOT applied.",
	"Only the opening-range-breakout setup, only on days the index proxy is classified as trending at the time of the signal.",
}

var btLimitations = []string{
	"Survivorship bias: the universe is the list you supply (today's large caps). Stocks that were dropped, delisted or fell out of the index are missing, which flatters results. Historical index membership is not available from the data feed.",
	"ASM/GSM/T2T restrictions, circuit limits, bid-ask spread and intraday liquidity are not applied (no historical data). Those checks are NOT claimed as passed.",
	"Corporate actions: candles are used as supplied. Unadjusted splits or bonuses can show up as huge overnight gaps; suspect gaps over 20% are flagged in the coverage report but not corrected.",
	"Exchange holidays: a weekday with no index data is reported as 'weekday without data' (holiday or missing data) and skipped. No separate holiday calendar is built in.",
	"5-minute bars hide intrabar order. The conservative stop-first rule makes the replay pessimistic on ambiguous bars and the live 1-minute management slightly different from it.",
	"Rules were not fitted by this tool. If you tune parameters, tune only on the 'tune' segment, look at 'test' once, and touch the final 'holdout' last, once. A good number on data you tuned against is not evidence.",
	"The AI confirm/veto step is not replayed: a model asked about the past already knows the outcome. Judge the AI from forward-recorded decisions (the live scoreboard and the hypothetical rules-only comparison).",
}

// ── data ────────────────────────────────────────────────────────────────

// BTData is the replay input: 5-minute bars per symbol (IndexSymbol required).
type BTData map[string][]Candle

// Clean sorts, drops duplicates and reports coverage. It never invents bars.
func (d BTData) Clean() (BTData, BTCoverage) {
	cov := BTCoverage{MissingBySymbol: map[string]int{}}
	out := BTData{}
	days := map[string]bool{}
	for sym, bars := range d {
		sort.SliceStable(bars, func(i, j int) bool { return bars[i].Time.Before(bars[j].Time) })
		var clean []Candle
		for i, b := range bars {
			if i > 0 && b.Time.Equal(bars[i-1].Time) {
				cov.DuplicatesIgnored++
				continue
			}
			m := b.Time.In(IST).Hour()*60 + b.Time.In(IST).Minute()
			if m < hm(9, 15) || m >= hm(15, 30) {
				cov.OutsideSession++
				continue
			}
			clean = append(clean, b)
		}
		if len(clean) == 0 {
			cov.SymbolsNoData = append(cov.SymbolsNoData, sym)
			continue
		}
		out[sym] = clean
		cov.Bars += len(clean)
		// missing 5-minute intervals inside a session
		for i := 1; i < len(clean); i++ {
			a, b := clean[i-1].Time.In(IST), clean[i].Time.In(IST)
			if a.Format("2006-01-02") == b.Format("2006-01-02") {
				if gap := int(b.Sub(a)/(5*time.Minute)) - 1; gap > 0 {
					cov.MissingIntervals += gap
					cov.MissingBySymbol[sym] += gap
				}
			}
		}
		if sym == IndexSymbol {
			for _, b := range clean {
				days[b.Time.In(IST).Format("2006-01-02")] = true
			}
		}
	}
	sort.Strings(cov.SymbolsNoData)
	cov.Symbols = len(out)
	cov.SessionsWithData = len(days)
	// overnight gaps that look like unadjusted splits
	for _, sym := range sortedKeys(out) {
		dl := dailyFrom(out[sym])
		for i := 1; i < len(dl); i++ {
			if dl[i-1].Close > 0 && math.Abs(dl[i].Open/dl[i-1].Close-1) > 0.20 {
				cov.SuspectGaps = append(cov.SuspectGaps, fmt.Sprintf("%s %s open %.2f vs previous close %.2f", sym, dl[i].Time.In(IST).Format("2006-01-02"), dl[i].Open, dl[i-1].Close))
			}
		}
	}
	if _, ok := out[IndexSymbol]; !ok {
		cov.Warnings = append(cov.Warnings, "no "+IndexSymbol+" bars: the market regime cannot be classified, so no day can be traded")
	}
	if cov.OutsideSession > 0 {
		cov.Warnings = append(cov.Warnings, fmt.Sprintf("%d bars fall outside 09:15–15:30 IST (post-close or auction bars, or a wrong timezone) and were ignored; if every bar is shifted, check the timestamps' timezone", cov.OutsideSession))
	}
	if cov.MissingIntervals > 0 {
		cov.Warnings = append(cov.Warnings, fmt.Sprintf("%d missing 5-minute intervals inside sessions; bars are never invented", cov.MissingIntervals))
	}
	if len(cov.SuspectGaps) > 0 {
		cov.Warnings = append(cov.Warnings, fmt.Sprintf("%d overnight gaps above 20%% (possible unadjusted split/bonus)", len(cov.SuspectGaps)))
	}
	cov.Warnings = append(cov.Warnings, "survivorship bias: the universe is today's list; historical index membership is unavailable")
	return out, cov
}

// Hash is a stable fingerprint of the input candles.
func (d BTData) Hash() string {
	h := sha256.New()
	for _, sym := range sortedKeys(d) {
		fmt.Fprintf(h, "%s\n", sym)
		for _, b := range d[sym] {
			fmt.Fprintf(h, "%d,%.4f,%.4f,%.4f,%.4f,%.0f\n", b.Time.Unix(), b.Open, b.High, b.Low, b.Close, b.Volume)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func sortedKeys(d BTData) []string {
	out := make([]string, 0, len(d))
	for k := range d {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func dayOf(t time.Time) string { return t.In(IST).Format("2006-01-02") }

// dailyFrom builds daily bars from 5-minute bars (time = the day's first bar).
func dailyFrom(bars []Candle) []Candle {
	var out []Candle
	for _, b := range bars {
		if n := len(out); n > 0 && dayOf(out[n-1].Time) == dayOf(b.Time) {
			d := &out[n-1]
			d.High, d.Low, d.Close = math.Max(d.High, b.High), math.Min(d.Low, b.Low), b.Close
			d.Volume += b.Volume
			continue
		}
		out = append(out, b)
	}
	return out
}

// ── the replay ──────────────────────────────────────────────────────────

type btPos struct {
	signalBar time.Time
	signalPx  float64
	ambiguous bool
	dayRegime string
}

type bt struct {
	p         BTParams
	data      BTData
	book      *Book
	meta      map[string]*btPos // decision id -> info
	closedPos map[string]Position
	seq       int
	counts    BTCounts
	px        map[string]float64
	paused    bool
	halted    bool
}

// RunBacktest replays [From, To] over data. It is deterministic.
func RunBacktest(data BTData, p BTParams) (*BTResult, error) {
	if p.Capital <= 0 {
		p.Capital = DefaultCapital
	}
	if p.Limits.RiskPerTradePct == 0 {
		p.Limits = DefaultLimits()
	}
	if p.Costs.BrokerageFlat == 0 {
		p.Costs = DefaultCosts()
	}
	if p.MaxWatch == 0 {
		p.MaxWatch = 20
	}
	if p.TuneFrac == 0 && p.TestFrac == 0 {
		p.TuneFrac, p.TestFrac = 0.5, 0.25
	}
	if _, err := time.Parse("2006-01-02", p.From); err != nil {
		return nil, fmt.Errorf("from must be yyyy-mm-dd")
	}
	if _, err := time.Parse("2006-01-02", p.To); err != nil || p.To < p.From {
		return nil, fmt.Errorf("to must be yyyy-mm-dd and not before from")
	}
	clean, cov := data.Clean()
	idx, ok := clean[IndexSymbol]
	if !ok {
		return nil, fmt.Errorf("the data has no %s bars (needed for the market regime)", IndexSymbol)
	}
	res := &BTResult{Params: p, CodeVersion: p.CodeVersion, InputHash: clean.Hash(), Coverage: cov, Assumptions: btAssumptions, Limitations: btLimitations,
		RegimeSessions: map[string]int{}, Counts: BTCounts{Blocked: map[string]int{}}}

	b := &bt{p: p, data: clean, book: NewMemBook(p.Capital, p.Costs, p.Limits.SlippagePct), meta: map[string]*btPos{}, closedPos: map[string]Position{}, px: map[string]float64{}, counts: BTCounts{Blocked: map[string]int{}}}

	// the days to replay: every weekday in range; index data decides if it ran
	have := map[string]bool{}
	for _, k := range idx {
		have[dayOf(k.Time)] = true
	}
	first, _ := time.ParseInLocation("2006-01-02", p.From, IST)
	last, _ := time.ParseInLocation("2006-01-02", p.To, IST)
	var days []string
	for d := first; !d.After(last); d = d.AddDate(0, 0, 1) {
		if wd := d.Weekday(); wd == time.Saturday || wd == time.Sunday {
			continue
		}
		ds := d.Format("2006-01-02")
		if !have[ds] {
			res.Coverage.WeekdaysNoData = append(res.Coverage.WeekdaysNoData, ds)
			res.Skipped = append(res.Skipped, BTSession{Day: ds, Status: "skipped", Reason: "weekday without index data (holiday or missing data)"})
			continue
		}
		days = append(days, ds)
	}
	for _, day := range days {
		s := b.runDay(day)
		if s.Status == "skipped" {
			res.Skipped = append(res.Skipped, s)
			continue
		}
		res.Sessions = append(res.Sessions, s)
		res.RegimeSessions[s.Regime10]++
	}
	res.Counts = b.counts

	// ledger from the book's fills
	var entries = map[string]Trade{}
	for _, t := range b.book.Fills() {
		if !t.Closing {
			entries[t.DecisionID] = t
		}
	}
	dayRegime := map[string]string{}
	for _, s := range res.Sessions {
		dayRegime[s.Day] = s.Regime10
	}
	closed := b.book.Closed()
	for _, c := range closed {
		e := entries[c.DecisionID]
		m := b.meta[c.DecisionID]
		pos := b.closedPos[c.DecisionID]
		side := SideLong
		if e.Side == "SHORT" {
			side = SideShort
		}
		bt := BTTrade{Symbol: c.Symbol, Side: side, Qty: c.Qty, EnteredAt: e.Time, ExitedAt: c.Time, Entry: e.Price, Exit: c.Price, ExitReason: c.Source,
			Gross: c.Gross, Costs: c.Costs, Slippage: e.Slippage + c.Slippage, Net: c.Net, R: c.R, Stop: pos.InitialStop, Target: pos.Target}
		if m != nil {
			bt.SignalBar, bt.SignalPx, bt.Ambiguous, bt.DayRegime = m.signalBar, m.signalPx, m.ambiguous, m.dayRegime
		}
		res.Ledger = append(res.Ledger, bt)
	}
	sort.SliceStable(res.Ledger, func(i, j int) bool { return res.Ledger[i].ExitedAt.Before(res.Ledger[j].ExitedAt) })
	for i := range res.Sessions {
		for _, t := range res.Ledger {
			if dayOf(t.ExitedAt) == res.Sessions[i].Day {
				res.Sessions[i].Trades++
				res.Sessions[i].Net = round2(res.Sessions[i].Net + t.Net)
			}
		}
		if res.Sessions[i].Trades > 0 {
			res.Sessions[i].Status = "traded"
		}
	}
	res.Metrics = ComputeMetrics(closed, p.Capital)
	res.FinalEquity = round2(b.book.Equity(nil))
	res.ByDayRegime = map[string]Metrics{}
	byReg := map[string][]Trade{}
	for _, c := range closed {
		byReg[dayRegime[dayOf(c.Time)]] = append(byReg[dayRegime[dayOf(c.Time)]], c)
	}
	for r, tr := range byReg {
		res.ByDayRegime[r] = ComputeMetrics(tr, p.Capital)
	}
	// tune / test / holdout by trading day
	n := len(res.Sessions)
	nTune, nTest := int(math.Round(float64(n)*p.TuneFrac)), int(math.Round(float64(n)*p.TestFrac))
	if nTune+nTest > n {
		nTest = n - nTune
	}
	seg := map[string]string{}
	res.SegmentDays = map[string][]string{}
	for i, s := range res.Sessions {
		name := "holdout"
		switch {
		case i < nTune:
			name = "tune"
		case i < nTune+nTest:
			name = "test"
		}
		seg[s.Day] = name
		res.SegmentDays[name] = append(res.SegmentDays[name], s.Day)
	}
	segTr := map[string][]Trade{}
	for _, c := range closed {
		segTr[seg[dayOf(c.Time)]] = append(segTr[seg[dayOf(c.Time)]], c)
	}
	res.Segments = map[string]Metrics{}
	for _, name := range []string{"tune", "test", "holdout"} {
		res.Segments[name] = ComputeMetrics(segTr[name], p.Capital)
	}
	return res, nil
}

func (b *bt) price(sym string) float64 { return b.px[sym] }

func (b *bt) state(now time.Time, regime string) State {
	ds := b.book.Day(now)
	cap := b.book.DayStartEquity(now)
	var unreal float64
	var open []OpenPos
	for _, p := range b.book.Positions() {
		px := b.px[p.Symbol]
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
	eq := b.book.Equity(b.px)
	h := ""
	if b.halted {
		h = "daily loss limit"
	}
	return State{Now: now, Capital: cap, Positions: open, EntriesToday: ds.Entries, ConsecLosses: ds.ConsecLosses, DayPnL: ds.RealisedNet + unreal,
		Peak: math.Max(b.book.Peak(), eq), Equity: eq, Paused: b.paused, Halted: h, Regime: regime}
}

// watchlist rebuilds the day's shortlist from PRIOR days only.
func (b *bt) watchlist(day string) []WLItem {
	type row struct {
		it WLItem
		tv float64
	}
	var rows []row
	for _, sym := range sortedKeys(b.data) {
		if sym == IndexSymbol {
			continue
		}
		var prior []Candle
		for _, d := range dailyFrom(b.data[sym]) {
			if dayOf(d.Time) < day {
				prior = append(prior, d)
			}
		}
		if len(prior) < 5 {
			continue
		}
		w := prior
		if len(w) > 20 {
			w = w[len(w)-20:]
		}
		var tv float64
		for _, d := range w {
			tv += d.Close * d.Volume
		}
		tv /= float64(len(w))
		px := prior[len(prior)-1].Close
		atr := ATR(prior, 14)
		if px <= 0 || tv < b.p.MinTradedCr*1e7 || px < b.p.MinPrice {
			continue
		}
		if pct := atr / px * 100; pct < 1 || pct > 4 {
			continue
		}
		rows = append(rows, row{WLItem{Symbol: sym, Price: px, TradedValue: tv / 1e7, ATRPct: atr / px * 100, PrevClose: px}, tv})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].tv != rows[j].tv {
			return rows[i].tv > rows[j].tv
		}
		return rows[i].it.Symbol < rows[j].it.Symbol
	})
	var out []WLItem
	for _, r := range rows {
		if len(out) >= b.p.MaxWatch {
			break
		}
		out = append(out, r.it)
	}
	return out
}

func barsOfDay(c []Candle, day string) []Candle {
	var out []Candle
	for _, k := range c {
		if dayOf(k.Time) == day {
			out = append(out, k)
		}
	}
	return out
}

func (b *bt) runDay(day string) BTSession {
	s := BTSession{Day: day, Status: "no-trade"}
	idxAll := b.data[IndexSymbol]
	idxDay := barsOfDay(idxAll, day)
	if len(idxDay) < 12 {
		s.Status, s.Reason = "skipped", fmt.Sprintf("only %d index bars: not a full session", len(idxDay))
		return s
	}
	var prevClose float64
	for _, d := range dailyFrom(idxAll) {
		if dayOf(d.Time) < day {
			prevClose = d.Close
		}
	}
	if prevClose == 0 {
		s.Status, s.Reason = "skipped", "no earlier day of index data to build the watchlist and previous close"
		return s
	}
	wl := b.watchlist(day)
	s.Watchlist = len(wl)
	if len(wl) == 0 {
		s.Status, s.Reason = "skipped", "empty watchlist: fewer than 5 prior days of data, or nothing passed the filters"
		return s
	}
	dayBars := map[string][]Candle{}
	for _, w := range wl {
		dayBars[w.Symbol] = barsOfDay(b.data[w.Symbol], day)
	}
	// regime at 10:00 for the by-regime breakdown (information available then)
	s.Regime10 = b.regimeAt(idxDay, prevClose, day, 10, 0)

	b.halted, b.px = false, map[string]float64{}
	open0930 := dayTime(day, 9, 30)
	lastT := dayTime(day, 15, 10)

	for T := open0930; !T.After(lastT); T = T.Add(5 * time.Minute) {
		// 1. manage open positions with the bar that just completed [T-5m, T)
		for _, p := range b.book.Positions() {
			bars := barsOfDay(b.data[p.Symbol], day)
			k, ok := barStarting(bars, T.Add(-5*time.Minute))
			if !ok {
				continue
			}
			b.px[p.Symbol] = k.Close
			if k.Time.Before(p.OpenedAt) {
				continue
			}
			b.managePos(p, k, bars, T)
		}
		if T.Equal(lastT) { // 15:10 square-off at the open of the 15:10 bar
			b.squareOff(day, T)
			break
		}
		// 2. loss limits
		st := b.state(T, "")
		if st.Capital > 0 && st.DayPnL <= -st.Capital*b.p.Limits.DailyLossPct/100 && !b.halted {
			b.halted = true
			b.squareOffAt(day, T, "loss-limit", true)
		}
		if st.Peak > 0 && (st.Peak-st.Equity)/st.Peak*100 >= b.p.Limits.DrawdownPausePct && !b.paused {
			b.paused = true
			b.counts.PausedAt = T.Format("2006-01-02 15:04")
			b.squareOffAt(day, T, "loss-limit", true)
		}
		// 3. look for entries
		if b.p.Limits.WindowAt(T) != WinEntry || b.halted || b.paused {
			continue
		}
		revealed := completedBars(idxDay, T)
		reg := ClassifyRegime(revealed, prevClose, false, T)
		if reg.Regime != RegimeTrending {
			b.counts.NotTrending++
			continue
		}
		held := map[string]bool{}
		for _, p := range b.book.Positions() {
			held[p.Symbol] = true
		}
		type cand struct {
			s    *Setup
			bars []Candle
		}
		var cands []cand
		for _, w := range wl {
			if held[w.Symbol] {
				continue
			}
			bars := completedBars(dayBars[w.Symbol], T)
			if len(bars) < 5 {
				continue
			}
			if su, _ := FindORB(w.Symbol, bars, reg.Direction, b.p.Limits.MinVolumeMultiple); su != nil {
				su.Name = w.Name
				cands = append(cands, cand{su, bars})
			}
		}
		sort.SliceStable(cands, func(i, j int) bool {
			if cands[i].s.VolMult != cands[j].s.VolMult {
				return cands[i].s.VolMult > cands[j].s.VolMult
			}
			return cands[i].s.Symbol < cands[j].s.Symbol
		})
		if len(cands) > 3 {
			cands = cands[:3]
		}
		for _, c := range cands {
			s.Signals++
			b.counts.Signals++
			b.tryEnter(c.s, dayBars[c.s.Symbol], T, reg, s.Regime10)
		}
	}
	if len(b.book.Positions()) > 0 { // nothing may survive the day
		b.squareOffAt(day, lastT, "square-off", false)
	}
	return s
}

func (b *bt) tryEnter(s *Setup, dayBars []Candle, T time.Time, reg RegimeReading, dayRegime string) {
	st := b.state(T, reg.Regime)
	qty := b.p.Limits.Size(st, s.Entry, s.Stop)
	prop := Proposal{Symbol: s.Symbol, Side: s.Side, Entry: s.Entry, Stop: s.Stop, Target: s.Target, Qty: qty}
	if _, failed := b.p.Limits.Validate(prop, st, b.p.Costs); len(failed) > 0 {
		for _, f := range checkNames(failed) {
			b.counts.Blocked[f]++
		}
		return
	}
	next, ok := barStarting(dayBars, T)
	if !ok {
		b.counts.NoFillBar++
		return
	}
	px := next.Open
	if drift := math.Abs(px-s.Entry) / s.Entry * 100; drift > b.p.Limits.MaxDriftPct {
		b.counts.DriftSkips++
		return
	}
	prop.Entry, prop.Qty = px, b.p.Limits.Size(st, px, s.Stop)
	if _, failed := b.p.Limits.Validate(prop, st, b.p.Costs); len(failed) > 0 {
		for _, f := range checkNames(failed) {
			b.counts.Blocked[f]++
		}
		return
	}
	b.seq++
	id := fmt.Sprintf("bt-%05d", b.seq)
	if _, err := b.book.Open(OpenOrder{Symbol: s.Symbol, Side: s.Side, Setup: s.Setup, DecisionID: id, Qty: prop.Qty, Price: px,
		Stop: s.Stop, Target: s.Target, ORHigh: s.ORHigh, ORLow: s.ORLow, At: next.Time}); err != nil {
		return
	}
	b.px[s.Symbol] = px
	b.meta[id] = &btPos{signalBar: s.BarTime, signalPx: s.Entry, dayRegime: dayRegime}
}

// managePos applies the exit rules for the bar k that just completed.
func (b *bt) managePos(p Position, k Candle, dayBars []Candle, T time.Time) {
	long := p.Side == SideLong
	dir := 1.0
	if !long {
		dir = -1
	}
	risk := p.RiskPerShare()
	if risk <= 0 {
		return
	}
	at := T // the bar completed at T
	stopHit := long && k.Low <= p.Stop || !long && k.High >= p.Stop
	tgtHit := long && k.High >= p.Target || !long && k.Low <= p.Target
	if stopHit {
		if tgtHit {
			b.counts.StopAndTarget++
			if m := b.meta[p.DecisionID]; m != nil {
				m.ambiguous = true
			}
		}
		px := p.Stop
		if long && k.Open < p.Stop || !long && k.Open > p.Stop { // gapped through the stop
			px = k.Open
			b.counts.GapThroughStop++
		}
		src := "stop-loss"
		if p.Trailing {
			src = "trailing-stop"
		}
		b.closeAt(p, px, src, fmt.Sprintf("stop ₹%.2f hit", p.Stop), at)
		return
	}
	if tgtHit {
		b.closeAt(p, p.Target, "target", fmt.Sprintf("target ₹%.2f hit", p.Target), at)
		return
	}
	fav := (k.High - p.Entry) / risk
	if !long {
		fav = (p.Entry - k.Low) / risk
	}
	trailing := false
	if math.Max(fav, p.MaxFavR) >= 1 {
		be := p.Entry + dir*(b.p.Costs.RoundTrip(p.Side, p.Qty, p.Entry, p.Entry)/float64(p.Qty)+p.Entry*b.p.Limits.SlippagePct/100*2)
		b.book.TightenStop(p.Symbol, be)
		trail := k.Low
		if !long {
			trail = k.High
		}
		if long && trail > p.Stop || !long && trail < p.Stop {
			b.book.TightenStop(p.Symbol, trail)
		}
		trailing = true
	}
	if b.p.Limits.WindowAt(T) == WinWindDown && (k.Close-p.Entry)*dir > 0 {
		b.book.TightenStop(p.Symbol, p.Entry+dir*(b.p.Costs.RoundTrip(p.Side, p.Qty, p.Entry, p.Entry)/float64(p.Qty)))
	}
	b.book.Touch(p.Symbol, fav, trailing)
	if T.Sub(p.OpenedAt) >= time.Duration(b.p.Limits.TimeStopMinutes)*time.Minute && math.Max(fav, p.MaxFavR) < 0.5 {
		b.closeAt(p, k.Close, "time-stop", fmt.Sprintf("+0.5R not reached within %d minutes", b.p.Limits.TimeStopMinutes), at)
		return
	}
	if p.ORHigh > 0 && p.ORLow > 0 && k.Time.After(p.OpenedAt) {
		all := completedBars(dayBars, T)
		vs := vwapSeries(all)
		if n := len(all); n > 0 && all[n-1].Time.Equal(k.Time) {
			if long && (k.Close < p.ORHigh || k.Close < vs[n-1]) || !long && (k.Close > p.ORLow || k.Close > vs[n-1]) {
				b.closeAt(p, k.Close, "invalidation", "closed back inside the opening range / wrong side of VWAP", at)
			}
		}
	}
}

func (b *bt) closeAt(p Position, px float64, source, note string, at time.Time) {
	b.closedPos[p.DecisionID] = p
	_, _ = b.book.Close(p.Symbol, px, source, note, at)
}

// squareOff flattens at the open of the bar starting at T (15:10).
func (b *bt) squareOff(day string, T time.Time) {
	for _, p := range b.book.Positions() {
		bars := barsOfDay(b.data[p.Symbol], day)
		px, src := 0.0, "square-off"
		if k, ok := barStarting(bars, T); ok {
			px = k.Open
		} else if len(bars) > 0 {
			px = bars[len(bars)-1].Close
			b.counts.FallbackExits++
		}
		if px == 0 {
			continue
		}
		b.closeAt(p, px, src, "end-of-day square-off", T)
	}
}

// squareOffAt closes at the last known bar close (loss limits).
func (b *bt) squareOffAt(_ string, T time.Time, source string, _ bool) {
	for _, p := range b.book.Positions() {
		px := b.px[p.Symbol]
		if px == 0 {
			px = p.Entry
		}
		b.closeAt(p, px, source, "limit reached", T)
	}
}

func (b *bt) regimeAt(idxDay []Candle, prevClose float64, day string, h, m int) string {
	return ClassifyRegime(completedBars(idxDay, dayTime(day, h, m)), prevClose, false, dayTime(day, h, m)).Regime
}

// completedBars are the bars whose 5 minutes have fully passed by `now`.
func completedBars(c []Candle, now time.Time) []Candle {
	n := 0
	for n < len(c) && !c[n].Time.Add(5*time.Minute).After(now) {
		n++
	}
	return c[:n]
}

func barStarting(c []Candle, t time.Time) (Candle, bool) {
	for _, k := range c {
		if k.Time.Equal(t) {
			return k, true
		}
	}
	return Candle{}, false
}

func dayTime(day string, h, m int) time.Time {
	d, _ := time.ParseInLocation("2006-01-02", day, IST)
	return time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, IST)
}

// Summary is a short human-readable description of a result.
func (r *BTResult) Summary() string {
	m := r.Metrics
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s to %s: %d sessions replayed, %d skipped. %d closed trades, net ₹%.0f after ₹%.0f costs.\n",
		r.Params.From, r.Params.To, len(r.Sessions), len(r.Skipped), m.ClosedTrades, m.NetPnL, m.Costs)
	if m.NetExpectancy != nil {
		fmt.Fprintf(&sb, "Net expectancy ₹%.2f per trade. ", *m.NetExpectancy)
	}
	if m.WinRatePct != nil {
		fmt.Fprintf(&sb, "Win rate %.0f%%. ", *m.WinRatePct)
	}
	if m.ProfitFactor != nil {
		fmt.Fprintf(&sb, "Profit factor %.2f. ", *m.ProfitFactor)
	}
	fmt.Fprintf(&sb, "Max drawdown ₹%.0f (%.1f%%).\n%s\n", m.MaxDrawdown, m.MaxDrawdownPct, m.SampleNote)
	fmt.Fprintf(&sb, "Stop and target both in one bar: %d (stop assumed first). Coverage warnings: %d.\n", r.Counts.StopAndTarget, len(r.Coverage.Warnings))
	return sb.String()
}
