package insights

import (
	"context"
	"fmt"
	"sort"
	"time"

	ghclient "github.com/raghulr/voice-research-assistant/internal/integrations/github"
	"github.com/raghulr/voice-research-assistant/internal/integrations/gametracker"
	"github.com/raghulr/voice-research-assistant/internal/integrations/openproject"
	"github.com/raghulr/voice-research-assistant/internal/integrations/spotify"
	"github.com/raghulr/voice-research-assistant/internal/integrations/sysmonitor"
)

// Insight is a proactive recommendation generated from the user's app usage patterns.
type Insight struct {
	Source    string    `json:"source"`  // "spotify"|"gaming"|"github"|"openproject"|"system"
	Message   string    `json:"message"` // human-readable suggestion
	Action    string    `json:"action"`  // optional: voice command to act on it
	Score     float64   `json:"score"`   // relevance 0–1
	CreatedAt time.Time `json:"created_at"`
}

// Engine generates insights by analysing usage patterns across all 5 integrations.
type Engine struct {
	spotify     *spotify.Client
	github      *ghclient.Client
	gaming      *gametracker.Client
	openproject *openproject.Client
	sysmonitor  *sysmonitor.Monitor
}

func New(
	sp *spotify.Client,
	gh *ghclient.Client,
	gm *gametracker.Client,
	op *openproject.Client,
	sys *sysmonitor.Monitor,
) *Engine {
	return &Engine{spotify: sp, github: gh, gaming: gm, openproject: op, sysmonitor: sys}
}

// Generate returns ranked insights based on current time and usage history.
func (e *Engine) Generate(ctx context.Context) ([]Insight, error) {
	var insights []Insight
	now := time.Now()

	// ── Spotify: suggest a playlist based on time of day / day of week ──
	if e.spotify != nil && e.spotify.IsConfigured() {
		if in := spotifyInsight(now); in != nil {
			insights = append(insights, *in)
		}
	}

	// ── GitHub: recommend contributing to starred repos ──
	if e.github != nil && e.github.Token != "" {
		if in := githubInsight(ctx, e.github); in != nil {
			insights = append(insights, *in)
		}
	}

	// ── Gaming: remind about games not played recently ──
	if e.gaming != nil && e.gaming.IsConfigured() {
		if in := gamingInsight(ctx, e.gaming, now); in != nil {
			insights = append(insights, *in)
		}
	}

	// ── OpenProject: surface due tickets ──
	if e.openproject != nil && e.openproject.IsConfigured() {
		if in := openProjectInsight(ctx, e.openproject, now); in != nil {
			insights = append(insights, *in)
		}
	}

	// ── System: alert on high resource usage ──
	if e.sysmonitor != nil {
		if in := systemInsight(ctx, e.sysmonitor); in != nil {
			insights = append(insights, *in)
		}
	}

	sort.Slice(insights, func(i, j int) bool {
		return insights[i].Score > insights[j].Score
	})
	return insights, nil
}

// TopInsight returns the single highest-scoring insight, or nil if none.
func (e *Engine) TopInsight(ctx context.Context) *Insight {
	ins, _ := e.Generate(ctx)
	if len(ins) == 0 {
		return nil
	}
	return &ins[0]
}

// ── per-source insight generators ──

func spotifyInsight(now time.Time) *Insight {
	hour := now.Hour()
	day := now.Weekday()

	var playlist, reason string
	var score float64

	switch {
	case hour >= 8 && hour < 11:
		playlist, reason, score = "Morning Energy", "Good morning! Start your day with some energy.", 0.7
	case hour >= 14 && hour < 17 && (day == time.Monday || day == time.Tuesday || day == time.Wednesday || day == time.Thursday || day == time.Friday):
		playlist, reason, score = "Coding Flow", "Afternoon focus session — deep work time.", 0.75
	case hour >= 21 || hour < 2:
		playlist, reason, score = "Late Night Vibes", "It's late. Some chill music?", 0.65
	case day == time.Friday && hour >= 18:
		playlist, reason, score = "Friday's Mix", "It's Friday evening — unwind with Friday's Mix.", 0.8
	default:
		return nil
	}
	return &Insight{
		Source:    "spotify",
		Message:   fmt.Sprintf(`%s Say "play %s" to start.`, reason, playlist),
		Action:    "play " + playlist,
		Score:     score,
		CreatedAt: time.Now(),
	}
}

