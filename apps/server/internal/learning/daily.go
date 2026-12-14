package learning

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/raghulr/voice-research-assistant/internal/memory"
	"github.com/raghulr/voice-research-assistant/internal/world"
	"github.com/raghulr/voice-research-assistant/internal/worldtools"
)

// WorldSource is the slice of world.Client the daily job needs.
type WorldSource interface {
	APOD(ctx context.Context, date string) (*world.APOD, error)
	Asteroids(ctx context.Context, start time.Time) ([]world.Asteroid, error)
	Country(ctx context.Context, code string) (*world.Country, error)
}

// Notifier delivers the brief (Telegram, falling back to ntfy).
type Notifier func(ctx context.Context, title, text, link string) error

// Daily learns something new from NASA and World data every day and sends a
// short brief. Each source is independent: if one fails, the others still run.
type Daily struct {
	World   WorldSource
	Learner *Learner
	Notify  Notifier // nil = learn only, don't message
	// Personal, when set, adds the user's own day (calendar, mail, reminders,
	// money) at the top of the brief. Empty text means nothing to add.
	Personal func(ctx context.Context) string
	BaseURL  string // Friday's public URL, for the brief's link
	Log      *zap.Logger
	Now      func() time.Time
}

// Brief is what one run learned and sent.
type Brief struct {
	Date       string   `json:"date"`
	Text       string   `json:"text"`
	FactsAdded int      `json:"facts_added"`
	Sources    []string `json:"sources"` // what contributed: apod, asteroids, country
	Errors     []string `json:"errors,omitempty"`
	Sent       bool     `json:"sent"`
}

func (d *Daily) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// Run learns from today's NASA and World data and (if Notify is set and
// send is true) messages the brief. It errors only if nothing could be learned.
func (d *Daily) Run(ctx context.Context, send bool) (*Brief, error) {
	if d.Log == nil {
		d.Log = zap.NewNop()
	}
	now := d.now()
	br := &Brief{Date: now.Format("2006-01-02")}
	var lines []string

	fail := func(what string, err error) {
		if errors.Is(err, ErrCooldown) { // already learned today — still fine for the brief
			return
		}
		br.Errors = append(br.Errors, what+": "+err.Error())
		d.Log.Warn("daily learning: source failed", zap.String("source", what), zap.Error(err))
	}

	// 1. NASA picture of the day — prose, so the LLM distils it.
	if apod, err := d.World.APOD(ctx, ""); err != nil {
		fail("apod", err)
	} else {
		topic := "nasa apod " + apod.Date
		src := apod.URL
		if !strings.HasPrefix(src, "https://") {
			src = "https://science.nasa.gov/apod"
		}
		res, err := d.Learner.LearnFromPages(ctx, topic, "nasa", []Page{{URL: src, Title: apod.Title, Text: apod.Title + ". " + apod.Explanation}})
		if err != nil {
			fail("apod", err)
		} else {
			br.FactsAdded += len(res.Added)
		}
		br.Sources = append(br.Sources, "apod")
		lines = append(lines, fmt.Sprintf("🔭 NASA picture: %s — %s", apod.Title, firstSentence(apod.Explanation, 190)))
	}

	// 2. Asteroids this week — structured, so facts are written directly.
	if list, err := d.World.Asteroids(ctx, now); err != nil {
		fail("asteroids", err)
	} else if len(list) > 0 {
		sort.Slice(list, func(i, j int) bool { return list[i].MissLunar < list[j].MissLunar })
		n := len(list)
		if n > 3 {
			n = 3
		}
		var facts []memory.Fact
		for _, a := range list[:n] {
			facts = append(facts, asteroidFact(a))
		}
		res, err := d.Learner.StoreDirect(ctx, "nasa asteroids week of "+now.Format("2006-01-02"), "nasa", facts)
		if err != nil {
			fail("asteroids", err)
		} else {
			br.FactsAdded += len(res.Added)
		}
		br.Sources = append(br.Sources, "asteroids")
		c := list[0]
		lines = append(lines, fmt.Sprintf("☄️ Closest asteroid this week: %s on %s, %.1f× the Moon's distance (%s).",
			c.Name, shortDate(c.Approach), c.MissLunar, hazard(c.Hazardous)))
	}

	// 3. Country of the day — structured, written directly.
	code := worldtools.Countries[now.YearDay()%len(worldtools.Countries)]
	if c, err := d.World.Country(ctx, code.Code); err != nil {
		fail("country", err)
	} else {
		res, err := d.Learner.StoreDirect(ctx, "country "+c.Name, "world", countryFacts(c, code.Code))
		if err != nil {
			fail("country", err)
		} else {
			br.FactsAdded += len(res.Added)
		}
		br.Sources = append(br.Sources, "country")
		lines = append(lines, fmt.Sprintf("🌍 Country of the day: %s %s — %s", c.Name, c.FlagEmoji, worldtools.CountryText(c)))
	}

	if d.Personal != nil {
		if p := strings.TrimSpace(d.Personal(ctx)); p != "" {
			lines = append([]string{p}, lines...)
		}
	}
	if len(lines) == 0 {
		return br, fmt.Errorf("nothing could be learned today (%s)", strings.Join(br.Errors, "; "))
	}
	br.Text = "Good morning — your Friday brief for " + now.Format("Mon 2 Jan") + "\n\n" + strings.Join(lines, "\n\n") +
		fmt.Sprintf("\n\nI saved %d new fact(s) to my memory today.", br.FactsAdded)

	if send && d.Notify != nil {
		if err := d.Notify(ctx, "Friday daily brief", br.Text, strings.TrimRight(d.BaseURL, "/")+"/sky"); err != nil {
			br.Errors = append(br.Errors, "send: "+err.Error())
			d.Log.Warn("daily learning: could not send brief", zap.Error(err))
		} else {
			br.Sent = true
		}
	}
	d.Log.Info("daily learning done", zap.Int("facts_added", br.FactsAdded), zap.Strings("sources", br.Sources), zap.Bool("sent", br.Sent))
	return br, nil
}

