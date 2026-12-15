package intraday

import (
	"context"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

// universe is a fixed Nifty-100-style list of large, liquid NSE stocks.
// Symbols Upstox does not know are skipped at runtime.
var universe = strings.Fields(`
RELIANCE TCS HDFCBANK INFY ICICIBANK SBIN BHARTIARTL ITC LT HINDUNILVR AXISBANK KOTAKBANK MARUTI SUNPHARMA WIPRO
ASIANPAINT BAJFINANCE TITAN NTPC TATASTEEL ADANIENT ADANIPORTS ULTRACEMCO POWERGRID ONGC COALINDIA JSWSTEEL TATAMOTORS
M&M BAJAJFINSV HCLTECH TECHM NESTLEIND INDUSINDBK GRASIM CIPLA DRREDDY EICHERMOT HEROMOTOCO BPCL HINDALCO APOLLOHOSP
DIVISLAB BRITANNIA SBILIFE HDFCLIFE TATACONSUM BAJAJ-AUTO SHRIRAMFIN LTIM DMART PIDILITIND SIEMENS HAL BEL IOC GAIL
VEDL DLF TRENT ZOMATO JIOFIN ADANIPOWER AMBUJACEM BANKBARODA PNB CANBK IRCTC INDIGO TVSMOTOR CHOLAFIN MUTHOOTFIN
GODREJCPL DABUR HAVELLS ICICIPRULI ICICIGI SBICARD LUPIN AUROPHARMA TORNTPHARM MARICO COLPAL BERGEPAINT SRF
POLYCAB ABB TATAPOWER NHPC RECLTD PFC IDFCFIRSTB FEDERALBNK BHEL SAIL NMDC LICI MOTHERSON BOSCHLTD
`)

// WLItem is a stock on today's watchlist.
type WLItem struct {
	Symbol      string  `json:"symbol"`
	Name        string  `json:"name,omitempty"`
	Price       float64 `json:"price"`
	TradedValue float64 `json:"avg_traded_value_cr"`
	ATRPct      float64 `json:"atr_pct"`
	PrevClose   float64 `json:"prev_close"`
}

// BuildWatchlist filters the universe to 10–20 liquid, freely moving stocks:
// average traded value (20 days) above minCr crore, price above minPrice,
// daily ATR between 1% and 4% of price. Best-effort: lookups that fail are
// skipped. Names with a results/board-meeting headline in the last day are
// dropped (conservative: we'd rather skip than trade into an event).
func BuildWatchlist(ctx context.Context, m Market, minCr, minPrice float64, maxN int, log func(string)) []WLItem {
	type res struct {
		it WLItem
		ok bool
	}
	out := make([]res, len(universe))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 3)
	for i, sym := range universe {
		wg.Add(1)
		go func(i int, sym string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return
			}
			c, err := m.Daily(ctx, sym, 45)
			if err != nil || len(c) < 22 {
				return
			}
			// drop an in-progress "today" bar when computing the stats
			now := time.Now().In(IST).Format("2006-01-02")
			if c[len(c)-1].Time.In(IST).Format("2006-01-02") == now {
				c = c[:len(c)-1]
			}
			if len(c) < 21 {
				return
			}
			win := c[len(c)-20:]
			var tv float64
			for _, k := range win {
				tv += k.Close * k.Volume
			}
			tv /= 20 * 1e7 // ₹ crore
			px := c[len(c)-1].Close
			atrPct := ATR(c, 14) / px * 100
			if px < minPrice || tv < minCr || atrPct < 1 || atrPct > 4 || math.IsNaN(atrPct) {
				return
			}
			out[i] = res{WLItem{Symbol: sym, Price: round2(px), TradedValue: round2(tv), ATRPct: round2(atrPct), PrevClose: px}, true}
			time.Sleep(100 * time.Millisecond)
		}(i, sym)
	}
	wg.Wait()
	var items []WLItem
	for _, r := range out {
		if r.ok {
			items = append(items, r.it)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].TradedValue > items[j].TradedValue })
	var keep []WLItem
	for _, it := range items {
		if len(keep) >= maxN {
			break
		}
		if m.EventToday(ctx, it.Symbol) {
			if log != nil {
				log("skipping " + it.Symbol + ": results/board-meeting headline today")
			}
			continue
		}
		keep = append(keep, it)
	}
	return keep
}
