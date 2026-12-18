package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/raghulr/voice-research-assistant/internal/agenttools"
	"github.com/raghulr/voice-research-assistant/internal/intraday"
	"github.com/raghulr/voice-research-assistant/internal/learning"
	"github.com/raghulr/voice-research-assistant/internal/memory"
	"github.com/raghulr/voice-research-assistant/internal/storage"
	"github.com/raghulr/voice-research-assistant/internal/trader"
	googletools "github.com/raghulr/voice-research-assistant/internal/tools/google"
)

// sessionToolbox gives the Telegram commands the tool registry with every
// call tagged to the owner's private-chat confirmation session.
type sessionToolbox struct {
	r   *agenttools.Registry
	key string
}

func (s sessionToolbox) Has(n string) bool { return s.r.Has(n) }
func (s sessionToolbox) Run(ctx context.Context, n string, a map[string]any) (string, error) {
	return s.r.Run(agenttools.WithSession(ctx, s.key), n, a)
}
func (s sessionToolbox) Propose(ctx context.Context, n string, a map[string]any) (string, error) {
	return s.r.Propose(agenttools.WithSession(ctx, s.key), n, a)
}
func (s sessionToolbox) Cancel(ctx context.Context) bool {
	return s.r.Cancel(agenttools.WithSession(ctx, s.key))
}

var istLoc = time.FixedZone("IST", 5*3600+1800)

// learnForOwner researches a topic the owner approved and reports exactly what
// was saved, with source links and the date.
func learnForOwner(ctx context.Context, l *learning.Learner, mem *memory.Memory, topic string) (string, error) {
	topic = strings.TrimSpace(topic)
	res, err := l.Learn(ctx, topic, false)
	known := false
	switch {
	case err == nil:
	case errors.Is(err, learning.ErrCooldown), errors.Is(err, learning.ErrKnown):
		known = true
	case errors.Is(err, learning.ErrBudget):
		return "Today's learning budget is used up, so I did not learn it. Nothing was saved. Try again tomorrow.", nil
	case errors.Is(err, learning.ErrNotFactual):
		return "That doesn't look like something to learn (not a factual topic). Nothing was saved.", nil
	default:
		return "", fmt.Errorf("could not learn %q: %v", topic, err)
	}
	var b strings.Builder
	if res != nil && len(res.Added) > 0 {
		fmt.Fprintf(&b, "Learned %d new fact(s) about %q and saved them to memory:\n", len(res.Added), topic)
		for _, f := range res.Added {
			writeFact(&b, f)
		}
		return b.String(), nil
	}
	facts, _ := mem.SearchFacts(ctx, topic, 6)
	if len(facts) == 0 {
		return fmt.Sprintf("I looked into %q but found nothing reliable to save. Nothing was saved.", topic), nil
	}
	if known {
		fmt.Fprintf(&b, "I already know about %q (learned earlier), so nothing new was saved. What I have:\n", topic)
	} else {
		fmt.Fprintf(&b, "Nothing new to add about %q. What I have:\n", topic)
	}
	for _, f := range facts {
		writeFact(&b, f)
	}
	return b.String(), nil
}

func writeFact(b *strings.Builder, f memory.Fact) {
	when := f.CreatedAt
	if when.IsZero() {
		when = time.Now()
	}
	src := "no source link"
	if len(f.Sources) > 0 {
		src = f.Sources[0]
	}
	fmt.Fprintf(b, "• %s\n  source: %s · saved %s\n", f.Text, src, when.In(istLoc).Format("2 Jan 2006"))
}

// healthSummary is the /health text: what is up and which jobs ran. It never
// includes secrets, connection strings or raw error messages.
func healthSummary(ctx context.Context, started time.Time, store *storage.Storage, google *googletools.Client, alertsOn bool, sw *trader.Trader, id *intraday.Intraday) string {
	var b strings.Builder
	yn := func(ok bool, yes, no string) string {
		if ok {
			return "✅ " + yes
		}
		return "⚠️ " + no
	}
	fmt.Fprintf(&b, "Friday health · %s IST\n", time.Now().In(istLoc).Format("Mon 2 Jan, 15:04"))
	fmt.Fprintf(&b, "• Server up %s\n", time.Since(started).Round(time.Minute))
	pctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	fmt.Fprintf(&b, "• %s\n", yn(store != nil && store.Pool().Ping(pctx) == nil, "Database reachable", "Database not reachable"))
	fmt.Fprintf(&b, "• %s\n", yn(google != nil && google.IsAuthorised(ctx), "Google (calendar, mail) connected", "Google not connected"))
	fmt.Fprintf(&b, "• %s\n", yn(alertsOn, "Telegram alerts on", "Alerts are off"))
	if sw != nil {
		st := sw.Status(ctx)
		fmt.Fprintf(&b, "• Swing trader: %s\n", traderState(st.Enabled, st.Paused))
	}
	if id != nil {
		st := id.Status(ctx)
		fmt.Fprintf(&b, "• Intraday trader: %s · session %s", traderState(st.Enabled, st.Paused), st.Window)
		if st.LastScan != "" {
			fmt.Fprintf(&b, " · last scan %s", st.LastScan)
		}
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String())
}

func traderState(enabled, paused bool) string {
	switch {
	case !enabled:
		return "switched off"
	case paused:
		return "paused"
	}
	return "running"
}
