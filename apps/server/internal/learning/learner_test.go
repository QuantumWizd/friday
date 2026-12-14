package learning

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/raghulr/voice-research-assistant/internal/memory"
	"github.com/raghulr/voice-research-assistant/internal/tools"
)

type fakeSearch struct{ urls []string }

func (f fakeSearch) Search(ctx context.Context, q string, n int) ([]tools.SearchResult, error) {
	var out []tools.SearchResult
	for _, u := range f.urls {
		out = append(out, tools.SearchResult{URL: u, Title: u})
	}
	return out, nil
}

type fakeFetch struct{ pages map[string]string }

func (f fakeFetch) Fetch(ctx context.Context, u string) (*tools.FetchResult, error) {
	t, ok := f.pages[u]
	if !ok {
		return nil, errors.New("404")
	}
	return &tools.FetchResult{URL: u, Title: u, Content: t}, nil
}

type fakeStore struct{ facts []memory.Fact }

func (s *fakeStore) SearchFacts(ctx context.Context, q string, n int) ([]memory.Fact, error) {
	return s.facts, nil
}
func (s *fakeStore) StoreFact(ctx context.Context, f memory.Fact) error {
	s.facts = append(s.facts, f)
	return nil
}

type fakeLedger struct {
	last  map[string]time.Time
	today int
}

func (l *fakeLedger) LastLearned(ctx context.Context, t string) (time.Time, bool, error) {
	v, ok := l.last[memory.NormalizeTopic(t)]
	return v, ok, nil
}
func (l *fakeLedger) LearnedToday(ctx context.Context) (int, error) { return l.today, nil }
func (l *fakeLedger) RecordLearned(ctx context.Context, t, o string, n int) error {
	l.last[memory.NormalizeTopic(t)] = time.Now()
	l.today++
	return nil
}

const goodReply = "```json\n" + `{"facts":[
 {"fact":"The first law of thermodynamics states that energy cannot be created or destroyed, only transformed.","source":"https://a.example/thermo","confidence":0.9},
 {"fact":"Entropy of an isolated system never decreases over time, according to the second law.","source":"https://a.example/thermo","confidence":0.8},
 {"fact":"The first law of thermodynamics says energy can't be created or destroyed, just transformed.","source":"https://b.example/x","confidence":0.9},
 {"fact":"Invented source fact that was never fetched at all by the learner here.","source":"https://evil.example/","confidence":0.9},
 {"fact":"too short","source":"https://a.example/thermo","confidence":0.9},
 {"fact":"Low confidence statement that the model itself was not sure about at all.","source":"https://a.example/thermo","confidence":0.2}
]}` + "\n```"

func newLearner(chat ChatFunc) (*Learner, *fakeStore, *fakeLedger) {
	st := &fakeStore{}
	led := &fakeLedger{last: map[string]time.Time{}}
	return &Learner{
		Search: fakeSearch{urls: []string{"https://a.example/thermo", "https://b.example/x", "https://dead.example/"}},
		Fetch:  fakeFetch{pages: map[string]string{"https://a.example/thermo": "Thermodynamics...", "https://b.example/x": "More text"}},
		Chat:   chat, Facts: st, Ledger: led,
	}, st, led
}

func TestLearnKeepsOnlyGroundedUniqueFacts(t *testing.T) {
	var sawUser string
	l, st, led := newLearner(func(ctx context.Context, sys, user string) (string, error) {
		sawUser = user
		return goodReply, nil
	})
	res, err := l.Learn(context.Background(), "thermodynamics", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Added) != 2 || len(st.facts) != 2 {
		t.Fatalf("want 2 facts (dupe, ungrounded, short, low-confidence dropped), got %d: %+v", len(res.Added), res.Added)
	}
	if res.Skipped != 4 {
		t.Errorf("skipped = %d, want 4", res.Skipped)
	}
	if !strings.Contains(sawUser, `<source url="https://a.example/thermo"`) || strings.Contains(sawUser, "dead.example") {
		t.Errorf("prompt should wrap fetched pages in <source> tags and skip failed fetches")
	}
	if st.facts[0].Topic != "thermodynamics" || st.facts[0].Sources[0] != "https://a.example/thermo" || st.facts[0].Origin != "web" {
		t.Errorf("provenance not kept: %+v", st.facts[0])
	}
	if led.today != 1 {
		t.Errorf("ledger not updated")
	}

	// cooldown blocks a re-learn unless forced
	if _, err := l.Learn(context.Background(), "Thermodynamics ", false); !errors.Is(err, ErrCooldown) {
		t.Errorf("want ErrCooldown, got %v", err)
	}
}

