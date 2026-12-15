package intraday

import "math"

// Costs models NSE intraday equity charges (rates as of the broker charge
// sheets; the operator should confirm them with their broker).
type Costs struct {
	BrokerageFlat float64 // per executed order cap, ₹
	BrokeragePct  float64 // % of turnover (lower of this and the flat cap)
	STTSellPct    float64 // on the sell side only
	ExchangePct   float64 // both sides
	SEBIPct       float64 // both sides
	StampBuyPct   float64 // buy side only
	GSTPct        float64 // on brokerage + exchange + SEBI
}

func DefaultCosts() Costs {
	return Costs{BrokerageFlat: 20, BrokeragePct: 0.03, STTSellPct: 0.025, ExchangePct: 0.00297, SEBIPct: 0.0001, StampBuyPct: 0.003, GSTPct: 18}
}

// RoundTrip is the total charges (excluding slippage) for opening and closing
// qty shares. Long: buy at entry, sell at exit. Short: sell at entry, buy at exit.
func (c Costs) RoundTrip(side string, qty int, entry, exit float64) float64 {
	buy, sell := entry, exit
	if side == SideShort {
		buy, sell = exit, entry
	}
	q := float64(qty)
	buyV, sellV := q*buy, q*sell
	brok := func(v float64) float64 { return math.Min(c.BrokerageFlat, v*c.BrokeragePct/100) }
	b := brok(buyV) + brok(sellV)
	ex := (buyV + sellV) * (c.ExchangePct + c.SEBIPct) / 100
	gst := (b + ex) * c.GSTPct / 100
	return b + ex + gst + sellV*c.STTSellPct/100 + buyV*c.StampBuyPct/100
}

// Estimate adds the assumed slippage on both legs, for pre-trade checks.
func (c Costs) Estimate(side string, qty int, entry, exit, slippagePct float64) float64 {
	return c.RoundTrip(side, qty, entry, exit) + 2*float64(qty)*entry*slippagePct/100
}
