package intraday

import (
	"context"
	"sort"
	"time"
)

// DecisionRow is a decision as shown in a report: enough to trace it to its
// reason, position, costs and outcome. Prompts and raw model output are left
// out on purpose (the report is meant to be shared and saved).
type DecisionRow struct {
	ID           string   `json:"id"`
	Time         string   `json:"time"`
	Symbol       string   `json:"symbol"`
	Side         string   `json:"side,omitempty"`
	Action       string   `json:"action"`
	Regime       string   `json:"regime,omitempty"`
	Reason       string   `json:"reason,omitempty"`
	ChecksFailed []string `json:"checks_failed,omitempty"`
	Entry        float64  `json:"entry,omitempty"`
	Stop         float64  `json:"stop_loss,omitempty"`
	Target       float64  `json:"target,omitempty"`
	Qty          int      `json:"qty,omitempty"`
	EstCosts     float64  `json:"est_costs,omitempty"`
	Model        string   `json:"model,omitempty"`
	ExitReason   string   `json:"exit_reason,omitempty"`
	NetPnL       *float64 `json:"net_pnl,omitempty"`
	R            *float64 `json:"r_multiple,omitempty"`
}

// Report is one full session, from the 08:45 watchlist to the 15:10 flat check.
type Report struct {
	Day           string            `json:"day"`
	GeneratedAt   string            `json:"generated_at"`
	Summary       DaySummary        `json:"summary"`
	Watchlist     []string          `json:"watchlist"`
	WatchlistNote string            `json:"watchlist_note,omitempty"`
	Regime        RegimeReading     `json:"regime"`
	JobsRun       map[string]string `json:"jobs_run"`
	DecisionCount map[string]int    `json:"decisions_by_action"`
	TopBlocks     map[string]int    `json:"blocked_by_check"`
	Decisions     []DecisionRow     `json:"decisions"`
	Trades        []Trade           `json:"trades"`
	// Reconciliation lists anything in the paper book that does not add up
	// (empty = it reconciles).
	Reconciliation []string `json:"reconciliation"`
	OpenAfterClose int      `json:"open_positions_after_square_off"`
	Events         []string `json:"events"`
	Hypothetical   struct {
		Label   string  `json:"label"`
		Trades  []Trade `json:"trades"`
		Metrics Metrics `json:"metrics"`
	} `json:"hypothetical_rules_only"`
	Metrics Metrics  `json:"paper_metrics"`
	Notes   []string `json:"notes"`
}

// DaySummary is the post-market report.
type DaySummary struct {
	DayStats
	Equity     float64 `json:"equity"`
	Open       int     `json:"open_positions"`
	WinRatePct float64 `json:"win_rate_pct"`
}

// Report builds the session report for an IST day (yyyy-mm-dd).
func (t *Intraday) Report(ctx context.Context, day string) Report {
	now := t.now()
	d, err := time.ParseInLocation("2006-01-02", day, IST)
	if err != nil {
		d, day = now, now.Format("2006-01-02")
	}
	r := Report{Day: day, GeneratedAt: now.Format("2006-01-02 15:04 MST"), DecisionCount: map[string]int{}, TopBlocks: map[string]int{},
		Watchlist: []string{}, Decisions: []DecisionRow{}, Trades: []Trade{}, Reconciliation: []string{}, Events: []string{}}
	ds := t.Book.Day(d)
	r.Summary = DaySummary{DayStats: ds, Equity: round2(t.Book.Equity(t.prices())), Open: len(t.Book.Positions())}
	if ds.Closed > 0 {
		r.Summary.WinRatePct = round2(float64(ds.Wins) / float64(ds.Closed) * 100)
	}
	t.mu.Lock()
	r.Regime, r.WatchlistNote = t.st.Regime, t.st.Note
	r.JobsRun = map[string]string{}
	for k, v := range t.st.Done {
		r.JobsRun[k] = v
	}
	if t.st.Day == day {
		r.Events = append(r.Events, t.st.Events...)
		for _, w := range t.st.Watchlist {
			r.Watchlist = append(r.Watchlist, w.Symbol)
		}
	}
	t.mu.Unlock()

	if t.Journal != nil {
		midnight := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, IST)
		rows, _ := t.Journal.RecentIntradayDecisions(ctx, 500, midnight)
		for _, x := range rows {
			if x.TS.In(IST).Format("2006-01-02") != day {
				continue
			}
			r.DecisionCount[x.Action]++
			for _, n := range checkNames(x.ChecksFailed) {
				r.TopBlocks[n]++
			}
			r.Decisions = append(r.Decisions, DecisionRow{ID: x.ID.String(), Time: x.TS.In(IST).Format("15:04"), Symbol: x.Symbol, Side: x.Side,
				Action: x.Action, Regime: x.Regime, Reason: x.Reason, ChecksFailed: x.ChecksFailed, Entry: x.Entry, Stop: x.StopLoss, Target: x.Target,
				Qty: x.Qty, EstCosts: x.EstCosts, Model: x.Model, ExitReason: x.ExitReason, NetPnL: x.NetPnL, R: x.RMultiple})
		}
		sort.Slice(r.Decisions, func(i, j int) bool { return r.Decisions[i].Time < r.Decisions[j].Time })
	}
	for _, tr := range t.Book.Fills() {
		if tr.Time.In(IST).Format("2006-01-02") == day {
			r.Trades = append(r.Trades, tr)
		}
	}
	sort.Slice(r.Trades, func(i, j int) bool { return r.Trades[i].ID < r.Trades[j].ID })

	for _, x := range t.Book.Reconcile() {
		r.Reconciliation = append(r.Reconciliation, x.String())
	}
	if w := t.Limits.WindowAt(now); day == now.Format("2006-01-02") && (w == WinSquare || w == WinClosed) && now.Hour()*60+now.Minute() >= t.Limits.SquareOffAt {
		r.OpenAfterClose = len(t.Book.Positions())
	}
	r.Metrics = ComputeMetrics(t.Book.Closed(), t.Book.Starting())

	r.Hypothetical.Label = "HYPOTHETICAL rules-only portfolio (every setup that passed the coded checks, whatever the AI said). Not real paper trades."
	if t.Shadow != nil {
		r.Hypothetical.Metrics = ComputeMetrics(t.Shadow.Closed(), t.Shadow.Starting())
		for _, tr := range t.Shadow.Fills() {
			if tr.Time.In(IST).Format("2006-01-02") == day {
				r.Hypothetical.Trades = append(r.Hypothetical.Trades, tr)
			}
		}
		for _, x := range t.Shadow.Reconcile() {
			r.Reconciliation = append(r.Reconciliation, "hypothetical book: "+x.String())
		}
	}
	r.Notes = []string{
		"Operational validation (did it follow its rules?) and profitability (did it make money?) are separate questions; one session answers only the first.",
		"Prompts and raw model output are deliberately not part of this report.",
	}
	if len(r.Trades) == 0 {
		r.Notes = append(r.Notes, "No paper trades this session. That is valid on a day that is not trending: check the regime, blocked-by-check counts and events above to tell a quiet day from a failed scan.")
	}
	return r
}