func TestLearnBudgetAndFiltering(t *testing.T) {
	l, _, led := newLearner(func(ctx context.Context, s, u string) (string, error) { return goodReply, nil })
	led.today = 20
	if _, err := l.Learn(context.Background(), "black holes", false); !errors.Is(err, ErrBudget) {
		t.Errorf("want ErrBudget, got %v", err)
	}
	led.today = 0
	for _, bad := range []string{"hi", "remind me to call mom", "what is my name", "  "} {
		if _, err := l.Learn(context.Background(), bad, false); !errors.Is(err, ErrNotFactual) {
			t.Errorf("%q should be rejected, got %v", bad, err)
		}
	}
}

func TestParseFactsToleratesGarbage(t *testing.T) {
	for _, raw := range []string{"", "no json here", "{not json}", `{"facts": "wrong type"}`} {
		if got := parseFacts(raw); len(got) != 0 {
			t.Errorf("parseFacts(%q) = %v", raw, got)
		}
	}
	if got := parseFacts(`Sure! {"facts":[{"fact":"x","source":"y","confidence":1}]} done`); len(got) != 1 {
		t.Errorf("should extract embedded JSON, got %v", got)
	}
}

func TestSinkReceivesTrainingExample(t *testing.T) {
	l, _, _ := newLearner(func(ctx context.Context, s, u string) (string, error) { return goodReply, nil })
	var in, out string
	l.Sink = func(ctx context.Context, i, o, m string) error { in, out = i, o; return nil }
	if _, err := l.Learn(context.Background(), "thermodynamics", false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(in, "Topic: thermodynamics") || !strings.Contains(out, "first law") {
		t.Errorf("training example missing content: %q / %q", in, out)
	}
}

func TestAlreadyKnownTopicIsNotReResearched(t *testing.T) {
	searched := false
	l, st, _ := newLearner(func(ctx context.Context, s, u string) (string, error) { searched = true; return goodReply, nil })
	for i := 0; i < 5; i++ {
		st.facts = append(st.facts, memory.Fact{Text: fmt.Sprintf("distinct saved fact number %d about the subject", i)})
	}
	if _, err := l.Learn(context.Background(), "thermodynamics basics", false); !errors.Is(err, ErrKnown) {
		t.Fatalf("want ErrKnown, got %v", err)
	}
	if searched {
		t.Fatal("must not call the LLM when enough facts are known")
	}
	if _, err := l.Learn(context.Background(), "thermodynamics basics", true); err != nil {
		t.Fatalf("force should still learn: %v", err)
	}
}

func TestParseFactsSalvagesTruncatedReply(t *testing.T) {
	raw := `{"facts":[{"fact":"first complete fact here","source":"s1","confidence":0.9},` +
		`{"fact":"second complete fact here","source":"s2","confidence":0.8},` +
		`{"fact":"third one is cut of`
	got := parseFacts(raw)
	if len(got) != 2 || got[1].Source != "s2" {
		t.Fatalf("want the 2 complete facts, got %+v", got)
	}
	// one malformed element in the middle: keep what came before it
	got = parseFacts(`{"facts":[{"fact":"ok one","source":"s","confidence":1},{"fact":"bad" "source":"s"},{"fact":"later","source":"s","confidence":1}]}`)
	if len(got) != 1 {
		t.Fatalf("want 1 fact before the malformed one, got %+v", got)
	}
}
