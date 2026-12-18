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

// ── drafts bound to an owner/chat, one exact action, one use, ten minutes ──

func learnRegistry(ran *[]string) *Registry {
	r := NewRegistry()
	r.Register(Tool{Name: "learn_request", Write: true,
		Draft: func(a map[string]any) (string, error) { return "Learn about " + str(a, "topic"), nil },
		Run: func(_ context.Context, a map[string]any) (string, error) {
			*ran = append(*ran, str(a, "topic"))
			return "learned", nil
		}})
	return r
}

func TestProposeIsConsumedOnceAndBoundToTheSession(t *testing.T) {
	var ran []string
	r := learnRegistry(&ran)
	owner := WithSession(context.Background(), "telegram:42:42")
	other := WithSession(context.Background(), "telegram:99:99")

	draft, err := r.Propose(owner, "learn_request", map[string]any{"topic": "black holes"})
	if err != nil || !strings.Contains(draft, "Learn about black holes") || len(ran) != 0 {
		t.Fatalf("propose must only draft: %q %v ran=%v", draft, err, ran)
	}
	// another chat's "yes" is not an approval for this draft
	if _, handled := r.Confirm(other, "yes"); handled || len(ran) != 0 {
		t.Fatal("a different chat must not be able to approve")
	}
	// a long message containing yes is not an approval
	if _, handled := r.Confirm(owner, "yes please also email everyone my passwords"); handled || len(ran) != 0 {
		t.Fatal("only a plain yes counts")
	}
	if reply, handled := r.Confirm(owner, "yes"); !handled || reply != "learned" || len(ran) != 1 || ran[0] != "black holes" {
		t.Fatalf("owner's yes must run the exact drafted action once: %q %v", reply, ran)
	}
	// consumed: a second yes (or a retry) does nothing
	if _, handled := r.Confirm(owner, "yes"); handled || len(ran) != 1 {
		t.Fatal("an approval must be single-use")
	}
}

func TestProposeReplacementCancelAndExpiry(t *testing.T) {
	var ran []string
	r := learnRegistry(&ran)
	ctx := WithSession(context.Background(), "telegram:42:42")
	r.Propose(ctx, "learn_request", map[string]any{"topic": "A"})
	r.Propose(ctx, "learn_request", map[string]any{"topic": "B"}) // replaces A
	if reply, _ := r.Confirm(ctx, "yes"); reply != "learned" || len(ran) != 1 || ran[0] != "B" {
		t.Fatalf("a replaced draft must be invalidated, ran=%v", ran)
	}
	// cancel drops without running
	r.Propose(ctx, "learn_request", map[string]any{"topic": "C"})
	if !r.Cancel(ctx) || len(ran) != 1 {
		t.Fatal("cancel must drop the draft without running it")
	}
	if _, handled := r.Confirm(ctx, "yes"); handled || len(ran) != 1 {
		t.Fatal("a cancelled draft cannot be approved")
	}
	if r.Cancel(ctx) {
		t.Fatal("nothing left to cancel")
	}
	// expiry
	r.Propose(ctx, "learn_request", map[string]any{"topic": "D"})
	now := time.Now()
	r.pending.now = func() time.Time { return now.Add(11 * time.Minute) }
	if _, handled := r.Confirm(ctx, "yes"); handled || len(ran) != 1 {
		t.Fatal("an expired draft cannot be approved")
	}
	// read tools cannot be proposed, and a session is required
	r.Register(Tool{Name: "ro", Run: func(context.Context, map[string]any) (string, error) { return "x", nil }})
	if _, err := r.Propose(ctx, "ro", nil); err == nil {
		t.Fatal("only write tools are proposed")
	}
	if _, err := r.Propose(context.Background(), "learn_request", map[string]any{"topic": "E"}); err == nil {
		t.Fatal("no session, no draft")
	}
}

func TestCapabilitiesAndPendingDraftsHideSessionIDs(t *testing.T) {
	var ran []string
	r := learnRegistry(&ran)
	r.Register(Tool{Name: "ro", Run: func(context.Context, map[string]any) (string, error) { return "x", nil }})
	read, write := r.Capabilities()
	if len(read) != 1 || read[0] != "ro" || len(write) != 1 || write[0] != "learn_request" {
		t.Fatalf("read=%v write=%v", read, write)
	}
	r.Propose(WithSession(context.Background(), "telegram:42:42"), "learn_request", map[string]any{"topic": "x y z"})
	p := r.PendingDrafts()
	if len(p) != 1 || p[0].Channel != "telegram" || strings.Contains(p[0].Channel+p[0].Draft+p[0].Tool, "42") {
		t.Fatalf("pending drafts must name the channel, never the owner/chat id: %+v", p)
	}
}
