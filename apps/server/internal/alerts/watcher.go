// Package alerts watches paper positions and real holdings against their
// AI-suggested stop-loss / target and pushes a notification (with a link back
// to Friday) when a level is hit.
package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/raghulr/voice-research-assistant/internal/events"
	"github.com/raghulr/voice-research-assistant/internal/stocks"
	"github.com/raghulr/voice-research-assistant/internal/storage"
)

var ist = func() *time.Location {
	l, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		return time.FixedZone("IST", 5*3600+1800)
	}
	return l
}()

// Pusher is a fallback channel (ntfy).
type Pusher interface {
	IsConfigured() bool
	Notify(ctx context.Context, title, message string) error
}

type Levels interface {
	ListStockAnalyses(ctx context.Context, symbol string, limit int) ([]storage.StockAnalysis, error)
}

type Watcher struct {
	svc       *stocks.Service
	levels    Levels
	tg        *Telegram
	push      Pusher
	baseURL   string
	statePath string
	log       *zap.Logger

	// Events, when set, is told about every message sent so it can be
	// remembered (see internal/events).
	Events *events.Bus

	mu    sync.Mutex
	fired map[string]time.Time // alert key -> when sent
}

func New(svc *stocks.Service, levels Levels, push Pusher, dataDir string, log *zap.Logger) *Watcher {
	base := os.Getenv("FRIDAY_PUBLIC_URL")
	if base == "" {
		if d := os.Getenv("RAILWAY_PUBLIC_DOMAIN"); d != "" {
			base = "https://" + d
		} else {
			base = "http://localhost:7080"
		}
	}
	w := &Watcher{svc: svc, levels: levels, tg: NewTelegramFromEnv(), push: push, baseURL: base,
		statePath: filepath.Join(dataDir, "alerts_state.json"), log: log, fired: map[string]time.Time{}}
	if b, err := os.ReadFile(w.statePath); err == nil {
		_ = json.Unmarshal(b, &w.fired)
	}
	return w
}

func (w *Watcher) ntfyOK() bool { return w.push != nil && w.push.IsConfigured() }

// Enabled: at least one channel can deliver.
func (w *Watcher) Enabled() bool { return w.tg.Configured() || w.ntfyOK() }

func (w *Watcher) Channels() string {
	switch {
	case w.tg.Configured() && w.ntfyOK():
		return "telegram+ntfy(fallback)"
	case w.tg.Configured():
		return "telegram"
	default:
		return "ntfy"
	}
}

func (w *Watcher) link(symbol, view string) string {
	q := url.Values{"symbol": {symbol}, "view": {view}}
	return w.baseURL + "/stocks?" + q.Encode()
}

// notify sends the alert (text plus a link back to Friday) on Telegram, and
// falls back to ntfy if Telegram is unset or fails.
func (w *Watcher) notify(ctx context.Context, title, text, link string) error {
	w.Events.Publish(events.Event{Title: title, Text: text})
	var tgErr error
	if w.tg.Configured() {
		if tgErr = w.tg.Send(ctx, text, link); tgErr == nil {
			return nil
		}
		w.log.Warn("alerts: telegram send failed", zap.Error(tgErr))
	}
	if w.ntfyOK() {
		return w.push.Notify(ctx, title, text+"\n"+link)
	}
	if tgErr != nil {
		return tgErr
	}
	return errors.New("no alert channel configured")
}

// Notify sends a message on the alert channels (Telegram, ntfy fallback);
// other features (the daily brief) reuse it.
func (w *Watcher) Notify(ctx context.Context, title, text, link string) error {
	return w.notify(ctx, title, text, link)
}

// SendTest powers POST /v1/stocks/alerts/test.
func (w *Watcher) SendTest(ctx context.Context) error {
	return w.notify(ctx, "Friday test", "Test alert — Friday can reach you here.", w.baseURL+"/stocks")
}

// MarketOpen: NSE cash session, Mon–Fri 09:15–15:30 IST (+5 min grace).
func MarketOpen(t time.Time) bool {
	t = t.In(ist)
	if t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
		return false
	}
	m := t.Hour()*60 + t.Minute()
	return m >= 9*60+15 && m <= 15*60+35
}

type hit string

const (
	hitNone   hit = ""
	hitTarget hit = "target"
	hitStop   hit = "stop-loss"
)

// evaluate says which level, if any, the price has crossed.
func evaluate(price, stop, target float64) hit {
	switch {
	case price <= 0:
		return hitNone
	case stop > 0 && price <= stop:
		return hitStop
	case target > 0 && price >= target:
		return hitTarget
	}
	return hitNone
}

// Run checks every interval while the market is open, until ctx ends.
func (w *Watcher) Run(ctx context.Context, interval time.Duration) {
	w.log.Info("alerts: watcher started", zap.String("channels", w.Channels()), zap.Duration("every", interval))
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if MarketOpen(time.Now()) {
				w.Tick(ctx)
			}
		}
	}
}

// Tick runs one pass: marks paper positions to market (auto-exits fire the
// OnPaperExit hook) and checks real holdings against their AI levels.
func (w *Watcher) Tick(ctx context.Context) {
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	if w.svc.Paper != nil {
		w.svc.PaperSummary(cctx)
	}
	w.checkHoldings(cctx)
}

