package worldtools

import (
	"strings"
	"testing"

	"github.com/raghulr/voice-research-assistant/internal/world"
)

func TestResolveCountry(t *testing.T) {
	cases := map[string]string{"india": "IN", "IN": "IN", " Japan ": "JP", "UK": "GB", "usa": "US",
		"the republic of india": "IN", "South Korea": "KR"}
	for in, want := range cases {
		got, _, ok := ResolveCountry(in)
		if !ok || got != want {
			t.Errorf("ResolveCountry(%q) = %q,%v want %q", in, got, ok, want)
		}
	}
	if _, _, ok := ResolveCountry("atlantis"); ok {
		t.Error("atlantis should not resolve")
	}
	if _, _, ok := ResolveCountry(""); ok {
		t.Error("empty should not resolve")
	}
}

func TestCountriesAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range Countries {
		if len(c.Code) != 2 || seen[c.Code] {
			t.Errorf("bad or duplicate code %q", c.Code)
		}
		seen[c.Code] = true
	}
}

func TestCountryText(t *testing.T) {
	got := CountryText(&world.Country{Name: "India", Capital: "New Delhi", Population: 1.43e9, Region: "Asia", Subregion: "Southern Asia",
		Languages: []world.Language{{Name: "Hindi"}, {Name: "English"}}, Currencies: []world.Currency{{Code: "INR", Name: "Indian rupee"}}})
	for _, want := range []string{"India", "capital New Delhi", "1.43 billion", "Hindi, English", "Indian rupee (INR)"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
}