func hazard(h bool) string {
	if h {
		return "flagged potentially hazardous"
	}
	return "not hazardous"
}

func shortDate(s string) string {
	if i := strings.Index(s, " "); i > 0 {
		return s[:i]
	}
	return s
}

// firstSentence returns the first sentence of s, capped at max characters.
func firstSentence(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if i := strings.Index(s, ". "); i > 20 && i < max {
		return s[:i+1]
	}
	if len(s) > max {
		return s[:max] + "…"
	}
	return s
}

func asteroidFact(a world.Asteroid) memory.Fact {
	text := fmt.Sprintf("Near-Earth asteroid %s passes Earth on %s at %.1f times the Moon's distance (%.0f km), about %.0f–%.0f m wide, travelling %.0f km/h; NASA lists it as %s.",
		a.Name, shortDate(a.Approach), a.MissLunar, a.MissKm, a.DiameterMin, a.DiameterMax, a.SpeedKmh, hazard(a.Hazardous))
	src := a.URL
	if !strings.HasPrefix(src, "http") {
		src = "https://cneos.jpl.nasa.gov/ca/"
	}
	return memory.Fact{Text: text, Sources: []string{src}}
}

func countryFacts(c *world.Country, code string) []memory.Fact {
	src := []string{"https://data.worldbank.org/country/" + code}
	mk := func(format string, args ...any) memory.Fact {
		return memory.Fact{Text: fmt.Sprintf(format, args...), Sources: src}
	}
	var out []memory.Fact
	if c.Capital != "" {
		out = append(out, mk("The capital of %s is %s.", c.Name, c.Capital))
	}
	if c.Population > 0 {
		yr := ""
		if c.PopulationYr != "" {
			yr = " (" + c.PopulationYr + ")"
		}
		out = append(out, mk("%s has a population of about %.2f million%s.", c.Name, c.Population/1e6, yr))
	}
	if c.AreaKm2 > 0 {
		out = append(out, mk("%s covers about %.0f square kilometres.", c.Name, c.AreaKm2))
	}
	if c.Region != "" {
		out = append(out, mk("%s is in %s.", c.Name, strings.TrimSpace(c.Region+", "+c.Subregion)))
	}
	var langs, cur []string
	for _, l := range c.Languages {
		langs = append(langs, l.Name)
	}
	for _, x := range c.Currencies {
		cur = append(cur, x.Name+" ("+x.Code+")")
	}
	if len(langs) > 0 {
		out = append(out, mk("Languages spoken in %s include %s.", c.Name, strings.Join(langs, ", ")))
	}
	if len(cur) > 0 {
		out = append(out, mk("The currency of %s is the %s.", c.Name, strings.Join(cur, ", ")))
	}
	return out
}
