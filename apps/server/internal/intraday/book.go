package intraday

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	SideLong  = "long"
	SideShort = "short"

	// DefaultCapital is the starting paper capital. Only the operator changes
	// it (Reset); the trader never does.
	DefaultCapital = 100000.0
)

// Position is an open intraday position. It is always closed the same day.
type Position struct {
	Symbol      string    `json:"symbol"`
	Name        string    `json:"name,omitempty"`
	Side        string    `json:"side"`
	Qty         int       `json:"qty"`
	Entry       float64   `json:"entry"`
	Stop        float64   `json:"stop"`
	InitialStop float64   `json:"initial_stop"`
	Target      float64   `json:"target"`
	OpenedAt    time.Time `json:"opened_at"`
	DecisionID  string    `json:"decision_id,omitempty"`
	Setup       string    `json:"setup,omitempty"`
	ORHigh      float64   `json:"or_high,omitempty"`
	ORLow       float64   `json:"or_low,omitempty"`
	MaxFavR     float64   `json:"max_fav_r"` // best unrealised R seen so far
	Trailing    bool      `json:"trailing"`  // stop already moved to breakeven
	ExpectedPx  float64   `json:"expected_px,omitempty"`
}

// RiskPerShare is the initial entry-to-stop distance.
func (p *Position) RiskPerShare() float64 { return math.Abs(p.Entry - p.InitialStop) }

// Trade is one fill. Closing trades carry the P&L.
type Trade struct {
	ID         int       `json:"id"`
	Time       time.Time `json:"time"`
	Symbol     string    `json:"symbol"`
	Side       string    `json:"side"` // BUY | SELL | SHORT | COVER
	Qty        int       `json:"qty"`
	Price      float64   `json:"price"`
	Value      float64   `json:"value"`
	Gross      float64   `json:"gross,omitempty"`
	Costs      float64   `json:"costs,omitempty"`
	Net        float64   `json:"net,omitempty"`
	R          float64   `json:"r,omitempty"` // net P&L in multiples of the planned risk
	Slippage   float64   `json:"slippage,omitempty"`
	Source     string    `json:"source"` // ai | stop-loss | target | trailing-stop | time-stop | invalidation | square-off | kill-switch | loss-limit
	Note       string    `json:"note,omitempty"`
	DecisionID string    `json:"decision_id,omitempty"`
	Closing    bool      `json:"closing"`
}

type bookState struct {
	StartingCash float64              `json:"starting_cash"`
	Cash         float64              `json:"cash"`
	Realised     float64              `json:"realised"` // net of costs
	Positions    map[string]*Position `json:"positions"`
	Trades       []Trade              `json:"trades"`
	NextID       int                  `json:"next_id"`
	Peak         float64              `json:"peak"`
	CreatedAt    time.Time            `json:"created_at"`
}

// Book is the intraday paper account (<dataDir>/intraday_book.json).
type Book struct {
	path  string
	costs Costs
	slip  float64
	mu    sync.Mutex
	st    bookState
}

func NewBook(dataDir string, c Costs, slippagePct float64) *Book {
	b := &Book{path: filepath.Join(dataDir, "intraday_book.json"), costs: c, slip: slippagePct}
	if raw, err := os.ReadFile(b.path); err == nil && json.Unmarshal(raw, &b.st) == nil && b.st.StartingCash > 0 {
		if b.st.Positions == nil {
			b.st.Positions = map[string]*Position{}
		}
		return b
	}
	b.reset(DefaultCapital)
	return b
}

func (b *Book) reset(capital float64) {
	b.st = bookState{StartingCash: capital, Cash: capital, Positions: map[string]*Position{}, NextID: 1, Peak: capital, CreatedAt: time.Now()}
}

func (b *Book) save() error {
	if b.path == "" {
		return nil
	}
	raw, _ := json.MarshalIndent(b.st, "", "  ")
	if err := os.MkdirAll(filepath.Dir(b.path), 0o755); err != nil {
		return err
	}
	tmp := b.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, b.path)
}

// Reset wipes the account and sets new capital. Operator only.
func (b *Book) Reset(capital float64) error {
	if capital < 1000 {
		return fmt.Errorf("capital must be at least ₹1,000")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reset(capital)
	return b.save()
}

func (b *Book) equityLocked(prices map[string]float64) float64 {
	e := b.st.Cash
	for s, p := range b.st.Positions {
		px := prices[s]
		if px == 0 {
			px = p.Entry
		}
		if p.Side == SideShort {
			e -= px * float64(p.Qty)
		} else {
			e += px * float64(p.Qty)
		}
	}
	return e
}

// Equity is cash plus open positions marked at prices (entry when unknown).
func (b *Book) Equity(prices map[string]float64) float64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.equityLocked(prices)
}

