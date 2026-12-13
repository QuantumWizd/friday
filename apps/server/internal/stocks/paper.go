package stocks

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Paper trading: pretend trades at real prices, so a strategy can be judged
// on results before any real money is used. Saved to <dataDir>/paper_book.json.

const (
	DefaultPaperCapital = 100000.0
	maxTradePct         = 0.10 // one trade may use at most 10% of equity
	riskPerTradePct     = 0.01 // size so hitting the stop-loss costs ~1% of equity
)

type PaperPosition struct {
	Symbol   string    `json:"symbol"`
	Name     string    `json:"name"`
	Qty      int       `json:"qty"`
	AvgPrice float64   `json:"avg_price"`
	StopLoss float64   `json:"stop_loss,omitempty"`
	Target   float64   `json:"target,omitempty"`
	OpenedAt time.Time `json:"opened_at"`
}

type PaperTrade struct {
	ID       int       `json:"id"`
	Time     time.Time `json:"time"`
	Symbol   string    `json:"symbol"`
	Side     string    `json:"side"` // BUY | SELL
	Qty      int       `json:"qty"`
	Price    float64   `json:"price"`
	Value    float64   `json:"value"`
	Realised float64   `json:"realised,omitempty"` // SELL only
	Source   string    `json:"source"`             // manual | ai | stop-loss | target
	Note     string    `json:"note,omitempty"`
}

type paperState struct {
	StartingCash float64                   `json:"starting_cash"`
	Cash         float64                   `json:"cash"`
	Realised     float64                   `json:"realised"`
	Positions    map[string]*PaperPosition `json:"positions"`
	Trades       []PaperTrade              `json:"trades"`
	NextID       int                       `json:"next_id"`
	CreatedAt    time.Time                 `json:"created_at"`
}

type PaperBook struct {
	path string
	mu   sync.Mutex
	st   paperState
}

func NewPaperBook(dataDir string) *PaperBook {
	b := &PaperBook{path: filepath.Join(dataDir, "paper_book.json")}
	if raw, err := os.ReadFile(b.path); err == nil && json.Unmarshal(raw, &b.st) == nil && b.st.StartingCash > 0 {
		if b.st.Positions == nil {
			b.st.Positions = map[string]*PaperPosition{}
		}
		return b
	}
	b.reset(DefaultPaperCapital)
	return b
}

func (b *PaperBook) reset(capital float64) {
	b.st = paperState{StartingCash: capital, Cash: capital, Positions: map[string]*PaperPosition{}, NextID: 1, CreatedAt: time.Now()}
}

func (b *PaperBook) save() error {
	if err := os.MkdirAll(filepath.Dir(b.path), 0o700); err != nil {
		return err
	}
	raw, _ := json.MarshalIndent(b.st, "", "  ")
	tmp := b.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, b.path)
}

func (b *PaperBook) Reset(capital float64) error {
	if capital < 1000 || capital > 1e9 {
		return fmt.Errorf("starting capital must be between ₹1,000 and ₹100 crore")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reset(capital)
	return b.save()
}

// equityLocked values open positions at their average price when no live
// price is known (used for sizing).
func (b *PaperBook) equityLocked(prices map[string]float64) float64 {
	e := b.st.Cash
	for s, p := range b.st.Positions {
		px := prices[s]
		if px == 0 {
			px = p.AvgPrice
		}
		e += px * float64(p.Qty)
	}
	return e
}

// SuggestQty sizes a buy: risk ~1% of equity to the stop-loss, and never more
// than 10% of equity in one trade.
func (b *PaperBook) SuggestQty(price, stopLoss float64) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.suggestLocked(price, stopLoss)
}

func (b *PaperBook) suggestLocked(price, stopLoss float64) int {
	if price <= 0 {
		return 0
	}
	eq := b.equityLocked(nil)
	byCap := math.Floor(eq * maxTradePct / price)
	qty := byCap
	if stopLoss > 0 && stopLoss < price {
		byRisk := math.Floor(eq * riskPerTradePct / (price - stopLoss))
		qty = math.Min(byCap, byRisk)
	}
	qty = math.Min(qty, math.Floor(b.st.Cash/price))
	if qty < 0 {
		qty = 0
	}
	return int(qty)
}

