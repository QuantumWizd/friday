package orchestrator

import (
	"context"
	"fmt"

	"go.uber.org/zap"

	"github.com/raghulr/voice-research-assistant/internal/config"
	"github.com/raghulr/voice-research-assistant/internal/models"
	"github.com/raghulr/voice-research-assistant/internal/storage"
	"github.com/raghulr/voice-research-assistant/internal/tools"
)

type Orchestrator struct {
	search  tools.SearchTool
	fetch   tools.FetchTool
	llm     tools.LLMTool
	storage *storage.Storage
	cfg     *config.SecurityConfig
	logger  *zap.Logger
}

func New(search tools.SearchTool, fetch tools.FetchTool, llm tools.LLMTool, storage *storage.Storage, cfg *config.SecurityConfig, logger *zap.Logger) *Orchestrator {
	return &Orchestrator{
		search:  search,
		fetch:   fetch,
		llm:     llm,
		storage: storage,
		cfg:     cfg,
		logger:  logger,
	}
}

func (o *Orchestrator) Research(ctx context.Context, query string, maxSources int) (*models.ResearchResponse, error) {
	if maxSources > o.cfg.MaxFetchCount {
		maxSources = o.cfg.MaxFetchCount
	}
	if maxSources <= 0 {
		maxSources = 5
	}

	o.logger.Info("generating search query", zap.String("user_query", query))
	searchQuery, err := o.llm.GenerateSearchQuery(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to generate search query: %w", err)
	}

	o.logger.Info("searching", zap.String("search_query", searchQuery), zap.Int("max_results", maxSources))
	searchResults, err := o.search.Search(ctx, searchQuery, maxSources)
	if err != nil {
		return nil, fmt.Errorf("failed to search: %w", err)
	}

	o.logger.Info("fetching pages", zap.Int("count", len(searchResults)))
	var fetchResults []tools.FetchResult
	var citations []models.Citation

	for i, result := range searchResults {
		if i >= maxSources {
			break
		}

		fetchResult, err := o.fetch.Fetch(ctx, result.URL)
		if err != nil {
			o.logger.Warn("failed to fetch URL", zap.String("url", result.URL), zap.Error(err))
			continue
		}

		fetchResults = append(fetchResults, *fetchResult)
		citations = append(citations, models.Citation{
			URL:   result.URL,
			Title: result.Title,
		})
	}

	if len(fetchResults) == 0 {
		return nil, fmt.Errorf("no content could be fetched")
	}

	o.logger.Info("summarizing content", zap.Int("sources", len(fetchResults)))
	summary, err := o.llm.Summarize(ctx, query, fetchResults)
	if err != nil {
		return nil, fmt.Errorf("failed to summarize: %w", err)
	}

	o.logger.Info("proposing draft note")
	title, content, err := o.llm.ProposeDraft(ctx, summary, searchResults)
	if err != nil {
		return nil, fmt.Errorf("failed to propose draft: %w", err)
	}

	response := &models.ResearchResponse{
		Summary:   summary,
		Citations: citations,
		DraftNote: &struct {
			Title   string           `json:"title"`
			Content string           `json:"content"`
			Sources []models.Citation `json:"sources"`
		}{
			Title:   title,
			Content: content,
			Sources: citations,
		},
	}

	return response, nil
}

func (o *Orchestrator) DigestSources(ctx context.Context, sources []string) ([]*models.NoteDraft, error) {
	var drafts []*models.NoteDraft

	for _, source := range sources {
		o.logger.Info("processing digest source", zap.String("source", source))

		fetchResult, err := o.fetch.Fetch(ctx, source)
		if err != nil {
			o.logger.Warn("failed to fetch digest source", zap.String("source", source), zap.Error(err))
			continue
		}

		summary, err := o.llm.Summarize(ctx, "daily digest", []tools.FetchResult{*fetchResult})
		if err != nil {
			o.logger.Warn("failed to summarize digest source", zap.String("source", source), zap.Error(err))
			continue
		}

		title, content, err := o.llm.ProposeDraft(ctx, summary, []tools.SearchResult{
			{URL: source, Title: fetchResult.Title},
		})
		if err != nil {
			o.logger.Warn("failed to propose draft for digest", zap.String("source", source), zap.Error(err))
			continue
		}

		draft, err := o.storage.CreateDraft(ctx, &models.CreateDraftRequest{
			Title:   title,
			Content: content,
			Citations: []models.Citation{
				{URL: source, Title: fetchResult.Title},
			},
			CreatedBy: "system-digest",
		})
		if err != nil {
			o.logger.Error("failed to create draft", zap.Error(err))
			continue
		}

		drafts = append(drafts, draft)
	}

	return drafts, nil
}
