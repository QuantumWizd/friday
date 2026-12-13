package stocks

import (
	"context"
	"strings"
	"testing"
)

func TestPaperBook(t *testing.T) {
	dir := t.TempDir()
	b := NewPaperBook(dir)
	// auto-size: 1% risk to a 20-rupee stop on ₹1,00,000 = 50 shares; 10% cap at ₹1000 = 10 shares
	tr, err := b.Place(PaperOrder{Symbol: "tcs", Side: "BUY", Price: 1000, StopLoss: 980, Target: 1100})
	if err != nil || tr.Qty != 10 {
		t.Fatalf("buy: %+v %v", tr, err)
	}
	if _, err := b.Place(PaperOrder{Symbol: "TCS", Side: "BUY", Qty: 500, Price: 1000}); err == nil || !strings.Contains(err.Error(), "cash") && !strings.Contains(err.Error(), "limit") {
		t.Fatalf("oversized order should fail: %v", err)
	}
	if _, err := b.Place(PaperOrder{Symbol: "INFY", Side: "SELL", Price: 10}); err == nil {
		t.Fatal("selling without a position must fail")
	}
	exits := b.CheckExits(map[string]float64{"TCS": 1105})
	if len(exits) != 1 || exits[0].Source != "target" || exits[0].Realised != 1050 {
		t.Fatalf("target exit: %+v", exits)
	}
	s := b.Summary(nil)
	if s.Equity != 101050 || s.WinRate != 100 || len(s.Positions) != 0 {
		t.Fatalf("summary: %+v", s)
	}
	// persisted
	b2 := NewPaperBook(dir)
	if b2.Summary(nil).Realised != 1050 {
		t.Fatal("paper book not persisted")
	}
	if err := b2.Reset(50000); err != nil || b2.Summary(nil).Cash != 50000 {
		t.Fatal("reset")
	}
}

func TestAccountState(t *testing.T) {
	a := NewAccount("key", "secret", "http://localhost:8080/auth/upstox/callback", t.TempDir())
	u, err := a.LoginURL()
	if err != nil || !strings.Contains(u, "client_id=key") || !strings.Contains(u, "redirect_uri=http%3A%2F%2Flocalhost") {
		t.Fatalf("login url %q %v", u, err)
	}
	if err := a.Exchange(context.Background(), "code", "forged-state"); err == nil {
		t.Fatal("unknown state must be rejected")
	}
	if a.Status().Connected || a.Token() != "" {
		t.Fatal("should not be connected")
	}
	if _, err := a.Holdings(context.Background()); err != ErrNotConnected {
		t.Fatalf("holdings without login: %v", err)
	}
	if NewAccount("", "", "", t.TempDir()).Configured() {
		t.Fatal("empty keys should not be configured")
	}
}
