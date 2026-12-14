package stocks

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// Candle is one OHLCV bar. Time is the bar's open time.
type Candle struct {
	Time   time.Time `json:"time"`
	Open   float64   `json:"open"`
	High   float64   `json:"high"`
	Low    float64   `json:"low"`
	Close  float64   `json:"close"`
	Volume float64   `json:"volume"`
}

// Instrument is an NSE equity from Upstox's instrument master.
type Instrument struct {
	Symbol string `json:"symbol"`
	Name   string `json:"name"`
	Key    string `json:"instrument_key"`
	Series string `json:"series,omitempty"` // EQ | BE (BE = trade-to-trade)
}

const (
	upstoxAPI        = "https://api.upstox.com"
	upstoxInstrument = "https://assets.upstox.com/market-quote/instruments/exchange/NSE.json.gz"
)

// builtin lets the page work for popular stocks before (or without) the
// instrument master download. Keys are "NSE_EQ|<ISIN>".
var builtin = map[string]Instrument{
	"RELIANCE":   {"RELIANCE", "Reliance Industries", "NSE_EQ|INE002A01018", "EQ"},
	"TCS":        {"TCS", "Tata Consultancy Services", "NSE_EQ|INE467B01029", "EQ"},
	"HDFCBANK":   {"HDFCBANK", "HDFC Bank", "NSE_EQ|INE040A01034", "EQ"},
	"INFY":       {"INFY", "Infosys", "NSE_EQ|INE009A01021", "EQ"},
	"ICICIBANK":  {"ICICIBANK", "ICICI Bank", "NSE_EQ|INE090A01021", "EQ"},
	"SBIN":       {"SBIN", "State Bank of India", "NSE_EQ|INE062A01020", "EQ"},
	"BHARTIARTL": {"BHARTIARTL", "Bharti Airtel", "NSE_EQ|INE397D01024", "EQ"},
	"ITC":        {"ITC", "ITC", "NSE_EQ|INE154A01025", "EQ"},
	"LT":         {"LT", "Larsen & Toubro", "NSE_EQ|INE018A01030", "EQ"},
	"HINDUNILVR": {"HINDUNILVR", "Hindustan Unilever", "NSE_EQ|INE030A01027", "EQ"},
	"AXISBANK":   {"AXISBANK", "Axis Bank", "NSE_EQ|INE238A01034", "EQ"},
	"KOTAKBANK":  {"KOTAKBANK", "Kotak Mahindra Bank", "NSE_EQ|INE237A01028", "EQ"},
	"MARUTI":     {"MARUTI", "Maruti Suzuki", "NSE_EQ|INE585B01010", "EQ"},
	"SUNPHARMA":  {"SUNPHARMA", "Sun Pharmaceutical", "NSE_EQ|INE044A01036", "EQ"},
	"WIPRO":      {"WIPRO", "Wipro", "NSE_EQ|INE075A01022", "EQ"},
	"ASIANPAINT": {"ASIANPAINT", "Asian Paints", "NSE_EQ|INE021A01026", "EQ"},
	"BAJFINANCE": {"BAJFINANCE", "Bajaj Finance", "NSE_EQ|INE296A01032", "EQ"},
	"TITAN":      {"TITAN", "Titan Company", "NSE_EQ|INE280A01028", "EQ"},
	"NTPC":       {"NTPC", "NTPC", "NSE_EQ|INE733E01010", "EQ"},
	"TATASTEEL":  {"TATASTEEL", "Tata Steel", "NSE_EQ|INE081A01020", "EQ"},
}

// Upstox reads market data from Upstox's free API. The access token is
// optional for historical candles, but sent when configured.
type Upstox struct {
	token   string
	tokenFn func() string // logged-in account token, preferred when set
	http    *http.Client

	mu          sync.RWMutex
	instruments map[string]Instrument
	loaded      bool
	loading     bool
}

