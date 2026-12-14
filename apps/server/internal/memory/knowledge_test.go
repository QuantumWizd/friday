package memory

import (
	"reflect"
	"testing"
)

func TestQueryTerms(t *testing.T) {
	got := queryTerms("How do dying stars become black holes?")
	want := []string{"dying", "stars", "become", "black", "holes"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("queryTerms = %v, want %v", got, want)
	}
	if len(queryTerms("hi")) != 0 {
		t.Error("filler-only query should have no terms")
	}
}

func TestRelatedScore(t *testing.T) {
	terms := queryTerms("how dying stars become black holes")
	if got := relatedScore(terms, "black holes: a massive star's core collapses into a black hole"); got < 2 {
		t.Errorf("plural/singular should match, score=%d", got)
	}
	if got := relatedScore(terms, "The first law of thermodynamics states that energy is conserved"); got != 0 {
		t.Errorf("unrelated fact scored %d", got)
	}
}

func TestNormalizeTopic(t *testing.T) {
	if got := NormalizeTopic("  Laws  of   Thermodynamics "); got != "laws of thermodynamics" {
		t.Errorf("got %q", got)
	}
}
