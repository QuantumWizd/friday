package tools

import "context"

type SearchResult struct {
	URL     string
	Title   string
	Snippet string
}

type SearchTool interface {
	Search(ctx context.Context, query string, maxResults int) ([]SearchResult, error)
}

type FetchResult struct {
	URL     string
	Title   string
	Content string
}

type FetchTool interface {
	Fetch(ctx context.Context, url string) (*FetchResult, error)
}

type LLMTool interface {
	GenerateSearchQuery(ctx context.Context, userQuery string) (string, error)
	Summarize(ctx context.Context, query string, contents []FetchResult) (summary string, err error)
	ProposeDraft(ctx context.Context, summary string, citations []SearchResult) (title, content string, err error)
}
