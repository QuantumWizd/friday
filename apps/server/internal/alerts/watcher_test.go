package alerts

import (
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

func TestTemplatePayloadSanitised(t *testing.T) {
	w := &WhatsApp{To: "919999999999", Template: "friday_price_alert", Lang: "en"}
	p := w.payload("line one\nline two    spaced", "https://x/y")
	params := p["template"].(map[string]any)["components"].([]any)[0].(map[string]any)["parameters"].([]any)
	got := params[0].(map[string]string)["text"]
	if strings.ContainsAny(got, "\n\t") || strings.Contains(got, "  ") {
		t.Fatalf("param not sanitised: %q", got)
	}
}