type PaperOrder struct {
	Symbol   string  `json:"symbol"`
	Name     string  `json:"name"`
	Side     string  `json:"side"`
	Qty      int     `json:"qty"` // 0 = auto-size (BUY) / sell all (SELL)
	Price    float64 `json:"-"`   // filled server-side from live data
	StopLoss float64 `json:"stop_loss"`
	Target   float64 `json:"target"`
	Source   string  `json:"source"`
	Note     string  `json:"note"`
}

// Place fills a paper order at o.Price and returns the trade.
func (b *PaperBook) Place(o PaperOrder) (*PaperTrade, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	o.Symbol = strings.ToUpper(strings.TrimSpace(o.Symbol))
	o.Side = strings.ToUpper(o.Side)
	if o.Source == "" {
		o.Source = "manual"
	}
	if o.Price <= 0 {
		return nil, fmt.Errorf("no live price for %s", o.Symbol)
	}
	t := PaperTrade{Time: time.Now(), Symbol: o.Symbol, Side: o.Side, Price: round2(o.Price), Source: o.Source, Note: o.Note}
	switch o.Side {
	case "BUY":
		if o.StopLoss >= o.Price {
			return nil, fmt.Errorf("stop-loss must be below the buy price")
		}
		qty := o.Qty
		if qty <= 0 {
			qty = b.suggestLocked(o.Price, o.StopLoss)
		}
		if qty <= 0 {
			return nil, fmt.Errorf("not enough paper cash for even 1 share of %s", o.Symbol)
		}
		cost := float64(qty) * o.Price
		if cost > b.st.Cash+0.01 {
			return nil, fmt.Errorf("not enough paper cash: need %s, have %s", inr(cost), inr(b.st.Cash))
		}
		if cost > b.equityLocked(nil)*maxTradePct+0.01 {
			return nil, fmt.Errorf("order of %s is over the per-trade limit (10%% of equity) — reduce quantity", inr(cost))
		}
		b.st.Cash -= cost
		p := b.st.Positions[o.Symbol]
		if p == nil {
			p = &PaperPosition{Symbol: o.Symbol, Name: o.Name, OpenedAt: time.Now()}
			b.st.Positions[o.Symbol] = p
		}
		p.AvgPrice = (p.AvgPrice*float64(p.Qty) + cost) / float64(p.Qty+qty)
		p.Qty += qty
		if o.StopLoss > 0 {
			p.StopLoss = round2(o.StopLoss)
		}
		if o.Target > 0 {
			p.Target = round2(o.Target)
		}
		t.Qty, t.Value = qty, round2(cost)
	case "SELL":
		p := b.st.Positions[o.Symbol]
		if p == nil || p.Qty == 0 {
			return nil, fmt.Errorf("no paper position in %s to sell (paper mode doesn't short-sell)", o.Symbol)
		}
		qty := o.Qty
		if qty <= 0 || qty > p.Qty {
			qty = p.Qty
		}
		proceeds := float64(qty) * o.Price
		pnl := (o.Price - p.AvgPrice) * float64(qty)
		b.st.Cash += proceeds
		b.st.Realised += pnl
		p.Qty -= qty
		if p.Qty == 0 {
			delete(b.st.Positions, o.Symbol)
		}
		t.Qty, t.Value, t.Realised = qty, round2(proceeds), round2(pnl)
	default:
		return nil, fmt.Errorf("side must be BUY or SELL")
	}
	t.ID = b.st.NextID
	b.st.NextID++
	b.st.Trades = append(b.st.Trades, t)
	if err := b.save(); err != nil {
		return nil, fmt.Errorf("saving paper book: %w", err)
	}
	return &t, nil
}

