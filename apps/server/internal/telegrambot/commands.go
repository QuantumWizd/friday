package telegrambot

import (
	"context"
	"sort"
	"strings"
	"time"
)

// Toolbox is what the commands need from the agent tool registry. Reads run
// directly; anything that changes something is only ever proposed (a draft
// the owner must approve with their own plain "yes").
type Toolbox interface {
	Has(name string) bool
	Run(ctx context.Context, name string, args map[string]any) (string, error)
	Propose(ctx context.Context, name string, args map[string]any) (string, error)
	Cancel(ctx context.Context) bool
}

// SessionKey is the confirmation session of the owner's private chat. Drafts
// made here can be approved only from the same owner in the same chat.
func SessionKey(ownerID string) string { return "telegram:" + ownerID + ":" + ownerID }

var ist = time.FixedZone("IST", 5*3600+1800)

// Commands builds the slash commands. health supplies the /health text
// (service and job status, never secrets or raw errors). now is injectable
// for tests.
func Commands(t Toolbox, health func(ctx context.Context) string, now func() time.Time) map[string]CommandFunc {
	if now == nil {
		now = time.Now
	}
	stamp := func() string { return now().In(ist).Format("Mon 2 Jan, 15:04") + " IST" }

	cmds := map[string]CommandFunc{}
	cmds["briefing"] = func(ctx context.Context, _ string) (string, error) {
		type sec struct {
			title, tool, label string
			args               map[string]any
		}
		var parts, missing []string
		for _, s := range []sec{
			{"📅 Calendar today", "calendar_today", "calendar", nil},
			{"✉️ Unread mail", "email_unread", "mail", map[string]any{"limit": float64(3)}},
			{"⏰ Reminders", "reminders_list", "reminders", nil},
			{"💹 Swing paper account", "paper_portfolio", "paper account", nil},
			{"⚡ Intraday paper trader", "intraday_status", "intraday trader", nil},
		} {
			if out, ok := readCtx(ctx, t, s.tool, s.args, s.title, stamp); ok {
				parts = append(parts, out)
			} else {
				missing = append(missing, s.label)
			}
		}
		if len(parts) == 0 {
			return "Nothing is connected right now, so there is no briefing. Not connected or unavailable: " + strings.Join(missing, ", ") + ".", nil
		}
		msg := "Briefing for " + stamp() + "\n\n" + strings.Join(parts, "\n\n")
		if len(missing) > 0 {
			msg += "\n\nNot connected or unavailable: " + strings.Join(missing, ", ") + "."
		}
		return msg, nil
	}
	single := func(tool string, args map[string]any, title string) CommandFunc {
		return func(ctx context.Context, _ string) (string, error) {
			if out, ok := readCtx(ctx, t, tool, args, title, stamp); ok {
				return out, nil
			}
			return title + " is not available right now (not connected, or it returned nothing).", nil
		}
	}
	cmds["portfolio"] = single("paper_portfolio", nil, "💹 Swing paper account")
	cmds["intraday"] = single("intraday_status", nil, "⚡ Intraday paper trader")
	cmds["tasks"] = single("reminders_list", nil, "⏰ Pending tasks and reminders")
	cmds["calendar"] = single("calendar_upcoming", map[string]any{"days": float64(7)}, "📅 Calendar, next 7 days")
	cmds["learn"] = func(ctx context.Context, args string) (string, error) {
		if strings.TrimSpace(args) == "" {
			return "Tell me what to learn, e.g. /learn how black holes form", nil
		}
		if !t.Has("learn_request") {
			return "Learning is not available right now.", nil
		}
		draft, err := t.Propose(ctx, "learn_request", map[string]any{"topic": strings.TrimSpace(args)})
		if err != nil {
			return err.Error(), nil
		}
		return draft, nil
	}
	cmds["cancel"] = func(ctx context.Context, _ string) (string, error) {
		if t.Cancel(ctx) {
			return "Okay, dropped. Nothing was done.", nil
		}
		return "There is nothing waiting for your approval.", nil
	}
	cmds["health"] = func(ctx context.Context, _ string) (string, error) {
		if health == nil {
			return "Health check is not available.", nil
		}
		return health(ctx), nil
	}
	help := func(context.Context, string) (string, error) {
		names := make([]string, 0, len(cmds))
		for n := range cmds {
			names = append(names, "/"+n)
		}
		sort.Strings(names)
		return "Commands: " + strings.Join(names, ", ") + ".\nAnything else you write goes to Friday as a normal message. Actions that change something are shown to you first and run only after you reply yes.", nil
	}
	cmds["help"], cmds["start"] = help, help
	return cmds
}

func readCtx(ctx context.Context, t Toolbox, tool string, args map[string]any, title string, stamp func() string) (string, bool) {
	if !t.Has(tool) {
		return "", false
	}
	out, err := t.Run(ctx, tool, args)
	out = strings.TrimSpace(out)
	if err != nil || out == "" || strings.HasPrefix(out, "Google isn't connected") {
		return "", false
	}
	return title + " (read " + stamp() + ")\n" + stripUntrustedBanner(out), true
}

// stripUntrustedBanner removes the model-facing "[... untrusted ...]" line:
// it is a warning for the model, not text for the owner.
func stripUntrustedBanner(s string) string {
	if lines := strings.SplitN(s, "\n", 2); len(lines) == 2 && strings.HasPrefix(lines[0], "[") && strings.Contains(lines[0], "untrusted") {
		return strings.TrimSpace(lines[1])
	}
	return s
}
