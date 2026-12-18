// Package agenttools is the one place every capability the chat agent can use
// is registered: calendar, mail, reminders, stocks, the AI trader, NASA/World
// data and so on. The agent loop renders its tool list from here and runs
// tools through it, so web chat, voice and Telegram all share the same tools.
//
// Tools that change the world (send mail, create events, set reminders, pause
// the trader) are marked Write. Calling one never executes it: it stores a
// pending action, and only the user's own next message ("yes") runs it.
package agenttools

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Tool is one capability the agent can call.
type Tool struct {
	Name string
	Args string // example arguments, e.g. {"symbol": "TCS"}
	Desc string // one short line
	// Write marks tools that change something. They are drafted, not run, until
	// the user confirms.
	Write bool
	// Draft describes what a Write tool would do, for the confirmation prompt.
	// It must include every detail the user needs to approve (recipient, time…).
	Draft func(args map[string]any) (string, error)
	Run   func(ctx context.Context, args map[string]any) (string, error)
}

// Registry holds the tools in registration order.
type Registry struct {
	mu      sync.RWMutex
	tools   map[string]Tool
	order   []string
	pending *Pending
}

func NewRegistry() *Registry {
	return &Registry{tools: map[string]Tool{}, pending: NewPending()}
}

// Register adds (or replaces) a tool.
func (r *Registry) Register(t Tool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.tools[t.Name]; !ok {
		r.order = append(r.order, t.Name)
	}
	r.tools[t.Name] = t
}

func (r *Registry) Has(name string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.tools[name]
	return ok
}

func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := append([]string(nil), r.order...)
	sort.Strings(out)
	return out
}

// Prompt renders the tools as lines for the system prompt.
func (r *Registry) Prompt() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var b strings.Builder
	for _, n := range r.order {
		t := r.tools[n]
		desc := t.Desc
		if t.Write {
			desc += " (needs the user's confirmation)"
		}
		fmt.Fprintf(&b, "- %-15s: %s — %s\n", t.Name, t.Args, desc)
	}
	return b.String()
}

type ctxKey struct{}

// WithSession tags ctx with the conversation a tool call belongs to (a web
// session id, or "telegram"), so drafts are confirmed in the right chat.
func WithSession(ctx context.Context, key string) context.Context {
	return context.WithValue(ctx, ctxKey{}, key)
}

func sessionOf(ctx context.Context) string {
	s, _ := ctx.Value(ctxKey{}).(string)
	return s
}

// Run executes a read tool, or drafts a write tool.
func (r *Registry) Run(ctx context.Context, name string, args map[string]any) (string, error) {
	r.mu.RLock()
	t, ok := r.tools[name]
	r.mu.RUnlock()
	if !ok {
		return "", fmt.Errorf("unknown tool: %s", name)
	}
	if args == nil {
		args = map[string]any{}
	}
	if !t.Write {
		out, err := t.Run(ctx, args)
		if err != nil {
			return "", err
		}
		return trim(out, 3000), nil
	}
	key := sessionOf(ctx)
	if key == "" {
		return "", fmt.Errorf("%s needs an interactive chat so you can confirm it", name)
	}
	draft, err := t.Draft(args)
	if err != nil {
		return "", err
	}
	r.pending.Put(key, Action{Tool: name, Args: args, Draft: draft})
	return "DRAFTED, NOT DONE YET. Nothing has happened. The user has been shown this draft and must reply \"yes\" to approve it or \"no\" to cancel:\n" +
		draft + "\nTell the user you prepared this and are waiting for their yes. Do not say it is done.", nil
}

// Confirm checks the user's own message against a pending draft. handled is
// true when the message was a yes/no for that draft, with reply to show.
// Anything else leaves the draft pending and is handled normally.
func (r *Registry) Confirm(ctx context.Context, text string) (reply string, handled bool) {
	key := sessionOf(ctx)
	if key == "" {
		return "", false
	}
	act, ok := r.pending.Peek(key)
	if !ok {
		return "", false
	}
	switch Classify(text) {
	case Yes:
		r.pending.Clear(key)
		r.mu.RLock()
		t, found := r.tools[act.Tool]
		r.mu.RUnlock()
		if !found {
			return "That action is no longer available.", true
		}
		out, err := t.Run(ctx, act.Args)
		if err != nil {
			return "I tried, but it failed: " + err.Error(), true
		}
		return out, true
	case No:
		r.pending.Clear(key)
		return "Okay, cancelled — nothing was done.", true
	}
	return "", false
}

// Propose drafts a write tool for the user to approve and returns the draft
// exactly as the user should see it (nothing is executed). Used by slash
// commands such as /learn, which must behave like any other write: shown
// first, run only after the user's own plain "yes".
func (r *Registry) Propose(ctx context.Context, name string, args map[string]any) (string, error) {
	r.mu.RLock()
	t, ok := r.tools[name]
	r.mu.RUnlock()
	if !ok || !t.Write {
		return "", fmt.Errorf("%s is not a tool that needs confirmation", name)
	}
	key := sessionOf(ctx)
	if key == "" {
		return "", fmt.Errorf("%s needs an interactive chat so you can confirm it", name)
	}
	draft, err := t.Draft(args)
	if err != nil {
		return "", err
	}
	r.pending.Put(key, Action{Tool: name, Args: args, Draft: draft})
	return "📝 Waiting for your yes:\n" + draft + "\n(Reply yes to go ahead, or no / /cancel to drop it. It expires in 10 minutes.)", nil
}

// Cancel drops the pending draft of this conversation without running it.
func (r *Registry) Cancel(ctx context.Context) bool {
	key := sessionOf(ctx)
	if key == "" {
		return false
	}
	if _, ok := r.pending.Peek(key); !ok {
		return false
	}
	r.pending.Clear(key)
	return true
}

// Capabilities lists the tools that run freely (read) and those that need the
// user's yes (write), sorted.
func (r *Registry) Capabilities() (read, write []string) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, n := range r.order {
		if r.tools[n].Write {
			write = append(write, n)
		} else {
			read = append(read, n)
		}
	}
	sort.Strings(read)
	sort.Strings(write)
	return read, write
}

// PendingDrafts lists drafts waiting for a yes, without session identifiers.
func (r *Registry) PendingDrafts() []PendingDraft {
	var out []PendingDraft
	for key, a := range r.pending.List() {
		ch := "web"
		if strings.HasPrefix(key, "telegram") {
			ch = "telegram"
		}
		out = append(out, PendingDraft{Tool: a.Tool, Draft: a.Draft, Channel: ch, Expires: a.Expires})
	}
	return out
}

// PendingDraft is a drafted action as shown on the intelligence page.
type PendingDraft struct {
	Tool, Draft, Channel string
	Expires              time.Time
}

// DraftSince returns the draft created in this session after the given
// marker (see Marker), so the answer can show it verbatim.
func (r *Registry) DraftSince(ctx context.Context, marker int64) string {
	act, ok := r.pending.Peek(sessionOf(ctx))
	if !ok || act.Seq <= marker {
		return ""
	}
	return act.Draft
}

// Marker returns a sequence number to compare drafts against.
func (r *Registry) Marker() int64 { return r.pending.Seq() }

func trim(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