func NewUpstox(accessToken string) *Upstox {
	u := &Upstox{
		token:       strings.TrimSpace(accessToken),
		http:        &http.Client{Timeout: 20 * time.Second},
		instruments: map[string]Instrument{},
	}
	for k, v := range builtin {
		u.instruments[k] = v
	}
	return u
}

// SetTokenSource makes market-data calls use the logged-in account's token.
func (u *Upstox) SetTokenSource(fn func() string) { u.tokenFn = fn }

// LoadInstruments downloads the NSE instrument master (~several MB gz) so any
// NSE equity can be looked up by its trading symbol. Safe to call in a goroutine.
func (u *Upstox) LoadInstruments(ctx context.Context) error {
	u.mu.Lock()
	if u.loaded || u.loading {
		u.mu.Unlock()
		return nil
	}
	u.loading = true
	u.mu.Unlock()
	defer func() { u.mu.Lock(); u.loading = false; u.mu.Unlock() }()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, upstoxInstrument, nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 90 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("instrument master: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("instrument master: HTTP %d", resp.StatusCode)
	}
	gz, err := gzip.NewReader(resp.Body)
	if err != nil {
		return fmt.Errorf("instrument master gzip: %w", err)
	}
	defer gz.Close()

	var rows []struct {
		Segment        string `json:"segment"`
		InstrumentType string `json:"instrument_type"`
		TradingSymbol  string `json:"trading_symbol"`
		Name           string `json:"name"`
		InstrumentKey  string `json:"instrument_key"`
	}
	if err := json.NewDecoder(gz).Decode(&rows); err != nil {
		return fmt.Errorf("instrument master decode: %w", err)
	}
	m := make(map[string]Instrument, 3000)
	for _, r := range rows {
		if r.Segment != "NSE_EQ" || (r.InstrumentType != "EQ" && r.InstrumentType != "BE") {
			continue
		}
		sym := strings.ToUpper(r.TradingSymbol)
		m[sym] = Instrument{Symbol: sym, Name: r.Name, Key: r.InstrumentKey, Series: r.InstrumentType}
	}
	if len(m) == 0 {
		return fmt.Errorf("instrument master: no NSE equities found")
	}
	u.mu.Lock()
	for k, v := range builtin {
		if _, ok := m[k]; !ok {
			m[k] = v
		}
	}
	u.instruments = m
	u.loaded = true
	u.mu.Unlock()
	return nil
}

// Lookup resolves a trading symbol (e.g. "RELIANCE") to its instrument.
func (u *Upstox) Lookup(symbol string) (Instrument, bool) {
	u.mu.RLock()
	defer u.mu.RUnlock()
	in, ok := u.instruments[strings.ToUpper(strings.TrimSpace(symbol))]
	return in, ok
}

