package intraday

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// CSV format (one row per 5-minute bar, header required):
//
//	symbol,time,open,high,low,close,volume
//
// time is RFC3339 WITH an offset, e.g. 2026-12-07T09:15:00+05:30. A time
// without an offset is rejected: a wrong timezone silently shifts every
// signal, so it is never guessed.

// LoadCSV reads backtest input.
func LoadCSV(r io.Reader) (BTData, error) {
	cr := csv.NewReader(r)
	rows, err := cr.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("csv: %w", err)
	}
	if len(rows) < 2 || len(rows[0]) < 7 || strings.ToLower(strings.TrimSpace(rows[0][0])) != "symbol" {
		return nil, fmt.Errorf("csv: expected a header row 'symbol,time,open,high,low,close,volume'")
	}
	d := BTData{}
	for i, row := range rows[1:] {
		if len(row) < 7 {
			return nil, fmt.Errorf("csv line %d: need 7 columns", i+2)
		}
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(row[1]))
		if err != nil {
			return nil, fmt.Errorf("csv line %d: time %q must be RFC3339 with an offset such as +05:30 (timezone is never guessed)", i+2, row[1])
		}
		var f [5]float64
		for j := range f {
			if f[j], err = strconv.ParseFloat(strings.TrimSpace(row[2+j]), 64); err != nil {
				return nil, fmt.Errorf("csv line %d: bad number %q", i+2, row[2+j])
			}
		}
		sym := strings.ToUpper(strings.TrimSpace(row[0]))
		d[sym] = append(d[sym], Candle{Time: t, Open: f[0], High: f[1], Low: f[2], Close: f[3], Volume: f[4]})
	}
	return d, nil
}

// WriteCSV saves backtest input so a run can be repeated exactly.
func WriteCSV(w io.Writer, d BTData) error {
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"symbol", "time", "open", "high", "low", "close", "volume"})
	for _, sym := range sortedKeys(d) {
		bars := append([]Candle(nil), d[sym]...)
		sort.SliceStable(bars, func(i, j int) bool { return bars[i].Time.Before(bars[j].Time) })
		for _, b := range bars {
			_ = cw.Write([]string{sym, b.Time.In(IST).Format(time.RFC3339), f(b.Open), f(b.High), f(b.Low), f(b.Close), f(b.Volume)})
		}
	}
	cw.Flush()
	return cw.Error()
}

func f(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// WriteLedgerCSV writes the trade ledger.
func WriteLedgerCSV(w io.Writer, ledger []BTTrade) error {
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"symbol", "side", "qty", "signal_bar", "entered_at", "exited_at", "signal_price", "entry", "stop", "target", "exit", "exit_reason",
		"gross", "costs", "slippage", "net", "r", "stop_and_target_in_one_bar", "day_regime_at_10_00"})
	for _, t := range ledger {
		_ = cw.Write([]string{t.Symbol, t.Side, strconv.Itoa(t.Qty), t.SignalBar.In(IST).Format(time.RFC3339), t.EnteredAt.In(IST).Format(time.RFC3339),
			t.ExitedAt.In(IST).Format(time.RFC3339), f(t.SignalPx), f(t.Entry), f(t.Stop), f(t.Target), f(t.Exit), t.ExitReason,
			f(t.Gross), f(t.Costs), f(t.Slippage), f(t.Net), f(t.R), strconv.FormatBool(t.Ambiguous), t.DayRegime})
	}
	cw.Flush()
	return cw.Error()
}

// History fetches past candles (stocks.Service via ServiceMarket).
type History interface {
	Historical(ctx context.Context, symbol string, minutes int, from, to time.Time) ([]Candle, error)
}

// FetchBacktestData downloads 5-minute candles for the symbols plus the index
// proxy. Symbols that fail are listed, not hidden.
func FetchBacktestData(ctx context.Context, h History, symbols []string, from, to string) (BTData, []string, error) {
	f0, err := time.ParseInLocation("2006-01-02", from, IST)
	if err != nil {
		return nil, nil, fmt.Errorf("from must be yyyy-mm-dd")
	}
	t0, err := time.ParseInLocation("2006-01-02", to, IST)
	if err != nil || t0.Before(f0) {
		return nil, nil, fmt.Errorf("to must be yyyy-mm-dd and not before from")
	}
	// a month of earlier days so the first sessions have history for the watchlist
	f0 = f0.AddDate(0, 0, -10)
	d := BTData{}
	var failed []string
	for _, sym := range append([]string{IndexSymbol}, symbols...) {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		c, err := h.Historical(ctx, sym, 5, f0, t0)
		if err != nil || len(c) == 0 {
			failed = append(failed, sym)
			continue
		}
		d[sym] = c
	}
	if _, ok := d[IndexSymbol]; !ok {
		return nil, failed, fmt.Errorf("could not fetch %s candles (needed for the market regime)", IndexSymbol)
	}
	return d, failed, nil
}

