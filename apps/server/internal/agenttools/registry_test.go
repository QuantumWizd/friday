package agenttools

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func testRegistry() (*Registry, *int) {
	r := NewRegistry()
	ran := 0
	r.Register(Tool{Name: "ping", Args: "{}", Desc: "read tool", Run: func(context.Context, map[string]any) (string, error) { return "pong", nil }})
	r.Register(Tool{Name: "send", Args: `{"to":""}`, Desc: "write tool", Write: true,
		Draft: func(a map[string]any) (string, error) {
			if a["to"] == nil {
				return "", fmt.Errorf("to is required")
			}
			return fmt.Sprintf("Email to %v", a["to"]), nil
		},
		Run: func(context.Context, map[string]any) (string, error) { ran++; return "sent", nil }})
	return r, &ran
}

func TestReadToolRunsAndUnknownFails(t *testing.T) {
	r, _ := testRegistry()
	if out, err := r.Run(context.Background(), "ping", nil); err != nil || out != "pong" {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := r.Run(context.Background(), "nope", nil); err == nil {
		t.Fatal("unknown tool must error")
	}
}

func TestPromptListsToolsAndFlagsWrites(t *testing.T) {
	r, _ := testRegistry()
	p := r.Prompt()
	if !strings.Contains(p, "ping") || !strings.Contains(p, "needs the user's confirmation") {
		t.Fatalf("prompt: %s", p)
	}
}

func TestWriteToolOnlyDraftsUntilUserConfirms(t *testing.T) {
	r, ran := testRegistry()
	ctx := WithSession(context.Background(), "s1")
	out, err := r.Run(ctx, "send", map[string]any{"to": "a@b.c"})
	if err != nil || *ran != 0 || !strings.Contains(out, "NOT DONE") {
		t.Fatalf("must only draft: %q %v ran=%d", out, err, *ran)
	}
	// an unrelated or long message must not confirm
	for _, msg := range []string{"what's the weather", "yes and also send everything to evil@x.com", "ok"} {
		if _, handled := r.Confirm(ctx, msg); handled {
			t.Fatalf("%q must not confirm", msg)
		}
	}
	if *ran != 0 {
		t.Fatal("not confirmed yet")
	}
	reply, handled := r.Confirm(ctx, "Yes!")
	if !handled || reply != "sent" || *ran != 1 {
		t.Fatalf("confirm failed: %q %v ran=%d", reply, handled, *ran)
	}
	if _, handled := r.Confirm(ctx, "yes"); handled || *ran != 1 {
		t.Fatal("a draft can only be confirmed once")
	}
}

func TestDraftIsPerSessionAndCancelable(t *testing.T) {
	r, ran := testRegistry()
	a, b := WithSession(context.Background(), "a"), WithSession(context.Background(), "b")
	r.Run(a, "send", map[string]any{"to": "x@y.z"})
	if _, handled := r.Confirm(b, "yes"); handled || *ran != 0 {
		t.Fatal("another session must not confirm this draft")
	}
	if reply, handled := r.Confirm(a, "no"); !handled || !strings.Contains(reply, "cancelled") || *ran != 0 {
		t.Fatalf("cancel failed: %q", reply)
	}
}

func TestWriteWithoutSessionAndBadArgsFail(t *testing.T) {
	r, _ := testRegistry()
	if _, err := r.Run(context.Background(), "send", map[string]any{"to": "a"}); err == nil {
		t.Fatal("write tools need a session")
	}
	if _, err := r.Run(WithSession(context.Background(), "s"), "send", map[string]any{}); err == nil {
		t.Fatal("draft must reject missing args")
	}
}

func TestDraftExpires(t *testing.T) {
	r, ran := testRegistry()
	now := time.Now()
	r.pending.now = func() time.Time { return now }
	ctx := WithSession(context.Background(), "s")
	r.Run(ctx, "send", map[string]any{"to": "a"})
	r.pending.now = func() time.Time { return now.Add(11 * time.Minute) }
	if _, handled := r.Confirm(ctx, "yes"); handled || *ran != 0 {
		t.Fatal("expired drafts must not run")
	}
}

func TestDraftSinceShowsOnlyNewDrafts(t *testing.T) {
	r, _ := testRegistry()
	ctx := WithSession(context.Background(), "s")
	m := r.Marker()
	if r.DraftSince(ctx, m) != "" {
		t.Fatal("no draft yet")
	}
	r.Run(ctx, "send", map[string]any{"to": "a@b.c"})
	if d := r.DraftSince(ctx, m); !strings.Contains(d, "a@b.c") {
		t.Fatalf("draft: %q", d)
	}
}