func (w *Watcher) checkHoldings(ctx context.Context) {
	acc := w.svc.Account
	if acc == nil || !acc.Status().Connected {
		w.sessionExpired(ctx)
		return
	}
	hs, err := acc.Holdings(ctx)
	if errors.Is(err, stocks.ErrNotConnected) {
		w.sessionExpired(ctx)
		return
	}
	if err != nil {
		w.log.Warn("alerts: holdings", zap.Error(err))
		return
	}
	syms := make([]string, 0, len(hs))
	for _, h := range hs {
		syms = append(syms, h.Symbol)
	}
	prices := w.svc.LivePrices(ctx, syms)
	for _, h := range hs {
		px := prices[h.Symbol]
		if px == 0 {
			px = h.LastPrice
		}
		as, err := w.levels.ListStockAnalyses(ctx, h.Symbol, 1)
		if err != nil || len(as) == 0 {
			continue // no AI levels saved for this stock yet
		}
		a := as[0]
		k := evaluate(px, a.StopLoss, a.Target)
		if k == hitNone {
			w.rearm(h.Symbol) // back inside the band
			continue
		}
		level := a.Target
		if k == hitStop {
			level = a.StopLoss
		}
		key := fmt.Sprintf("hold|%s|%s|%.2f", h.Symbol, k, level)
		if !w.claim(key) {
			continue
		}
		pnl := 0.0
		if h.AveragePrice > 0 {
			pnl = (px - h.AveragePrice) / h.AveragePrice * 100
		}
		var msg string
		if k == hitTarget {
			msg = fmt.Sprintf("%s hit your target ₹%.2f — now ₹%.2f (%+.1f%% vs avg ₹%.2f, qty %.0f). Consider booking profit.", h.Symbol, level, px, pnl, h.AveragePrice, h.Quantity)
		} else {
			msg = fmt.Sprintf("%s fell to your stop-loss ₹%.2f — now ₹%.2f (%+.1f%% vs avg ₹%.2f, qty %.0f). Consider cutting the loss.", h.Symbol, level, px, pnl, h.AveragePrice, h.Quantity)
		}
		w.send(ctx, key, "Friday: "+h.Symbol+" "+string(k), msg, w.link(h.Symbol, "account"))
	}
}

// PaperExits is wired to Service.OnPaperExit: tell the user what the paper
// book just closed.
func (w *Watcher) PaperExits(exits []stocks.PaperTrade) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, t := range exits {
		key := fmt.Sprintf("paper|%d|%d", t.ID, t.Time.Unix())
		if !w.claim(key) {
			continue
		}
		verb := "hit its target"
		if t.Source == "stop-loss" {
			verb = "hit its stop-loss"
		}
		msg := fmt.Sprintf("Paper trade: %s %s — sold %d at ₹%.2f, P&L %+.2f.", t.Symbol, verb, t.Qty, t.Price, t.Realised)
		w.send(ctx, key, "Friday paper: "+t.Symbol, msg, w.link(t.Symbol, "paper"))
	}
}

func (w *Watcher) sessionExpired(ctx context.Context) {
	if w.svc.Account == nil || !w.svc.Account.Configured() {
		return
	}
	key := "session|" + time.Now().In(ist).Format("2006-01-02")
	if !w.claim(key) {
		return
	}
	w.send(ctx, key, "Friday: Upstox login needed",
		"Your Upstox session expired, so real-holding alerts are paused. Reconnect to resume.",
		w.baseURL+"/stocks?view=account")
}

// claim records key as sent; false if it already was.
func (w *Watcher) claim(key string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, ok := w.fired[key]; ok {
		return false
	}
	w.fired[key] = time.Now()
	return true
}

func (w *Watcher) unclaim(key string) {
	w.mu.Lock()
	delete(w.fired, key)
	w.mu.Unlock()
	w.save()
}

func (w *Watcher) rearm(symbol string) {
	w.mu.Lock()
	changed := false
	for _, k := range []hit{hitTarget, hitStop} {
		prefix := "hold|" + symbol + "|" + string(k) + "|"
		for key := range w.fired {
			if len(key) > len(prefix) && key[:len(prefix)] == prefix {
				delete(w.fired, key)
				changed = true
			}
		}
	}
	w.mu.Unlock()
	if changed {
		w.save()
	}
}

func (w *Watcher) send(ctx context.Context, key, title, text, link string) {
	if err := w.notify(ctx, title, text, link); err != nil {
		w.log.Warn("alerts: send failed (will retry next pass)", zap.String("key", key), zap.Error(err))
		w.unclaim(key) // retry on the next tick
		return
	}
	w.log.Info("alerts: sent", zap.String("key", key))
	w.save()
}

func (w *Watcher) save() {
	w.mu.Lock()
	cut := time.Now().AddDate(0, 0, -30)
	for k, t := range w.fired {
		if t.Before(cut) {
			delete(w.fired, k)
		}
	}
	b, _ := json.Marshal(w.fired)
	w.mu.Unlock()
	_ = os.MkdirAll(filepath.Dir(w.statePath), 0o700)
	_ = os.WriteFile(w.statePath, b, 0o600)
}
