package alerts

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEvaluate(t *testing.T) {
	cases := []struct {
		px, stop, target float64
		want             hit
	}{
		{100, 90, 120, hitNone},
		{90, 90, 120, hitStop},
		{85, 90, 120, hitStop},
		{120, 90, 120, hitTarget},
		{130, 0, 120, hitTarget},
		{80, 0, 0, hitNone},
		{0, 90, 120, hitNone},
	}
	for _, c := range cases {
		if got := evaluate(c.px, c.stop, c.target); got != c.want {
			t.Errorf("evaluate(%v,%v,%v)=%q want %q", c.px, c.stop, c.target, got, c.want)
		}
	}
}

func TestMarketOpen(t *testing.T) {
	d := func(s string) time.Time { x, _ := time.ParseInLocation("2006-01-02 15:04", s, ist); return x }
	if !MarketOpen(d("2026-12-14 10:00")) { // Monday
		t.Error("Mon 10:00 should be open")
	}
	if MarketOpen(d("2026-12-14 09:00")) || MarketOpen(d("2026-12-14 16:00")) {
		t.Error("outside hours should be closed")
	}
	if MarketOpen(d("2026-12-13 11:00")) { // Sunday
		t.Error("Sunday should be closed")
	}
}

func TestClaimDedupeAndRearm(t *testing.T) {
	w := &Watcher{fired: map[string]time.Time{}, statePath: t.TempDir() + "/s.json"}
	if !w.claim("hold|X|target|120.00") || w.claim("hold|X|target|120.00") {
		t.Fatal("claim should succeed once")
	}
	w.rearm("X")
	if !w.claim("hold|X|target|120.00") {
		t.Fatal("rearm should allow a new alert")
	}
}

func TestTelegramSend(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/botTOKEN/sendMessage" {
			t.Errorf("path %s", r.URL.Path)
		}
		json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	tg := &Telegram{Token: "TOKEN", ChatID: "42", apiBase: srv.URL, http: srv.Client()}
	if err := tg.Send(context.Background(), "hello", "https://x.app/stocks"); err != nil {
		t.Fatal(err)
	}
	if got["chat_id"] != "42" || got["reply_markup"] == nil {
		t.Fatalf("payload: %v", got)
	}
	// non-https links go in the text instead of a button
	p := tg.payload("hi", "http://localhost:7080/stocks")
	if p["reply_markup"] != nil || !strings.Contains(p["text"].(string), "localhost:7080") {
		t.Fatalf("local link: %v", p)
	}
	// HTTP errors surface (so notify can fall back) without leaking the token
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(400); w.Write([]byte(`{"ok":false}`)) }))
	defer bad.Close()
	tg.apiBase = bad.URL
	if err := tg.Send(context.Background(), "x", ""); err == nil || strings.Contains(err.Error(), "TOKEN") {
		t.Fatalf("want error without token, got %v", err)
	}
}
