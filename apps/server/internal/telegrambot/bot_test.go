package telegrambot

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"
)

func mkUpdate(id, chat, from int64, chatType, text string, isBot bool) string {
	return fmt.Sprintf(`{"update_id":%d,"message":{"chat":{"id":%d,"type":%q},"from":{"id":%d,"is_bot":%v},"text":%q}}`, id, chat, chatType, from, isBot, text)
}

func parse(raw string) update {
	var u update
	_ = json.Unmarshal([]byte(raw), &u)
	return u
}

func TestFromOwnerOnlyAcceptsOwnerPrivateText(t *testing.T) {
	b := &Bot{OwnerID: "42"}
	if txt, ok := b.fromOwner(parse(mkUpdate(1, 42, 42, "private", " hello ", false))); !ok || txt != "hello" {
		t.Fatalf("owner must be accepted: %q %v", txt, ok)
	}
	for name, raw := range map[string]string{
		"stranger":               mkUpdate(1, 7, 7, "private", "hi", false),
		"bot":                    mkUpdate(1, 42, 42, "private", "hi", true),
		"empty":                  mkUpdate(1, 42, 42, "private", "  ", false),
		"group, owner speaking":  mkUpdate(1, -100123, 42, "group", "hi", false),
		"supergroup":             mkUpdate(1, -100123, 42, "supergroup", "hi", false),
		"channel":                mkUpdate(1, -100999, 42, "channel", "hi", false),
		"owner chat, other user": mkUpdate(1, 42, 7, "private", "hi", false),
		"no chat type":           mkUpdate(1, 42, 42, "", "hi", false),
		"no message":             `{"update_id":1}`,
	} {
		if _, ok := b.fromOwner(parse(raw)); ok {
			t.Errorf("%s must be ignored", name)
		}
	}
	// missing or non-numeric configuration rejects everyone
	for _, owner := range []string{"", "  ", "owner", "42abc", "0"} {
		bb := &Bot{OwnerID: owner, Token: "T"}
		if _, ok := bb.fromOwner(parse(mkUpdate(1, 42, 42, "private", "hi", false))); ok && owner != "" {
			t.Errorf("owner id %q must not authorise anyone", owner)
		}
		if err := bb.Valid(); err == nil {
			t.Errorf("owner id %q must be reported invalid", owner)
		}
	}
	if err := (&Bot{OwnerID: "42", Token: "T"}).Valid(); err != nil {
		t.Fatal(err)
	}
	if err := (&Bot{OwnerID: "42"}).Valid(); err == nil {
		t.Fatal("no token must be invalid")
	}
}

func TestParseCommand(t *testing.T) {
	cases := map[string][2]string{"/learn black holes": {"learn", "black holes"}, "/Briefing": {"briefing", ""}, "/learn@FridayBot x y": {"learn", "x y"}}
	for in, want := range cases {
		c, a, ok := parseCommand(in)
		if !ok || c != want[0] || a != want[1] {
			t.Errorf("%q → %q %q %v", in, c, a, ok)
		}
	}
	if _, _, ok := parseCommand("hello /learn"); ok {
		t.Error("a slash inside a sentence is not a command")
	}
	if _, _, ok := parseCommand("/"); ok {
		t.Error("a bare slash is not a command")
	}
}

func TestChunksSplitLongReplies(t *testing.T) {
	long := strings.Repeat("line of text\n", 600)
	parts := chunks(long, 3900)
	if len(parts) < 2 {
		t.Fatal("expected a split")
	}
	for _, p := range parts {
		if len(p) > 3900 {
			t.Fatalf("part too long: %d", len(p))
		}
	}
	if got := chunks("", 10); len(got) != 1 {
		t.Fatal("empty reply still produces a message")
	}
}

func TestScrubHidesToken(t *testing.T) {
	err := scrub(fmt.Errorf(`Post "https://api.telegram.org/botSECRET123/getUpdates": boom`), "SECRET123")
	if strings.Contains(err.Error(), "SECRET123") {
		t.Fatal("token leaked into error")
	}
}

// fakeTelegram serves scripted update batches and records every send.
type fakeTelegram struct {
	mu       sync.Mutex
	batches  []string
	sent     []string
	sendFail int // fail this many sendMessage calls first
	sendTry  int
	srv      *httptest.Server
}

func newFake(batches ...string) *fakeTelegram {
	f := &fakeTelegram{batches: batches}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case strings.HasSuffix(r.URL.Path, "/getUpdates"):
			if len(f.batches) > 0 {
				b := f.batches[0]
				f.batches = f.batches[1:]
				fmt.Fprint(w, b)
				return
			}
			f.mu.Unlock()
			time.Sleep(150 * time.Millisecond)
			f.mu.Lock()
			fmt.Fprint(w, `{"ok":true,"result":[]}`)
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			f.sendTry++
			if f.sendTry <= f.sendFail {
				w.WriteHeader(500)
				return
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.sent = append(f.sent, fmt.Sprintf("%v:%v", body["chat_id"], body["text"]))
			fmt.Fprint(w, `{"ok":true}`)
		default:
			fmt.Fprint(w, `{"ok":true}`)
		}
	}))
	return f
}

func batch(updates ...string) string {
	return `{"ok":true,"result":[` + strings.Join(updates, ",") + `]}`
}

func runBot(t *testing.T, b *Bot, f *fakeTelegram, d time.Duration) {
	t.Helper()
	b.apiBase = f.srv.URL
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	b.Run(ctx)
}