// CheckExits closes positions whose stop-loss or target was hit.
func (b *PaperBook) CheckExits(prices map[string]float64) []PaperTrade {
	b.mu.Lock()
	var exits []PaperOrder
	for s, p := range b.st.Positions {
		px := prices[s]
		if px <= 0 {
			continue
		}
		switch {
		case p.StopLoss > 0 && px <= p.StopLoss:
			exits = append(exits, PaperOrder{Symbol: s, Side: "SELL", Price: px, Source: "stop-loss", Note: fmt.Sprintf("Stop-loss %.2f hit", p.StopLoss)})
		case p.Target > 0 && px >= p.Target:
			exits = append(exits, PaperOrder{Symbol: s, Side: "SELL", Price: px, Source: "target", Note: fmt.Sprintf("Target %.2f hit", p.Target)})
		}
	}
	b.mu.Unlock()
	var done []PaperTrade
	for _, o := range exits {
		if t, err := b.Place(o); err == nil {
			done = append(done, *t)
		}
	}
	return done
}

func (b *PaperBook) Symbols() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]string, 0, len(b.st.Positions))
	for s := range b.st.Positions {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

type PaperHolding struct {
	PaperPosition
	LastPrice  float64 `json:"last_price"`
	Value      float64 `json:"value"`
	Unrealised float64 `json:"unrealised"`
	PnLPct     float64 `json:"pnl_pct"`
}

type PaperSummary struct {
	StartingCash float64        `json:"starting_cash"`
	Cash         float64        `json:"cash"`
	Invested     float64        `json:"invested"`
	MarketValue  float64        `json:"market_value"`
	Equity       float64        `json:"equity"`
	Realised     float64        `json:"realised"`
	Unrealised   float64        `json:"unrealised"`
	TotalPnL     float64        `json:"total_pnl"`
	TotalPnLPct  float64        `json:"total_pnl_pct"`
	WinRate      float64        `json:"win_rate"` // % of closed trades in profit
	ClosedTrades int            `json:"closed_trades"`
	Positions    []PaperHolding `json:"positions"`
	Trades       []PaperTrade   `json:"trades"` // newest first
	CreatedAt    time.Time      `json:"created_at"`
}

func (b *PaperBook) Summary(prices map[string]float64) PaperSummary {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := PaperSummary{StartingCash: b.st.StartingCash, Cash: round2(b.st.Cash), Realised: round2(b.st.Realised), CreatedAt: b.st.CreatedAt}
	for sym, p := range b.st.Positions {
		px := prices[sym]
		if px == 0 {
			px = p.AvgPrice
		}
		h := PaperHolding{PaperPosition: *p, LastPrice: round2(px)}
		h.AvgPrice = round2(h.AvgPrice)
		h.Value = round2(px * float64(p.Qty))
		h.Unrealised = round2((px - p.AvgPrice) * float64(p.Qty))
		if p.AvgPrice > 0 {
			h.PnLPct = round2((px/p.AvgPrice - 1) * 100)
		}
		s.Invested += p.AvgPrice * float64(p.Qty)
		s.MarketValue += h.Value
		s.Unrealised += h.Unrealised
		s.Positions = append(s.Positions, h)
	}
	sort.Slice(s.Positions, func(i, j int) bool { return s.Positions[i].Symbol < s.Positions[j].Symbol })
	s.Invested, s.MarketValue, s.Unrealised = round2(s.Invested), round2(s.MarketValue), round2(s.Unrealised)
	s.Equity = round2(s.Cash + s.MarketValue)
	s.TotalPnL = round2(s.Equity - s.StartingCash)
	if s.StartingCash > 0 {
		s.TotalPnLPct = round2(s.TotalPnL / s.StartingCash * 100)
	}
	wins := 0
	for i := len(b.st.Trades) - 1; i >= 0; i-- {
		t := b.st.Trades[i]
		if t.Side == "SELL" {
			s.ClosedTrades++
			if t.Realised > 0 {
				wins++
			}
		}
		if len(s.Trades) < 200 {
			s.Trades = append(s.Trades, t)
		}
	}
	if s.ClosedTrades > 0 {
		s.WinRate = round2(float64(wins) / float64(s.ClosedTrades) * 100)
	}
	if s.Positions == nil {
		s.Positions = []PaperHolding{}
	}
	if s.Trades == nil {
		s.Trades = []PaperTrade{}
	}
	return s
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func inr(v float64) string { return fmt.Sprintf("₹%.2f", v) }
