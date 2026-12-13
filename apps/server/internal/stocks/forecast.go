package stocks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Hourly forecasting: one year of hourly NSE bars → four time-series models
// (ARIMAX, SARIMAX, exponential smoothing, LSTM) in forecaster/forecast.py →
// hourly predictions for the next five trading sessions.

const (
	ForecastDays     = 5   // trading sessions to predict
	forecastHistory  = 365 // calendar days of hourly bars used for training
	hourlyTTL        = 10 * time.Minute
	forecastTimeout  = 5*time.Minute + 30*time.Second // under the server's 6-minute WriteTimeout
	forecastContextN = 70                             // recent hourly bars returned for the chart (≈10 sessions)
)

var IST = time.FixedZone("IST", 5*3600+1800)

// HourlyCandles returns about `days` calendar days of 1-hour bars, oldest
// first, including today's bars while the market is open. Upstox serves at
// most one quarter of hourly data per request, so the range is fetched in
// ~85-day slices.
func (u *Upstox) HourlyCandles(ctx context.Context, key string, days int) ([]Candle, error) {
	now := time.Now().In(IST)
	k := url.PathEscape(key)
	seen := map[int64]Candle{}
	var firstErr error
	for end := now; end.After(now.AddDate(0, 0, -days)); end = end.AddDate(0, 0, -86) {
		start := end.AddDate(0, 0, -85)
		if lim := now.AddDate(0, 0, -days); start.Before(lim) {
			start = lim
		}
		cs, err := u.fetch(ctx, fmt.Sprintf("/v3/historical-candle/%s/hours/1/%s/%s", k, end.Format("2006-01-02"), start.Format("2006-01-02")))
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for _, c := range cs {
			seen[c.Time.Unix()] = c
		}
	}
	if intra, err := u.fetch(ctx, fmt.Sprintf("/v3/historical-candle/intraday/%s/hours/1", k)); err == nil {
		for _, c := range intra {
			seen[c.Time.Unix()] = c
		}
	}
	if len(seen) == 0 {
		if firstErr == nil {
			firstErr = fmt.Errorf("no hourly candles returned for %s", key)
		}
		return nil, firstErr
	}
	out := make([]Candle, 0, len(seen))
	for _, c := range seen {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
	return out, nil
}

// HourlyCandles is the cached, symbol-level version used by the forecaster
// and for showing actual prices next to old forecasts.
func (s *Service) HourlyCandles(ctx context.Context, symbol string) (Instrument, []Candle, error) {
	in, err := s.resolve(symbol)
	if err != nil {
		return in, nil, err
	}
	s.mu.Lock()
	if s.hourly == nil {
		s.hourly = map[string]cached[[]Candle]{}
	}
	if s.hourlyLive == nil {
		s.hourlyLive = map[string]time.Time{}
	}
	c, ok := s.hourly[in.Symbol]
	liveAt := s.hourlyLive[in.Symbol]
	s.mu.Unlock()
	if ok && time.Since(c.at) < hourlyTTL {
		// The year of history is cached for 10 minutes, but today's bars are
		// refreshed every minute so the hourly chart stays live.
		if time.Since(liveAt) < candleTTL {
			return in, c.v, nil
		}
		intra, err := s.Upstox.HourlyIntraday(ctx, in.Key)
		s.mu.Lock()
		s.hourlyLive[in.Symbol] = time.Now()
		if err == nil && len(intra) > 0 {
			c.v = mergeCandles(c.v, intra)
			s.hourly[in.Symbol] = cached[[]Candle]{c.v, c.at}
		}
		s.mu.Unlock()
		return in, c.v, nil
	}
	data, err := s.Upstox.HourlyCandles(ctx, in.Key, forecastHistory)
	if err != nil {
		return in, nil, err
	}
	s.mu.Lock()
	s.hourly[in.Symbol] = cached[[]Candle]{data, time.Now()}
	s.hourlyLive[in.Symbol] = time.Now()
	s.mu.Unlock()
	return in, data, nil
}

// HourlyIntraday returns today's 1-hour bars (empty outside market days).
func (u *Upstox) HourlyIntraday(ctx context.Context, key string) ([]Candle, error) {
	return u.fetch(ctx, fmt.Sprintf("/v3/historical-candle/intraday/%s/hours/1", url.PathEscape(key)))
}

// mergeCandles combines two bar lists (b wins on equal times), oldest first.
func mergeCandles(a, b []Candle) []Candle {
	seen := make(map[int64]Candle, len(a)+len(b))
	for _, c := range a {
		seen[c.Time.Unix()] = c
	}
	for _, c := range b {
		seen[c.Time.Unix()] = c
	}
	out := make([]Candle, 0, len(seen))
	for _, c := range seen {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
	return out
}

// ChartHourly returns the last `bars` 1-hour candles with indicator lines
// computed on hourly bars (warmed up on the full year of history).
func (s *Service) ChartHourly(ctx context.Context, symbol string, bars int) (*Chart, error) {
	in, all, err := s.HourlyCandles(ctx, symbol)
	if err != nil {
		return nil, err
	}
	ser := ComputeSeries(all)
	start := 0
	if bars > 0 && len(all) > bars {
		start = len(all) - bars
	}
	cut := func(l Line) Line { return l[start:] }
	return &Chart{Symbol: in.Symbol, Name: in.Name, Candles: all[start:], Updated: time.Now(), Series: Series{
		EMA20: cut(ser.EMA20), EMA50: cut(ser.EMA50), RSI: cut(ser.RSI), MACD: cut(ser.MACD),
		Sig: cut(ser.Sig), Hist: cut(ser.Hist), BBU: cut(ser.BBU), BBL: cut(ser.BBL)}}, nil
}

// sessionSlots returns the bar start times (minutes after midnight, IST) of a
// normal session, learned from the recent data (09:15, 10:15 … 15:15 on NSE).
func sessionSlots(cs []Candle) []int {
	count := map[int]int{}
	days := map[string]bool{}
	from := len(cs) - 20*8
	if from < 0 {
		from = 0
	}
	for _, c := range cs[from:] {
		t := c.Time.In(IST)
		count[t.Hour()*60+t.Minute()]++
		days[t.Format("2006-01-02")] = true
	}
	var slots []int
	for m, n := range count {
		if n*2 >= len(days) { // present on at least half the days
			slots = append(slots, m)
		}
	}
	sort.Ints(slots)
	if len(slots) == 0 {
		slots = []int{9*60 + 15, 10*60 + 15, 11*60 + 15, 12*60 + 15, 13*60 + 15, 14*60 + 15, 15*60 + 15}
	}
	return slots
}

// FutureBars lists the hourly bar times for the next `sessions` trading
// sessions after the last bar (finishing today's session first if it is
// still open — those bars come first). Weekends are skipped; exchange holidays are not known here.
func FutureBars(cs []Candle, sessions int) []time.Time {
	slots := sessionSlots(cs)
	last := cs[len(cs)-1].Time.In(IST)
	day := time.Date(last.Year(), last.Month(), last.Day(), 0, 0, 0, 0, IST)
	var out []time.Time
	for _, m := range slots { // rest of the last bar's session
		if t := day.Add(time.Duration(m) * time.Minute); t.After(last) {
			out = append(out, t)
		}
	}
	for n := 0; n < sessions; {
		day = day.AddDate(0, 0, 1)
		if wd := day.Weekday(); wd == time.Saturday || wd == time.Sunday {
			continue
		}
		for _, m := range slots {
			out = append(out, day.Add(time.Duration(m)*time.Minute))
		}
		n++
	}
	return out
}

// ── the Python forecaster ─────────────────────────────────────────────────

// Forecaster runs the models — preferably in the forecaster service
// (forecaster/server.py in its own Docker container / Railway service, set
// FRIDAY_FORECASTER_URL), otherwise forecaster/forecast.py with a local Python.
type Forecaster struct {
	URL    string // e.g. http://localhost:7090 or http://forecaster.railway.internal:7090
	Python string // local interpreter (only used when URL is empty)
	Script string // local forecast.py

	mu      sync.Mutex
	running map[string]bool
}

// NewForecaster uses the service at serviceURL when set; otherwise it looks
// for forecast.py under dir (default "forecaster") and prefers dir/.venv.
func NewForecaster(serviceURL, dir, python string) *Forecaster {
	f := &Forecaster{URL: strings.TrimRight(strings.TrimSpace(serviceURL), "/"), running: map[string]bool{}}
	if dir == "" {
		dir = "forecaster"
	}
	// Absolute, because the script runs with its own folder as working dir.
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if python == "" {
		python = "python3"
		for _, p := range []string{filepath.Join(dir, ".venv", "bin", "python"), filepath.Join(dir, ".venv", "Scripts", "python.exe")} {
			if _, err := os.Stat(p); err == nil {
				python = p
				break
			}
		}
	}
	f.Python, f.Script = python, filepath.Join(dir, "forecast.py")
	return f
}

// Available reports whether forecasts can run (service configured, or
// forecast.py present locally).
func (f *Forecaster) Available() bool {
	if f == nil {
		return false
	}
	if f.URL != "" {
		return true
	}
	_, err := os.Stat(f.Script)
	return err == nil
}

// Where describes where forecasts run, for logs and the status endpoint.
func (f *Forecaster) Where() string {
	if f == nil {
		return ""
	}
	if f.URL != "" {
		return f.URL
	}
	return f.Python + " " + f.Script
}

// Health asks the forecaster service for its library versions.
func (f *Forecaster) Health(ctx context.Context) (map[string]any, error) {
	if f == nil || f.URL == "" {
		return nil, errors.New("no forecaster service configured")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, f.URL+"/health", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// run sends one request to the service (or the local script) and returns
// forecast.py's JSON output.
func (f *Forecaster) run(ctx context.Context, body []byte) ([]byte, error) {
	if f.URL != "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.URL+"/forecast", bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			if ctx.Err() == context.DeadlineExceeded {
				return nil, fmt.Errorf("forecast took longer than %s", forecastTimeout)
			}
			return nil, fmt.Errorf("forecaster service unreachable at %s (is it running? `make forecaster`): %w", f.URL, err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		if resp.StatusCode != http.StatusOK {
			var e struct {
				Error string `json:"error"`
			}
			if json.Unmarshal(out, &e) == nil && e.Error != "" {
				return nil, errors.New(e.Error)
			}
			return nil, fmt.Errorf("forecaster service: HTTP %d", resp.StatusCode)
		}
		return out, nil
	}

	cmd := exec.CommandContext(ctx, f.Python, filepath.Base(f.Script))
	cmd.Dir = filepath.Dir(f.Script)
	cmd.Stdin = bytes.NewReader(body)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		var e struct {
			Error string `json:"error"`
		}
		msg := err.Error()
		if json.Unmarshal(stdout.Bytes(), &e) == nil && e.Error != "" {
			msg = e.Error
		} else if ctx.Err() == context.DeadlineExceeded {
			msg = "forecast took longer than " + forecastTimeout.String()
		}
		if tail := lastLines(stderr.String(), 4); tail != "" {
			msg += " — " + tail
		}
		return nil, fmt.Errorf("%s (python: %s)", msg, f.Python)
	}
	return stdout.Bytes(), nil
}

// ErrForecastBusy means a forecast for that symbol is already running.
var ErrForecastBusy = errors.New("a forecast for this stock is already running — it takes a minute or two")

// ForecastRun is one finished forecast.
type ForecastRun struct {
	Symbol    string          `json:"symbol"`
	Name      string          `json:"name"`
	Future    []time.Time     `json:"future"`
	Result    json.RawMessage `json:"result"` // forecast.py output
	BestModel string          `json:"best_model"`
	LastClose float64         `json:"last_close"`
	TrainedTo time.Time       `json:"trained_to"`
	Bars      int             `json:"bars"`
	Context   []Candle        `json:"context"` // recent hourly bars for the chart
}

type pyCandle struct {
	Time   string  `json:"time"`
	Close  float64 `json:"close"`
	Volume float64 `json:"volume"`
}

// Forecast trains the four models on a year of hourly bars and predicts the
// next ForecastDays sessions hour by hour. It keeps running if the browser
// disconnects, so the result still gets saved.
func (s *Service) Forecast(ctx context.Context, symbol string) (*ForecastRun, error) {
	f := s.Forecaster
	if !f.Available() {
		return nil, errors.New("forecaster not set up — run `make forecaster` (starts it in Docker) and set FRIDAY_FORECASTER_URL")
	}
	in, cs, err := s.HourlyCandles(ctx, symbol)
	if err != nil {
		return nil, err
	}
	if len(cs) < 300 {
		return nil, fmt.Errorf("only %d hourly bars for %s — need at least 300", len(cs), in.Symbol)
	}

	f.mu.Lock()
	if f.running[in.Symbol] {
		f.mu.Unlock()
		return nil, ErrForecastBusy
	}
	f.running[in.Symbol] = true
	f.mu.Unlock()
	defer func() { f.mu.Lock(); delete(f.running, in.Symbol); f.mu.Unlock() }()

	future := FutureBars(cs, ForecastDays)
	req := map[string]any{"symbol": in.Symbol, "holdout": len(future), "season": len(sessionSlots(cs))}
	pc := make([]pyCandle, len(cs))
	for i, c := range cs {
		pc[i] = pyCandle{Time: c.Time.In(IST).Format(time.RFC3339), Close: c.Close, Volume: c.Volume}
	}
	fut := make([]string, len(future))
	for i, t := range future {
		fut[i] = t.Format(time.RFC3339)
	}
	req["candles"], req["future"] = pc, fut
	body, _ := json.Marshal(req)

	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), forecastTimeout)
	defer cancel()
	out, err := f.run(rctx, body)
	if err != nil {
		return nil, fmt.Errorf("forecaster: %w", err)
	}

	var parsed struct {
		Error     string  `json:"error"`
		LastClose float64 `json:"last_close"`
		Bars      int     `json:"bars"`
		Models    []struct {
			ID       string `json:"id"`
			Error    string `json:"error"`
			Backtest *struct {
				MAPE float64 `json:"mape"`
			} `json:"backtest"`
		} `json:"models"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		return nil, fmt.Errorf("forecaster: bad response: %w", err)
	}
	if parsed.Error != "" {
		return nil, fmt.Errorf("forecaster: %s", parsed.Error)
	}

	run := &ForecastRun{Symbol: in.Symbol, Name: in.Name, Future: future, Result: out,
		LastClose: parsed.LastClose, TrainedTo: cs[len(cs)-1].Time, Bars: parsed.Bars}
	best := 1e18
	for _, m := range parsed.Models {
		if m.Error == "" && m.Backtest != nil && m.Backtest.MAPE < best {
			best, run.BestModel = m.Backtest.MAPE, m.ID
		}
	}
	run.Context = tail(cs, forecastContextN)
	return run, nil
}

// ActualsBetween returns hourly closes between from and to (inclusive) —
// used to score a saved forecast against what really happened.
func (s *Service) ActualsBetween(ctx context.Context, symbol string, from, to time.Time) ([]Candle, error) {
	_, cs, err := s.HourlyCandles(ctx, symbol)
	if err != nil {
		return nil, err
	}
	var out []Candle
	for _, c := range cs {
		if !c.Time.Before(from) && !c.Time.After(to) {
			out = append(out, c)
		}
	}
	return out, nil
}

// RecentHourly returns the last n hourly bars up to (and including) t.
func (s *Service) RecentHourly(ctx context.Context, symbol string, upTo time.Time, n int) []Candle {
	_, cs, err := s.HourlyCandles(ctx, symbol)
	if err != nil {
		return nil
	}
	i := sort.Search(len(cs), func(i int) bool { return cs[i].Time.After(upTo) })
	return tail(cs[:i], n)
}

func tail(cs []Candle, n int) []Candle {
	if len(cs) > n {
		cs = cs[len(cs)-n:]
	}
	return append([]Candle(nil), cs...)
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	out := strings.Join(lines, " | ")
	if len(out) > 400 {
		out = out[len(out)-400:]
	}
	return out
}
