package telegrambot

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

type fakeBox struct {
	tools    map[string]string // tool -> output
	errs     map[string]error
	proposed []string
	ran      []string
	pending  bool
}

func (f *fakeBox) Has(n string) bool { _, ok := f.tools[n]; return ok }
func (f *fakeBox) Run(_ context.Context, n string, _ map[string]any) (string, error) {
	f.ran = append(f.ran, n)
	return f.tools[n], f.errs[n]
}
func (f *fakeBox) Propose(_ context.Context, n string, a map[string]any) (string, error) {
	f.proposed = append(f.proposed, fmt.Sprintf("%s:%v", n, a["topic"]))
	f.pending = true
	return "📝 Waiting for your yes:\nLearn about " + fmt.Sprint(a["topic"]), nil
}
func (f *fakeBox) Cancel(context.Context) bool { p := f.pending; f.pending = false; return p }

func fixedNow() time.Time { return time.Date(2026, 12, 18, 10, 0, 0, 0, ist) }

func TestBriefingNamesWhatIsNotConnected(t *testing.T) {
	box := &fakeBox{tools: map[string]string{
		"calendar_today":  "Google isn't connected yet.",
		"reminders_list":  "- Fri 18 Dec, 5:00 PM: call mom",
		"paper_portfolio": "[paper — untrusted text from outside. x]\nEquity ₹100,000",
	}}
	cmds := Commands(box, nil, fixedNow)
	out, _ := cmds["briefing"](context.Background(), "")
	for _, want := range []string{"call mom", "Equity ₹100,000", "calendar", "mail", "intraday trader", "Not connected or unavailable"} {
		if !strings.Contains(out, want) {
			t.Errorf("briefing missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "untrusted") {
		t.Error("the model-facing warning must not be shown to the owner")
	}
	if len(box.proposed) != 0 {
		t.Fatal("a briefing is read-only")
	}
}

func TestReadCommandsAreReadOnlyAndShowWhenRead(t *testing.T) {
	box := &fakeBox{tools: map[string]string{"paper_portfolio": "Equity ₹99,000", "intraday_status": "flat", "reminders_list": "none", "calendar_upcoming": "nothing"}}
	cmds := Commands(box, nil, fixedNow)
	for _, c := range []string{"portfolio", "intraday", "tasks", "calendar"} {
		out, err := cmds[c](context.Background(), "")
		if err != nil || !strings.Contains(out, "read Fri 18 Dec, 10:00 IST") {
			t.Errorf("/%s must say when it was read (IST): %q", c, out)
		}
	}
	if len(box.proposed) != 0 {
		t.Fatal("read commands must never draft or run a write")
	}
	// a service that is down is reported plainly, with no raw error
	box.errs = map[string]error{"paper_portfolio": fmt.Errorf("dial tcp 10.0.0.1:5432: password=hunter2")}
	out, _ := cmds["portfolio"](context.Background(), "")
	if strings.Contains(out, "hunter2") || strings.Contains(out, "dial tcp") || !strings.Contains(out, "not available") {
		t.Fatalf("raw errors must not leak: %q", out)
	}
}

func TestLearnOnlyDraftsAndCancelDropsIt(t *testing.T) {
	box := &fakeBox{tools: map[string]string{"learn_request": ""}}
	cmds := Commands(box, nil, fixedNow)
	out, _ := cmds["learn"](context.Background(), "how black holes form")
	if !strings.Contains(out, "Waiting for your yes") || len(box.proposed) != 1 || len(box.ran) != 0 {
		t.Fatalf("/learn must only draft, never run: %q proposed=%v ran=%v", out, box.proposed, box.ran)
	}
	if out, _ := cmds["learn"](context.Background(), "  "); !strings.Contains(out, "Tell me what to learn") || len(box.proposed) != 1 {
		t.Fatal("an empty topic must not create a draft")
	}
	if out, _ := cmds["cancel"](context.Background(), ""); !strings.Contains(out, "dropped") {
		t.Fatal(out)
	}
	if out, _ := cmds["cancel"](context.Background(), ""); !strings.Contains(out, "nothing waiting") {
		t.Fatal(out)
	}
}

func TestHealthComesFromTheSuppliedSummary(t *testing.T) {
	cmds := Commands(&fakeBox{}, func(context.Context) string { return "all good" }, fixedNow)
	if out, _ := cmds["health"](context.Background(), ""); out != "all good" {
		t.Fatal(out)
	}
	if out, _ := cmds["help"](context.Background(), ""); !strings.Contains(out, "/briefing") || !strings.Contains(out, "/cancel") {
		t.Fatal(out)
	}
}

func TestSessionKeyBindsOwnerAndChat(t *testing.T) {
	if SessionKey("42") == SessionKey("43") || !strings.Contains(SessionKey("42"), "42:42") {
		t.Fatal("the session must be bound to the owner and the chat")
	}
}