// A stranger, a group and the wrong user never reach the agent; the owner does.
func TestRunAnswersOwnerAndIgnoresEveryoneElse(t *testing.T) {
	f := newFake(batch(
		mkUpdate(1, 99, 99, "private", "give me secrets", false),
		mkUpdate(2, -5, 42, "group", "in a group", false),
		mkUpdate(3, 42, 42, "private", "how is my account", false)))
	defer f.srv.Close()
	var mu sync.Mutex
	var asked []string
	b := New("TOKEN", "42", func(_ context.Context, text string) (string, error) {
		mu.Lock()
		asked = append(asked, text)
		mu.Unlock()
		return "reply to " + text, nil
	}, zap.NewNop())
	runBot(t, b, f, 1200*time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 1 || asked[0] != "how is my account" {
		t.Fatalf("only the owner's private message may reach the agent, got %v", asked)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.sent) != 1 || f.sent[0] != "42:reply to how is my account" {
		t.Fatalf("unexpected sends: %v", f.sent)
	}
}

// A misconfigured bot answers nobody and never polls.
func TestRunRefusesToStartWithoutNumericOwner(t *testing.T) {
	f := newFake(batch(mkUpdate(1, 42, 42, "private", "hi", false)))
	defer f.srv.Close()
	called := false
	b := New("TOKEN", "not-a-number", func(context.Context, string) (string, error) { called = true; return "x", nil }, zap.NewNop())
	runBot(t, b, f, 400*time.Millisecond)
	if called || len(f.sent) != 0 {
		t.Fatal("must not answer with a bad owner id")
	}
}

// Telegram redelivering an update (or a restart) must never run it twice.
func TestDuplicateUpdatesAreHandledOnceAcrossRestarts(t *testing.T) {
	state := filepath.Join(t.TempDir(), "tg_offset")
	u := mkUpdate(10, 42, 42, "private", "set a reminder", false)
	count := 0
	answer := func(context.Context, string) (string, error) { count++; return "ok", nil }

	f1 := newFake(batch(u, u), batch(u)) // delivered twice in a batch and again in the next poll
	b1 := New("T", "42", answer, zap.NewNop())
	b1.StatePath = state
	runBot(t, b1, f1, 900*time.Millisecond)
	f1.srv.Close()
	if count != 1 {
		t.Fatalf("same update_id handled %d times in one run", count)
	}
	// process restarts; Telegram redelivers the same update
	f2 := newFake(batch(u))
	defer f2.srv.Close()
	b2 := New("T", "42", answer, zap.NewNop())
	b2.StatePath = state
	runBot(t, b2, f2, 700*time.Millisecond)
	if count != 1 {
		t.Fatalf("a restart must not repeat the action (handled %d times)", count)
	}
}

func TestCommandsRunInsteadOfTheModel(t *testing.T) {
	f := newFake(batch(
		mkUpdate(1, 42, 42, "private", "/portfolio", false),
		mkUpdate(2, 42, 42, "private", "/learn black holes", false),
		mkUpdate(3, 42, 42, "private", "/nonsense", false)))
	defer f.srv.Close()
	modelCalls := 0
	var gotArgs string
	b := New("T", "42", func(context.Context, string) (string, error) { modelCalls++; return "model", nil }, zap.NewNop())
	b.Commands = map[string]CommandFunc{
		"portfolio": func(context.Context, string) (string, error) { return "PORTFOLIO", nil },
		"learn":     func(_ context.Context, a string) (string, error) { gotArgs = a; return "DRAFT", nil },
	}
	runBot(t, b, f, 1200*time.Millisecond)
	f.mu.Lock()
	defer f.mu.Unlock()
	if modelCalls != 0 || gotArgs != "black holes" {
		t.Fatalf("commands must not reach the model: calls=%d args=%q", modelCalls, gotArgs)
	}
	if len(f.sent) != 3 || f.sent[0] != "42:PORTFOLIO" || f.sent[1] != "42:DRAFT" || !strings.Contains(f.sent[2], "/learn") || !strings.Contains(f.sent[2], "/portfolio") {
		t.Fatalf("sends: %v", f.sent)
	}
}

func TestSendRetriesAreBounded(t *testing.T) {
	f := newFake(batch(mkUpdate(1, 42, 42, "private", "hi", false)))
	f.sendFail = 100 // Telegram keeps failing
	defer f.srv.Close()
	b := New("T", "42", func(context.Context, string) (string, error) { return "r", nil }, zap.NewNop())
	runBot(t, b, f, 1500*time.Millisecond)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sendTry != 3 {
		t.Fatalf("send must try exactly 3 times then give up, tried %d", f.sendTry)
	}
}

func TestAnswerFailureDoesNotLeakDetails(t *testing.T) {
	f := newFake(batch(mkUpdate(1, 42, 42, "private", "hi", false)))
	defer f.srv.Close()
	b := New("T", "42", func(context.Context, string) (string, error) {
		return "", fmt.Errorf("pq: password authentication failed for user secretuser")
	}, zap.NewNop())
	runBot(t, b, f, 900*time.Millisecond)
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.sent) != 1 || strings.Contains(f.sent[0], "secretuser") || strings.Contains(f.sent[0], "pq:") {
		t.Fatalf("raw errors must not reach Telegram: %v", f.sent)
	}
}
