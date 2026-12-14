package evolve

import "testing"

func TestParseDrafts(t *testing.T) {
	got := parseDrafts("Sure!\n```json\n[{\"kind\":\"tool_hint\",\"text\":\"Prefer search_memory first.\",\"evidence\":\"e\"},{\"kind\":\"x\",\"text\":\"b\"},{\"text\":\"c\"},{\"text\":\"d\"}]\n```")
	if len(got) != 3 || got[0].Kind != "tool_hint" {
		t.Fatalf("got %+v", got)
	}
	if parseDrafts("nothing") != nil || parseDrafts("[not json]") != nil {
		t.Fatal("expected nil on bad input")
	}
}

func TestQuestionKeyStable(t *testing.T) {
	if QuestionKey(" Hello ") != QuestionKey("hello") || QuestionKey("a") == QuestionKey("b") {
		t.Fatal("QuestionKey should normalise and differ")
	}
}