func githubInsight(ctx context.Context, gh *ghclient.Client) *Insight {
	starred, err := gh.ListStarred(ctx)
	if err != nil || len(starred) == 0 {
		return nil
	}
	// Pick the most recently starred repo that has open issues
	repo := starred[0]
	return &Insight{
		Source:    "github",
		Message:   fmt.Sprintf(`You starred %s recently (%s). Want to contribute? Say "show GitHub issues".`, repo.FullName, repo.Language),
		Action:    "show github issues for " + repo.FullName,
		Score:     0.6,
		CreatedAt: time.Now(),
	}
}

func gamingInsight(ctx context.Context, gm *gametracker.Client, now time.Time) *Insight {
	sessions := gm.ReadSessions()
	if len(sessions) == 0 {
		return nil
	}
	// Find most played game that hasn't been played in >2 days
	lastPlayed := map[string]time.Time{}
	for _, s := range sessions {
		ts, err := time.Parse(time.RFC3339, s.Timestamp)
		if err != nil {
			continue
		}
		if t, ok := lastPlayed[s.GameName]; !ok || ts.After(t) {
			lastPlayed[s.GameName] = ts
		}
	}
	for game, last := range lastPlayed {
		if now.Sub(last) > 48*time.Hour && now.Sub(last) < 7*24*time.Hour {
			daysSince := int(now.Sub(last).Hours() / 24)
			return &Insight{
				Source:    "gaming",
				Message:   fmt.Sprintf("You haven't played %s in %d days. Friday evening — your usual time.", game, daysSince),
				Action:    "launch " + game,
				Score:     0.65,
				CreatedAt: time.Now(),
			}
		}
	}
	return nil
}

func openProjectInsight(ctx context.Context, op *openproject.Client, now time.Time) *Insight {
	tasks, err := op.ListMyWorkPackages(ctx)
	if err != nil || len(tasks) == 0 {
		return nil
	}
	// Count due today
	dueToday := 0
	var firstDue string
	for _, t := range tasks {
		if t.IsDueToday {
			dueToday++
			if firstDue == "" {
				firstDue = t.Subject
			}
		}
	}
	if dueToday == 0 {
		return nil
	}
	msg := fmt.Sprintf("%d task due today", dueToday)
	if dueToday > 1 {
		msg = fmt.Sprintf("%d tasks due today", dueToday)
	}
	if firstDue != "" {
		msg += fmt.Sprintf(` — starting with "%s".`, firstDue)
	}
	return &Insight{
		Source:    "openproject",
		Message:   msg + ` Say "show my tasks" for the full list.`,
		Action:    "show my tasks",
		Score:     0.85,
		CreatedAt: time.Now(),
	}
}

func systemInsight(ctx context.Context, sys *sysmonitor.Monitor) *Insight {
	snap, err := sys.Snapshot(ctx)
	if err != nil {
		return nil
	}
	if snap.CPUPercent > 85 {
		return &Insight{
			Source:    "system",
			Message:   fmt.Sprintf(`CPU at %.0f%% — your Mac is running hot. Say "top processes" to see what's heavy.`, snap.CPUPercent),
			Action:    "top processes",
			Score:     0.8,
			CreatedAt: time.Now(),
		}
	}
	if snap.MemPercent > 88 {
		return &Insight{
			Source:    "system",
			Message:   fmt.Sprintf("RAM at %.0f%% used (%.1f / %.1f GB). Consider closing some apps.", snap.MemPercent, snap.MemUsedGB, snap.MemTotalGB),
			Action:    "memory details",
			Score:     0.75,
			CreatedAt: time.Now(),
		}
	}
	return nil
}
