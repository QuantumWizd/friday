package intraday

import (
	"context"
	"strings"
	"time"
)

// The shadow portfolio is the rules-only comparison: every setup that passes
// every coded check is also "taken" in a separate hypothetical book, whatever
// the AI said (including vetoes). It uses the same capital, sizing, limits,
// concurrency cap, exits and costs as the real paper book, so the difference
// between the two is what the AI's confirm/veto step added or cost.
//
// It is hypothetical: it never touches intraday_book.json, never sends alerts,
// never writes training records, and is always labelled as hypothetical.
// Differences from the real book, stated plainly: it enters at the signal
// price (no live re-quote, no drift check) and it is not paused by the
// operator's pause (only by the same limits and square-off).

// shadowEnter opens the hypothetical trade for an eligible setup. decisionID
// links it to the decision row so the two can be compared.
func (t *Intraday) shadowEnter(s *Setup, decisionID string) {
	if t.Shadow == nil {
		return
	}
	now := t.now()
	st := t.dayStateFor(t.Shadow, now)
	t.mu.Lock()
	st.Halted = t.st.Halted
	t.mu.Unlock()
	st.Paused = false
	qty := t.Limits.Size(st, s.Entry, s.Stop)
	prop := Proposal{Symbol: s.Symbol, Side: s.Side, Entry: s.Entry, Stop: s.Stop, Target: s.Target, Qty: qty}
	if _, failed := t.Limits.Validate(prop, st, t.Costs); len(failed) > 0 {
		return
	}
	_, _ = t.Shadow.Open(OpenOrder{Symbol: s.Symbol, Name: s.Name, Side: s.Side, Setup: s.Setup, DecisionID: decisionID, Qty: qty,
		Price: s.Entry, Stop: s.Stop, Target: s.Target, ORHigh: s.ORHigh, ORLow: s.ORLow, At: now, Note: "hypothetical rules-only entry"})
}

// manageShadow runs the same exit rules over the hypothetical positions.
func (t *Intraday) manageShadow(ctx context.Context, win Window, now time.Time) {
	if t.Shadow == nil {
		return
	}
	for _, p := range t.Shadow.Positions() {
		px, bars1, _ := t.lastPrice(ctx, p.Symbol)
		if px == 0 {
			continue
		}
		t.setPx(p.Symbol, px)
		t.managePos(ctx, t.Shadow, p, bars1, px, win, now)
	}
}

// squareOffShadow flattens the hypothetical book with the real one.
func (t *Intraday) squareOffShadow(ctx context.Context, source, note string) {
	if t.Shadow == nil {
		return
	}
	for _, p := range t.Shadow.Positions() {
		px, _, _ := t.lastPrice(ctx, p.Symbol)
		if px == 0 {
			t.mu.Lock()
			px = t.lastPx[p.Symbol]
			t.mu.Unlock()
		}
		if px == 0 {
			continue // hypothetical book: never invent a fill either
		}
		t.closePos(ctx, t.Shadow, p, px, source, note)
	}
}

// ShadowComparison sets the real paper results beside the hypothetical ones.
type ShadowComparison struct {
	Label        string   `json:"label"`
	Paper        Metrics  `json:"paper"`
	RulesOnly    Metrics  `json:"rules_only"`
	Note         string   `json:"note"`
	Difference   *float64 `json:"net_pnl_difference"` // paper minus rules-only
	AIVetoes     int      `json:"ai_vetoes_since_start"`
	CodeEligible int      `json:"code_eligible_since_start"`
}

func (t *Intraday) comparison() ShadowComparison {
	c := ShadowComparison{
		Label: "HYPOTHETICAL rules-only portfolio: every setup that passed the coded checks is taken, whatever the AI said. Not real paper trades.",
		Paper: ComputeMetrics(t.Book.Closed(), t.Book.Starting()),
		Note:  "Identical capital, sizing, limits, exits and costs. The rules-only side enters at the signal price with no live re-quote or drift check, so small differences are expected.",
	}
	if t.Shadow != nil {
		c.RulesOnly = ComputeMetrics(t.Shadow.Closed(), t.Shadow.Starting())
		d := round2(c.Paper.NetPnL - c.RulesOnly.NetPnL)
		c.Difference = &d
	}
	return c
}

func checkNames(failed []string) []string {
	var short []string
	for _, f := range failed {
		if i := strings.Index(f, ":"); i > 0 {
			short = append(short, f[:i])
		} else {
			short = append(short, f)
		}
	}
	return short
}

// persistSeen saves today's examined bars so a restart cannot repeat a scan.
func (t *Intraday) persistSeen() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.st.Seen = t.st.Seen[:0]
	for k := range t.seen {
		t.st.Seen = append(t.st.Seen, k)
	}
	t.save()
}

// event records something worth showing in the session report (capped).
func (t *Intraday) event(msg string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.st.Events) < 200 {
		t.st.Events = append(t.st.Events, msg)
		t.save()
	}
}
