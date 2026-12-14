package learning

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/raghulr/voice-research-assistant/internal/world"
)

type fakeWorld struct {
	apodErr error
	neos    []world.Asteroid
}

func (f fakeWorld) APOD(ctx context.Context, date string) (*world.APOD, error) {
	if f.apodErr != nil {
		return nil, f.apodErr
	}
	return &world.APOD{Date: "2026-12-14", Title: "The Horsehead Nebula", URL: "https://apod.nasa.gov/apod/image/horse.jpg",
		Explanation: "The Horsehead Nebula is a dark cloud of dust and gas in Orion. It is about 1,500 light-years away."}, nil
}
func (f fakeWorld) Asteroids(ctx context.Context, start time.Time) ([]world.Asteroid, error) {
	return f.neos, nil
}
func (f fakeWorld) Country(ctx context.Context, code string) (*world.Country, error) {
	return &world.Country{Code: code, Name: "Japan", Capital: "Tokyo", Population: 124e6, AreaKm2: 377975, Region: "Asia", Subregion: "Eastern Asia",
		Languages: []world.Language{{Name: "Japanese"}}, Currencies: []world.Currency{{Code: "JPY", Name: "Japanese yen"}}, FlagEmoji: "🇯🇵"}, nil
}

const apodReply = `{"facts":[{"fact":"The Horsehead Nebula is a dark cloud of dust and gas in the constellation Orion.","source":"https://apod.nasa.gov/apod/image/horse.jpg","confidence":0.95}]}`

func TestDailyRunLearnsAndBriefs(t *testing.T) {
	l, st, _ := newLearner(func(ctx context.Context, s, u string) (string, error) { return apodReply, nil })
	var title, text, link string
	d := &Daily{
		World: fakeWorld{neos: []world.Asteroid{
			{Name: "2026 AB", Approach: "2026-12-16 08:00", MissLunar: 7.5, MissKm: 2.9e6, DiameterMin: 100, DiameterMax: 220, SpeedKmh: 50000, URL: "https://ssd.jpl.nasa.gov/x"},
			{Name: "2026 XY", Approach: "2026-12-15 01:00", MissLunar: 2.1, MissKm: 8e5, DiameterMin: 20, DiameterMax: 40, SpeedKmh: 30000, Hazardous: true},
		}},
		Learner: l, BaseURL: "https://friday.example/",
		Notify: func(ctx context.Context, ti, te, li string) error { title, text, link = ti, te, li; return nil },
		Now:    func() time.Time { return time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC) },
	}
	br, err := d.Run(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if !br.Sent || title != "Friday daily brief" || link != "https://friday.example/sky" {
		t.Errorf("brief not sent correctly: sent=%v title=%q link=%q", br.Sent, title, link)
	}
	for _, want := range []string{"Horsehead Nebula", "2026 XY", "hazardous", "Japan", "Tokyo"} {
		if !strings.Contains(text, want) {
			t.Errorf("brief missing %q:\n%s", want, text)
		}
	}
	origins := map[string]int{}
	for _, f := range st.facts {
		origins[f.Origin]++
		if len(f.Sources) == 0 || !strings.HasPrefix(f.Sources[0], "http") {
			t.Errorf("fact without source: %+v", f)
		}
	}
	if origins["nasa"] < 3 || origins["world"] < 4 || br.FactsAdded != len(st.facts) {
		t.Errorf("origins=%v added=%d stored=%d", origins, br.FactsAdded, len(st.facts))
	}
	if !strings.Contains(text, "2.1× the Moon") { // closest asteroid is the 2.1 one
		t.Errorf("should name the closest asteroid first:\n%s", text)
	}
}

func TestDailySurvivesOneSourceFailing(t *testing.T) {
	l, _, _ := newLearner(func(ctx context.Context, s, u string) (string, error) { return apodReply, nil })
	d := &Daily{World: fakeWorld{apodErr: errors.New("nasa 500")}, Learner: l,
		Now: func() time.Time { return time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC) }}
	br, err := d.Run(context.Background(), false)
	if err != nil {
		t.Fatalf("country should still work: %v", err)
	}
	if len(br.Errors) != 1 || !strings.Contains(br.Errors[0], "apod") || br.Sent {
		t.Errorf("errors=%v sent=%v", br.Errors, br.Sent)
	}
	if strings.Contains(br.Text, "NASA picture") || !strings.Contains(br.Text, "Country of the day") {
		t.Errorf("brief should skip the failed source:\n%s", br.Text)
	}
}

func TestFirstSentence(t *testing.T) {
	if got := firstSentence("The Horsehead Nebula is a dark cloud in Orion. It is far away.", 190); got != "The Horsehead Nebula is a dark cloud in Orion." {
		t.Errorf("got %q", got)
	}
	if got := firstSentence(strings.Repeat("x", 300), 50); len(got) > 55 {
		t.Errorf("not capped: %d", len(got))
	}
}