// Starting is the account's starting capital.
func (b *Book) Starting() float64 { b.mu.Lock(); defer b.mu.Unlock(); return b.st.StartingCash }

// Positions is a copy of the open positions.
func (b *Book) Positions() []Position {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Position, 0, len(b.st.Positions))
	for _, p := range b.st.Positions {
		out = append(out, *p)
	}
	return out
}

func (b *Book) Position(sym string) (Position, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if p, ok := b.st.Positions[sym]; ok {
		return *p, true
	}
	return Position{}, false
}

// Fill applies assumed slippage against the trader: buys fill higher, sells lower.
func (b *Book) fill(px float64, buying bool) float64 {
	if buying {
		return round2(px * (1 + b.slip/100))
	}
	return round2(px * (1 - b.slip/100))
}

// OpenOrder is a request to open a position at the expected price.
type OpenOrder struct {
	Symbol, Name, Side, Setup, DecisionID string
	Qty                                   int
	Price                                 float64
	Stop, Target                          float64
	ORHigh, ORLow                         float64
	At                                    time.Time
	Note                                  string
}

// Open fills an entry. The caller has already passed the guard.
func (b *Book) Open(o OpenOrder) (*Trade, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	o.Symbol = strings.ToUpper(o.Symbol)
	if o.Qty <= 0 || o.Price <= 0 {
		return nil, fmt.Errorf("invalid order")
	}
	if _, ok := b.st.Positions[o.Symbol]; ok {
		return nil, fmt.Errorf("already in %s: no adding to positions", o.Symbol)
	}
	long := o.Side == SideLong
	if long && o.Stop >= o.Price || !long && o.Stop <= o.Price {
		return nil, fmt.Errorf("stop-loss is on the wrong side of the entry")
	}
	px := b.fill(o.Price, long)
	value := float64(o.Qty) * px
	if long {
		if value > b.st.Cash+0.01 {
			return nil, fmt.Errorf("not enough paper cash for %s", o.Symbol)
		}
		b.st.Cash -= value
	} else {
		b.st.Cash += value // proceeds held; liability is marked in equity
	}
	at := o.At
	if at.IsZero() {
		at = time.Now()
	}
	b.st.Positions[o.Symbol] = &Position{Symbol: o.Symbol, Name: o.Name, Side: o.Side, Qty: o.Qty, Entry: px, Stop: round2(o.Stop),
		InitialStop: round2(o.Stop), Target: round2(o.Target), OpenedAt: at, DecisionID: o.DecisionID, Setup: o.Setup,
		ORHigh: o.ORHigh, ORLow: o.ORLow, ExpectedPx: o.Price}
	side := "BUY"
	if !long {
		side = "SHORT"
	}
	t := Trade{ID: b.st.NextID, Time: at, Symbol: o.Symbol, Side: side, Qty: o.Qty, Price: px, Value: round2(value), Source: "ai",
		Note: o.Note, DecisionID: o.DecisionID, Slippage: round2(math.Abs(px-o.Price) * float64(o.Qty))}
	b.st.NextID++
	b.st.Trades = append(b.st.Trades, t)
	if err := b.save(); err != nil {
		return nil, err
	}
	return &t, nil
}

// Close exits a whole position at px (the caller's expected exit price).
func (b *Book) Close(sym string, px float64, source, note string, at time.Time) (*Trade, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	sym = strings.ToUpper(sym)
	p := b.st.Positions[sym]
	if p == nil {
		return nil, fmt.Errorf("no open position in %s", sym)
	}
	if px <= 0 {
		return nil, fmt.Errorf("no price for %s", sym)
	}
	long := p.Side == SideLong
	fillPx := b.fill(px, !long) // closing a long sells (lower), closing a short buys (higher)
	q := float64(p.Qty)
	var gross float64
	if long {
		gross = (fillPx - p.Entry) * q
		b.st.Cash += fillPx * q
	} else {
		gross = (p.Entry - fillPx) * q
		b.st.Cash -= fillPx * q
	}
	costs := b.costs.RoundTrip(p.Side, p.Qty, p.Entry, fillPx)
	net := gross - costs
	b.st.Realised += net
	r := 0.0
	if risk := p.RiskPerShare() * q; risk > 0 {
		r = net / risk
	}
	side := "SELL"
	if !long {
		side = "COVER"
	}
	if at.IsZero() {
		at = time.Now()
	}
	t := Trade{ID: b.st.NextID, Time: at, Symbol: sym, Side: side, Qty: p.Qty, Price: fillPx, Value: round2(fillPx * q), Gross: round2(gross),
		Costs: round2(costs), Net: round2(net), R: round2(r), Source: source, Note: note, DecisionID: p.DecisionID, Closing: true,
		Slippage: round2(math.Abs(fillPx-px) * q)}
	b.st.NextID++
	b.st.Trades = append(b.st.Trades, t)
	delete(b.st.Positions, sym)
	if e := b.equityLocked(nil); e > b.st.Peak {
		b.st.Peak = e
	}
	if err := b.save(); err != nil {
		return nil, err
	}
	return &t, nil
}

