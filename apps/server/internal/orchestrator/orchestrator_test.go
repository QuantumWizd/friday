package orchestrator

import (
	"context"
	"testing"

	"github.com/raghulr/voice-research-assistant/internal/config"
	"github.com/raghulr/voice-research-assistant/internal/tools"
	"go.uber.org/zap"
)

type mockSearch struct{}

func (m *mockSearch) Search(ctx context.Context, query string, maxResults int) ([]tools.SearchResult, error) {
	return []tools.SearchResult{
		{URL: "http://example.com/1", Title: "Result 1", Snippet: "Snippet 1"},
		{URL: "http://example.com/2", Title: "Result 2", Snippet: "Snippet 2"},
	}, nil
}

type mockFetch struct{}

func (m *mockFetch) Fetch(ctx context.Context, url string) (*tools.FetchResult, error) {
	return &tools.FetchResult{
		URL:     url,
		Title:   "Test Page",
		Content: "Test content for " + url,
	}, nil
}

type mockLLM struct{}

func (m *mockLLM) GenerateSearchQuery(ctx context.Context, userQuery string) (string, error) {
	return userQuery, nil
}

func (m *mockLLM) Summarize(ctx context.Context, query string, contents []tools.FetchResult) (string, error) {
	return "Test summary", nil
}

func (m *mockLLM) ProposeDraft(ctx context.Context, summary string, citations []tools.SearchResult) (title, content string, err error) {
	return "Test Title", "Test Content", nil
}

func TestOrchestrator_Research(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	cfg := &config.SecurityConfig{
		MaxFetchCount: 5,
	}

	orch := New(&mockSearch{}, &mockFetch{}, &mockLLM{}, nil, nil, cfg, logger)

	response, err := orch.Research(context.Background(), "test query", 2)
	if err != nil {
		t.Fatalf("Research() error = %v", err)
	}

	if response.Summary != "Test summary" {
		t.Errorf("Summary = %v, want 'Test summary'", response.Summary)
	}

	if len(response.Citations) != 2 {
		t.Errorf("Citations length = %v, want 2", len(response.Citations))
	}

	if response.DraftNote == nil {
		t.Error("DraftNote is nil, want not nil")
	}
}

func TestOrchestrator_Research_EnforcesMaxFetchCount(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	cfg := &config.SecurityConfig{
		MaxFetchCount: 1,
	}

	orch := New(&mockSearch{}, &mockFetch{}, &mockLLM{}, nil, nil, cfg, logger)

	response, err := orch.Research(context.Background(), "test query", 10)
	if err != nil {
		t.Fatalf("Research() error = %v", err)
	}

	if len(response.Citations) > 1 {
		t.Errorf("Citations length = %v, want <= 1 (enforced by MaxFetchCount)", len(response.Citations))
	}
}

func TestCleanAnswerUnwrapsBareDoneArgs(t *testing.T) {
	got := cleanAnswer(`{   "answer": "Here you go: fmt.Println(\"hi\")" }`)
	if got != `Here you go: fmt.Println("hi")` {
		t.Fatalf("got %q", got)
	}
	if got := cleanAnswer("plain answer"); got != "plain answer" {
		t.Fatalf("got %q", got)
	}
}