// Search returns up to n instruments whose symbol or name matches q.
func (u *Upstox) Search(q string, n int) []Instrument {
	q = strings.ToUpper(strings.TrimSpace(q))
	if q == "" {
		return nil
	}
	u.mu.RLock()
	defer u.mu.RUnlock()
	var exact, prefix, contains []Instrument
	for sym, in := range u.instruments {
		name := strings.ToUpper(in.Name)
		switch {
		case sym == q:
			exact = append(exact, in)
		case strings.HasPrefix(sym, q) || strings.HasPrefix(name, q):
			prefix = append(prefix, in)
		case strings.Contains(sym, q) || strings.Contains(name, q):
			contains = append(contains, in)
		}
	}
	byLen := func(s []Instrument) {
		sort.Slice(s, func(i, j int) bool {
			if len(s[i].Symbol) != len(s[j].Symbol) {
				return len(s[i].Symbol) < len(s[j].Symbol)
			}
			return s[i].Symbol < s[j].Symbol
		})
	}
	byLen(prefix)
	byLen(contains)
	out := append(append(exact, prefix...), contains...)
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// DailyCandles returns roughly `days` calendar days of daily bars, oldest first,
// with today's bar built from intraday candles while the market is open.
func (u *Upstox) DailyCandles(ctx context.Context, key string, days int) ([]Candle, error) {
	ist := time.FixedZone("IST", 5*3600+1800)
	now := time.Now().In(ist)
	to := now.Format("2006-01-02")
	from := now.AddDate(0, 0, -days).Format("2006-01-02")
	k := url.PathEscape(key)

	candles, err := u.fetch(ctx, fmt.Sprintf("/v3/historical-candle/%s/days/1/%s/%s", k, to, from))
	if err != nil {
		// v2 fallback for accounts/regions where v3 misbehaves.
		var err2 error
		candles, err2 = u.fetch(ctx, fmt.Sprintf("/v2/historical-candle/%s/day/%s/%s", k, to, from))
		if err2 != nil {
			return nil, err
		}
	}

	// Today's session (historical endpoints usually end at the previous close).
	intra, err := u.fetch(ctx, fmt.Sprintf("/v3/historical-candle/intraday/%s/minutes/30", k))
	if err != nil {
		intra, _ = u.fetch(ctx, fmt.Sprintf("/v2/historical-candle/intraday/%s/30minute", k))
	}
	if len(intra) > 0 {
		day := Candle{Time: time.Date(intra[0].Time.In(ist).Year(), intra[0].Time.In(ist).Month(), intra[0].Time.In(ist).Day(), 0, 0, 0, 0, ist),
			Open: intra[0].Open, High: intra[0].High, Low: intra[0].Low}
		for _, c := range intra {
			if c.High > day.High {
				day.High = c.High
			}
			if c.Low < day.Low {
				day.Low = c.Low
			}
			day.Close = c.Close
			day.Volume += c.Volume
		}
		if n := len(candles); n == 0 || !sameDay(candles[n-1].Time.In(ist), day.Time) {
			candles = append(candles, day)
		}
	}
	if len(candles) == 0 {
		return nil, fmt.Errorf("no candles returned for %s", key)
	}
	return candles, nil
}

func sameDay(a, b time.Time) bool {
	return a.Year() == b.Year() && a.YearDay() == b.YearDay()
}

// fetch calls a candle endpoint and returns bars oldest-first.
func (u *Upstox) fetch(ctx context.Context, path string) ([]Candle, error) {
	return u.fetchURL(ctx, upstoxAPI+path)
}

func (u *Upstox) fetchURL(ctx context.Context, fullURL string) ([]Candle, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	tok := u.token
	if u.tokenFn != nil {
		if t := u.tokenFn(); t != "" {
			tok = t
		}
	}
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := u.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("upstox: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != 200 {
		msg := string(body)
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return nil, fmt.Errorf("upstox HTTP %d: %s", resp.StatusCode, msg)
	}
	var out struct {
		Status string `json:"status"`
		Data   struct {
			Candles [][]any `json:"candles"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("upstox decode: %w", err)
	}
	candles := make([]Candle, 0, len(out.Data.Candles))
	for _, row := range out.Data.Candles {
		if len(row) < 6 {
			continue
		}
		ts, _ := row[0].(string)
		t, err := time.Parse(time.RFC3339, ts)
		if err != nil {
			continue
		}
		candles = append(candles, Candle{Time: t, Open: num(row[1]), High: num(row[2]), Low: num(row[3]), Close: num(row[4]), Volume: num(row[5])})
	}
	// Upstox returns newest first.
	sort.Slice(candles, func(i, j int) bool { return candles[i].Time.Before(candles[j].Time) })
	return candles, nil
}

func num(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case json.Number:
		f, _ := x.Float64()
		return f
	}
	return 0
}

// Symbols returns every loaded NSE equity (the whole market, ~2,000 names).
func (u *Upstox) Symbols() []Instrument {
	u.mu.RLock()
	defer u.mu.RUnlock()
	out := make([]Instrument, 0, len(u.instruments))
	for _, in := range u.instruments {
		out = append(out, in)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Symbol < out[j].Symbol })
	return out
}
