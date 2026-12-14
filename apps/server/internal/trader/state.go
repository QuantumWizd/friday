package trader

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// State survives restarts (kept next to the paper book on the data volume).
type State struct {
	Paused        bool                 `json:"paused"`
	Breaker       bool                 `json:"breaker"`
	Day           string               `json:"day"`
	DayOpenEquity float64              `json:"day_open_equity"`
	BuysToday     int                  `json:"buys_today"`
	Done          map[string]string    `json:"done"` // job key → result, e.g. "2026-12-15/scan1"
	StoppedOut    map[string]time.Time `json:"stopped_out"`
	LastSellID    int                  `json:"last_sell_id"`
}

func (t *Trader) load() {
	t.st = State{Done: map[string]string{}, StoppedOut: map[string]time.Time{}, Paused: false}
	if t.path == "" {
		return
	}
	if raw, err := os.ReadFile(t.path); err == nil {
		_ = json.Unmarshal(raw, &t.st)
	}
	if t.st.Done == nil {
		t.st.Done = map[string]string{}
	}
	if t.st.StoppedOut == nil {
		t.st.StoppedOut = map[string]time.Time{}
	}
}

// save must be called with t.mu held.
func (t *Trader) save() {
	if t.path == "" {
		return
	}
	// keep the done-map small
	if len(t.st.Done) > 60 {
		t.st.Done = map[string]string{}
	}
	raw, _ := json.MarshalIndent(t.st, "", "  ")
	_ = os.MkdirAll(filepath.Dir(t.path), 0o755)
	tmp := t.path + ".tmp"
	if os.WriteFile(tmp, raw, 0o600) == nil {
		_ = os.Rename(tmp, t.path)
	}
}
