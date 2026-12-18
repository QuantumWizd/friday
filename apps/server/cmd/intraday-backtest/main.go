// intraday-backtest replays Friday's opening-range-breakout rules over a CSV of
// recorded 5-minute candles. It is read-only: no database, no paper book, no
// network, no model calls. The same CSV and flags always give the same trades.
//
//	go run ./cmd/intraday-backtest -csv candles.csv -from 2026-11-01 -to 2026-11-30 -out ./bt-run
//
// CSV: symbol,time,open,high,low,close,volume (time = RFC3339 with offset,
// e.g. 2026-12-07T09:15:00+05:30). It must include NIFTYBEES for the regime.
// Get a CSV from the server: POST /v1/stocks/intraday/backtest saves the
// exact input it used as input.csv next to the ledger.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/raghulr/voice-research-assistant/internal/intraday"
)

func main() {
	csvPath := flag.String("csv", "", "candles CSV (symbol,time,open,high,low,close,volume)")
	from := flag.String("from", "", "first day, yyyy-mm-dd")
	to := flag.String("to", "", "last day, yyyy-mm-dd")
	capital := flag.Float64("capital", intraday.DefaultCapital, "simulated starting capital (₹); never touches the paper book")
	slip := flag.Float64("slippage", -1, "slippage % per leg (default: the live setting)")
	maxWatch := flag.Int("watchlist", 20, "stocks on each day's watchlist")
	minCr := flag.Float64("min-traded-cr", 100, "minimum 20-day average traded value, ₹ crore")
	minPx := flag.Float64("min-price", 50, "minimum price")
	tune := flag.Float64("tune", 0.5, "fraction of days for the tune segment")
	test := flag.Float64("test", 0.25, "fraction of days for the test segment (the rest is the final holdout)")
	out := flag.String("out", "", "directory for ledger.csv, result.json and summary.txt (default: print the summary only)")
	version := flag.String("code-version", "", "code version to record (default: git short revision)")
	flag.Parse()
	if *csvPath == "" || *from == "" || *to == "" {
		flag.Usage()
		os.Exit(2)
	}
	fh, err := os.Open(*csvPath)
	fail(err)
	data, err := intraday.LoadCSV(fh)
	fh.Close()
	fail(err)

	p := intraday.DefaultBTParams()
	p.From, p.To, p.Capital, p.MaxWatch, p.MinTradedCr, p.MinPrice, p.TuneFrac, p.TestFrac = *from, *to, *capital, *maxWatch, *minCr, *minPx, *tune, *test
	if *slip >= 0 {
		p.Limits.SlippagePct = *slip
	}
	p.CodeVersion, p.DataSource = *version, "csv: "+*csvPath
	if p.CodeVersion == "" {
		if b, err := exec.Command("git", "rev-parse", "--short", "HEAD").Output(); err == nil {
			p.CodeVersion = strings.TrimSpace(string(b))
		} else {
			p.CodeVersion = "unknown"
		}
	}
	res, err := intraday.RunBacktest(data, p)
	fail(err)
	fmt.Print(res.Summary())
	for _, w := range res.Coverage.Warnings {
		fmt.Println("warning:", w)
	}
	if *out != "" {
		raw, _ := json.MarshalIndent(res, "", "  ")
		paths, err := intraday.SaveRun(*out, data, res, raw)
		fail(err)
		fmt.Println("saved:", paths["ledger"], paths["result"])
	}
}

func fail(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
