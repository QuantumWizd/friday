package intraday

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
)

// NewMemBook is an isolated in-memory account: nothing is ever written to
// disk. The backtester uses it so a replay cannot touch a real paper book.
func NewMemBook(capital float64, c Costs, slippagePct float64) *Book {
	b := &Book{costs: c, slip: slippagePct}
	b.reset(capital)
	return b
}

// NewShadowBook is the hypothetical rules-only portfolio (file
// intraday_shadow_book.json). It is never the paper book and never reported
// as real money.
func NewShadowBook(dataDir string, capital float64, c Costs, slippagePct float64) *Book {
	b := &Book{path: filepath.Join(dataDir, "intraday_shadow_book.json"), costs: c, slip: slippagePct}
	if raw, err := os.ReadFile(b.path); err == nil && json.Unmarshal(raw, &b.st) == nil && b.st.StartingCash > 0 {
		if b.st.Positions == nil {
			b.st.Positions = map[string]*Position{}
		}
		return b
	}
	b.reset(capital)
	return b
}

// Discrepancy is something in the book that does not add up.
type Discrepancy struct {
	What string  `json:"what"`
	Want float64 `json:"want,omitempty"`
	Got  float64 `json:"got,omitempty"`
}

func (d Discrepancy) String() string {
	if d.Want == 0 && d.Got == 0 {
		return d.What
	}
	return fmt.Sprintf("%s (expected %.2f, found %.2f)", d.What, d.Want, d.Got)
}

// Reconcile re-derives cash, realised P&L and open positions from the list of
// fills and compares them with what the book holds. Empty means it adds up.
func (b *Book) Reconcile() []Discrepancy {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []Discrepancy
	cash := b.st.StartingCash
	var realised float64
	open := map[string]int{} // symbol -> signed qty from fills
	for _, t := range b.st.Trades {
		switch t.Side {
		case "BUY":
			cash -= t.Value
			open[t.Symbol] += t.Qty
		case "SHORT":
			cash += t.Value
			open[t.Symbol] -= t.Qty
		case "SELL":
			cash += t.Value
			open[t.Symbol] -= t.Qty
		case "COVER":
			cash -= t.Value
			open[t.Symbol] += t.Qty
		default:
			out = append(out, Discrepancy{What: fmt.Sprintf("trade %d has unknown side %q", t.ID, t.Side)})
		}
		if t.Closing {
			realised += t.Net
		}
	}
	if math.Abs(cash-b.st.Cash) > 1 { // fills are rounded to paise, allow ₹1
		out = append(out, Discrepancy{"cash does not match the fills", round2(cash), round2(b.st.Cash)})
	}
	if math.Abs(realised-b.st.Realised) > 1 {
		out = append(out, Discrepancy{"realised P&L does not match the closed trades", round2(realised), round2(b.st.Realised)})
	}
	for sym, q := range open {
		p := b.st.Positions[sym]
		switch {
		case q == 0 && p != nil:
			out = append(out, Discrepancy{What: sym + " is held but its fills net to zero"})
		case q != 0 && p == nil:
			out = append(out, Discrepancy{What: sym + " has an unmatched fill but no open position"})
		case q != 0 && p != nil:
			want := p.Qty
			if p.Side == SideShort {
				want = -p.Qty
			}
			if want != q {
				out = append(out, Discrepancy{What: sym + " quantity does not match the fills", Want: float64(q), Got: float64(want)})
			}
		}
	}
	for sym := range b.st.Positions {
		if _, ok := open[sym]; !ok {
			out = append(out, Discrepancy{What: sym + " is held with no fills"})
		}
	}
	return out
}

// Fills is every fill (entries and exits), oldest first.
func (b *Book) Fills() []Trade {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Trade(nil), b.st.Trades...)
}
