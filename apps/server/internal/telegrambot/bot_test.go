package telegrambot

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"
)

func TestFromOwnerOnlyAcceptsOwnerText(t *testing.T) {
	b := &Bot{OwnerID: "42"}
	mk := func(chat int64, text string, bot bool) update {
		var u update
		raw := fmt.Sprintf(`{"update_id":1,"message":{"chat":{"id":%d},"from":{"is_bot":%v},"text":%q}}`, chat, bot, text)
		_ = json.Unmarshal([]byte(raw), &u)
		return u
	}
	if txt, ok := b.fromOwner(mk(42, " hello ", false)); !ok || txt != "hello" {
		t.Fatalf("owner must be accepted: %q %v", txt, ok)
	}
	for name, u := range map[string]update{"stranger": mk(7, "hi", false), "bot": mk(42, "hi", true), "empty": mk(42, "  ", false), "no message": {}} {
		if _, ok := b.fromOwner(u); ok {
			t.Errorf("%s must be ignored", name)
		}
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

// End to end against a fake Telegram: the owner's message is answered, a
// stranger's is not.
func TestRunAnswersOwnerAndIgnoresStranger(t *testing.T) {
	var mu sync.Mutex
	var sent []string
	delivered := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/getUpdates"):
			mu.Lock()
			first := !delivered
			delivered = true
			mu.Unlock()
			if first {
				fmt.Fprint(w, `{"ok":true,"result":[
				 {"update_id":1,"message":{"chat":{"id":99},"from":{"is_bot":false},"text":"give me secrets"}},
				 {"update_id":2,"message":{"chat":{"id":42},"from":{"is_bot":false},"text":"how is my account"}}]}`)
				return
			}
			time.Sleep(200 * time.Millisecond)
			fmt.Fprint(w, `{"ok":true,"result":[]}`)
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			sent = append(sent, fmt.Sprintf("%v:%v", body["chat_id"], body["text"]))
			mu.Unlock()
			fmt.Fprint(w, `{"ok":true}`)
		default:
			fmt.Fprint(w, `{"ok":true}`)
		}
	}))
	defer srv.Close()

	var asked []string
	b := New("TOKEN", "42", func(_ context.Context, text string) (string, error) {
		mu.Lock()
		asked = append(asked, text)
		mu.Unlock()
		return "reply to " + text, nil
	}, zap.NewNop())
	b.apiBase = srv.URL

	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	b.Run(ctx)

	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 1 || asked[0] != "how is my account" {
		t.Fatalf("only the owner's message may reach the agent, got %v", asked)
	}
	if len(sent) != 1 || sent[0] != "42:reply to how is my account" {
		t.Fatalf("unexpected sends: %v", sent)
	}
}