// DefaultUniverse is the fixed live universe, for backtests that are not given a list.
func DefaultUniverse() []string { return append([]string(nil), universe...) }

// SaveRun writes result.json-adjacent files into dir and returns their paths.
func SaveRun(dir string, data BTData, r *BTResult, resultJSON []byte) (map[string]string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	paths := map[string]string{"input": filepath.Join(dir, "input.csv"), "ledger": filepath.Join(dir, "ledger.csv"),
		"result": filepath.Join(dir, "result.json"), "summary": filepath.Join(dir, "summary.txt")}
	in, err := os.Create(paths["input"])
	if err != nil {
		return nil, err
	}
	err = WriteCSV(in, data)
	in.Close()
	if err != nil {
		return nil, err
	}
	lg, err := os.Create(paths["ledger"])
	if err != nil {
		return nil, err
	}
	err = WriteLedgerCSV(lg, r.Ledger)
	lg.Close()
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(paths["result"], resultJSON, 0o644); err != nil {
		return nil, err
	}
	return paths, os.WriteFile(paths["summary"], []byte(r.Summary()), 0o644)
}

// BacktestRequest is what the API accepts.
type BacktestRequest struct {
	From    string   `json:"from"`
	To      string   `json:"to"`
	Symbols []string `json:"symbols"` // empty = the first 30 of the live universe
	Capital float64  `json:"capital"` // simulated; never touches the paper book
}

// BacktestOutput is the result plus where the input and ledger were saved.
type BacktestOutput struct {
	Result *BTResult         `json:"result"`
	Files  map[string]string `json:"files"`
	Failed []string          `json:"symbols_without_data"`
}

// Backtest fetches candles, replays them and saves everything needed to repeat
// the run (input.csv, ledger.csv, result.json). It reads market data only; it
// never touches the paper book, schedules, alerts, model or training tables.
func (t *Intraday) Backtest(ctx context.Context, rq BacktestRequest) (*BacktestOutput, error) {
	if t.History == nil {
		return nil, fmt.Errorf("historical candles are not available on this server")
	}
	syms := rq.Symbols
	if len(syms) == 0 {
		syms = DefaultUniverse()
		if len(syms) > 30 {
			syms = syms[:30]
		}
	}
	if len(syms) > 40 {
		return nil, fmt.Errorf("at most 40 symbols per run")
	}
	f0, e1 := time.Parse("2006-01-02", rq.From)
	t0, e2 := time.Parse("2006-01-02", rq.To)
	if e1 != nil || e2 != nil || t0.Before(f0) {
		return nil, fmt.Errorf("from and to must be yyyy-mm-dd dates, from not after to")
	}
	if t0.Sub(f0) > 120*24*time.Hour {
		return nil, fmt.Errorf("at most 120 days per run")
	}
	data, failed, err := FetchBacktestData(ctx, t.History, syms, rq.From, rq.To)
	if err != nil {
		return nil, err
	}
	p := DefaultBTParams()
	p.From, p.To = rq.From, rq.To
	if rq.Capital > 0 {
		p.Capital = rq.Capital
	}
	p.CodeVersion, p.DataSource = t.CodeVersion, "upstox historical 5-minute candles"
	res, err := RunBacktest(data, p)
	if err != nil {
		return nil, err
	}
	out := &BacktestOutput{Result: res, Failed: failed}
	if t.path != "" {
		raw, _ := json.MarshalIndent(res, "", "  ")
		dir := filepath.Join(filepath.Dir(t.path), "backtest", fmt.Sprintf("%s_%s_%s", rq.From, rq.To, res.InputHash[:8]))
		if out.Files, err = SaveRun(dir, data, res, raw); err != nil {
			return nil, fmt.Errorf("save run: %w", err)
		}
	}
	return out, nil
}
