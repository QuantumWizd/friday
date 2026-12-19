package learning

import (
	"context"
	"testing"
	"time"
)

func TestParseFeedFormats(t *testing.T) {
	rss := `<rss><channel><item><title>A &amp; B</title><link>https://x.test/a</link><description>&lt;p&gt;Hello world&lt;/p&gt;</description></item><item><title>no link</title></item></channel></rss>`
	atom := `<feed xmlns="http://www.w3.org/2005/Atom"><entry><title>Go 1.30</title><link rel="alternate" href="https://go.test/x"/><summary>Released</summary></entry></feed>`
	rdf := `<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#" xmlns="http://purl.org/rss/1.0/"><item><title>DW story</title><link>https://dw.test/1</link><description>text</description></item></rdf:RDF>`
	for name, tc := range map[string]struct {
		in    string
		title string
		link  string
	}{"rss": {rss, "A & B", "https://x.test/a"}, "atom": {atom, "Go 1.30", "https://go.test/x"}, "rdf": {rdf, "DW story", "https://dw.test/1"}} {
		items, err := ParseFeed([]byte(tc.in), Feed{Name: name})
		if err != nil || len(items) != 1 || items[0].Title != tc.title || items[0].Link != tc.link {
			t.Fatalf("%s: %v %+v", name, err, items)
		}
	}
	if items, _ := ParseFeed([]byte(rss), Feed{}); items[0].Summary != "Hello world" {
		t.Fatalf("summary not stripped: %q", items[0].Summary)
	}
}

func TestAllowedPacing(t *testing.T) {
	midnight := dayStart(time.Date(2026, 12, 19, 10, 0, 0, 0, ist))
	if got := allowed(1500, midnight, 40); got != 40 {
		t.Fatalf("start of day: %d", got)
	}
	noon := midnight.Add(12 * time.Hour)
	if got := allowed(1500, noon, 40); got != 790 {
		t.Fatalf("noon: %d", got)
	}
}

func TestQuotasSumToOne(t *testing.T) {
	s := 0.0
	for _, q := range autoQuota {
		s += q
	}
	if s < 0.999 || s > 1.001 {
		t.Fatalf("quota sum %v", s)
	}
}

type fakeAutoStore struct {
	seen  map[string]bool
	facts map[string]int
}

func (f *fakeAutoStore) MarkSeen(_ context.Context, u, _ string) (bool, error) {
	if f.seen[u] {
		return false, nil
	}
	f.seen[u] = true
	return true, nil
}
func (f *fakeAutoStore) FactsSince(context.Context, time.Time, []string) (map[string]int, error) {
	return f.facts, nil
}
func (f *fakeAutoStore) PruneFacts(context.Context, []string, time.Time) (int64, error) {
	return 0, nil
}

func TestTickPacingAndSeen(t *testing.T) {
	st := &fakeAutoStore{seen: map[string]bool{}, facts: map[string]int{"tech": 99999}}
	a := &AutoLearner{Store: st, Feeds: []Feed{}}
	// Far ahead of the pacing line: nothing to do, nothing marked seen.
	if err := a.Tick(context.Background(), false); err != errNothing || len(st.seen) != 0 {
		t.Fatalf("expected idle, got %v seen=%v", err, st.seen)
	}
	a.Pause()
	st.facts = map[string]int{}
	if err := a.Tick(context.Background(), false); err != errNothing {
		t.Fatalf("paused tick should idle: %v", err)
	}
}

func TestParseFactsRepeatedKey(t *testing.T) {
	raw := `{"facts":[{"fact":"Go 1.30 adds platform-independent SIMD support to the standard library.","source":"https://a.test","confidence":0.8}],"facts":[]}`
	if got := parseFacts(raw); len(got) != 1 {
		t.Fatalf("want 1 fact, got %d", len(got))
	}
}

func TestJunkTitle(t *testing.T) {
	for _, s := range []string{"ABT Promo Codes & Discounts for December 2026", "Best Electric Bikes (2026)", "[$] LWN.net Weekly Edition for December 17"} {
		if !junkTitle.MatchString(s) {
			t.Errorf("should skip %q", s)
		}
	}
	if junkTitle.MatchString("Platform-independent SIMD in Go") {
		t.Error("real article skipped")
	}
}
