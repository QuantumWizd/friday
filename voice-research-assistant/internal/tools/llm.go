package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/raghulr/voice-research-assistant/internal/config"
)

type PlaceholderLLM struct {
	cfg *config.LLMConfig
}

func NewPlaceholderLLM(cfg *config.LLMConfig) *PlaceholderLLM {
	return &PlaceholderLLM{cfg: cfg}
}

func (l *PlaceholderLLM) GenerateSearchQuery(ctx context.Context, userQuery string) (string, error) {
	return userQuery, nil
}

func (l *PlaceholderLLM) Summarize(ctx context.Context, query string, contents []FetchResult) (string, error) {
	var contentParts []string
	for i, content := range contents {
		excerpt := content.Content
		if len(excerpt) > 500 {
			excerpt = excerpt[:500] + "..."
		}
		contentParts = append(contentParts, fmt.Sprintf("[Source %d - %s]: %s", i+1, content.Title, excerpt))
	}

	summary := fmt.Sprintf("Summary for query '%s':\n\n%s\n\n[PLACEHOLDER LLM] This is a placeholder summary. Replace with actual LLM integration (OpenAI, Anthropic, etc.)",
		query, strings.Join(contentParts, "\n\n"))

	return summary, nil
}

func (l *PlaceholderLLM) ProposeDraft(ctx context.Context, summary string, citations []SearchResult) (title, content string, err error) {
	title = "Research Note"
	content = fmt.Sprintf("%s\n\nSources:\n", summary)

	for i, citation := range citations {
		content += fmt.Sprintf("%d. %s - %s\n", i+1, citation.Title, citation.URL)
	}

	return title, content, nil
}