// TightenStop moves a stop closer to the price. Widening is refused.
func (b *Book) TightenStop(sym string, stop float64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.st.Positions[sym]
	if p == nil {
		return false
	}
	stop = round2(stop)
	if p.Side == SideLong && stop <= p.Stop || p.Side == SideShort && stop >= p.Stop {
		return false
	}
	p.Stop = stop
	_ = b.save()
	return true
}

// Touch updates a position's best-R and trailing flag.
func (b *Book) Touch(sym string, maxFavR float64, trailing bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if p := b.st.Positions[sym]; p != nil {
		if maxFavR > p.MaxFavR {
			p.MaxFavR = maxFavR
		}
		if trailing {
			p.Trailing = true
		}
		_ = b.save()
	}
}

// Peak is the highest closed-equity seen (for the drawdown pause).
func (b *Book) Peak() float64 { b.mu.Lock(); defer b.mu.Unlock(); return b.st.Peak }

// DayStats summarises one IST trading day from the trade list.
type DayStats struct {
	Day          string  `json:"day"`
	Entries      int     `json:"entries"`
	Closed       int     `json:"closed"`
	Wins         int     `json:"wins"`
	Losses       int     `json:"losses"`
	ConsecLosses int     `json:"consecutive_losses"`
	RealisedNet  float64 `json:"realised_net"`
	Costs        float64 `json:"costs"`
	Slippage     float64 `json:"slippage"`
}

func (b *Book) Day(t time.Time) DayStats {
	b.mu.Lock()
	defer b.mu.Unlock()
	day := t.In(IST).Format("2006-01-02")
	ds := DayStats{Day: day}
	for _, tr := range b.st.Trades {
		if tr.Time.In(IST).Format("2006-01-02") != day {
			continue
		}
		ds.Slippage += tr.Slippage
		if !tr.Closing {
			ds.Entries++
			continue
		}
		ds.Closed++
		ds.RealisedNet += tr.Net
		ds.Costs += tr.Costs
		if tr.Net > 0 {
			ds.Wins++
			ds.ConsecLosses = 0
		} else {
			ds.Losses++
			ds.ConsecLosses++
		}
	}
	ds.RealisedNet, ds.Costs, ds.Slippage = round2(ds.RealisedNet), round2(ds.Costs), round2(ds.Slippage)
	return ds
}

// DayStartEquity is the closed equity before the day's first trade.
func (b *Book) DayStartEquity(t time.Time) float64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	day := t.In(IST).Format("2006-01-02")
	eq := b.st.StartingCash
	for _, tr := range b.st.Trades {
		if tr.Closing && tr.Time.In(IST).Format("2006-01-02") < day {
			eq += tr.Net
		}
	}
	return eq
}

// RecentTrades returns the newest n trades, newest first.
func (b *Book) RecentTrades(n int) []Trade {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := b.st.Trades
	out := make([]Trade, 0, n)
	for i := len(t) - 1; i >= 0 && len(out) < n; i-- {
		out = append(out, t[i])
	}
	return out
}

// Closed returns all closing trades, oldest first.
func (b *Book) Closed() []Trade {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []Trade
	for _, t := range b.st.Trades {
		if t.Closing {
			out = append(out, t)
		}
	}
	return out
}

// Exposure is the total rupee value of open positions at prices.
func (b *Book) Exposure(prices map[string]float64) float64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	var e float64
	for s, p := range b.st.Positions {
		px := prices[s]
		if px == 0 {
			px = p.Entry
		}
		e += px * float64(p.Qty)
	}
	return e
}

// Realised is the all-time net realised P&L.
func (b *Book) Realised() float64 { b.mu.Lock(); defer b.mu.Unlock(); return b.st.Realised }
