package orchestrator

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/raghulr/voice-research-assistant/internal/config"
	"github.com/raghulr/voice-research-assistant/internal/learning"
	"github.com/raghulr/voice-research-assistant/internal/memory"
	"github.com/raghulr/voice-research-assistant/internal/models"
	"github.com/raghulr/voice-research-assistant/internal/storage"
	"github.com/raghulr/voice-research-assistant/internal/tools"
)

// NamedLLM pairs a provider label with an LLM tool implementation.
type NamedLLM struct {
	Provider string // "claude", "openai", "ollama"
	Model    string
	Tool     tools.LLMTool
}

type Orchestrator struct {
	search  tools.SearchTool
	fetch   tools.FetchTool
	llm     tools.LLMTool
	mem     *memory.Memory
	storage *storage.Storage
	cfg     *config.SecurityConfig
	logger  *zap.Logger

	learner *learning.Learner // optional; set via SetLearner during startup
	world   WorldTools        // optional; set via SetWorldTools during startup
	evo     Evolution         // optional; set via SetEvolution during startup

	personaVoice string // set once via SetPersonaVoice during startup, before serving requests
}

func New(search tools.SearchTool, fetch tools.FetchTool, llm tools.LLMTool, mem *memory.Memory, storage *storage.Storage, cfg *config.SecurityConfig, logger *zap.Logger) *Orchestrator {
	return &Orchestrator{
		search:  search,
		fetch:   fetch,
		llm:     llm,
		mem:     mem,
		storage: storage,
		cfg:     cfg,
		logger:  logger,
	}
}

// SetPersonaVoice injects the assistant's persona/character into every
// AgentAnswer call, not just questions classified as "personal" — without
// this, only identity questions ever hear about who the assistant is meant
// to be, and everything else gets a flat, generic system prompt.
func (o *Orchestrator) SetPersonaVoice(voice string) {
	o.personaVoice = voice
}

// SetLearner enables the learn_topic tool and automatic learning from web
// lookups. Call once during startup, before serving requests.
func (o *Orchestrator) SetLearner(l *learning.Learner) { o.learner = l }

// Evolution records tool performance and supplies the behaviour rules the
// user has approved (see internal/evolve). Only approved rules reach the prompt.
type Evolution interface {
	LogToolCall(tool string, ok bool, d time.Duration, question, errMsg string)
	ApprovedRules(ctx context.Context) []string
}

// SetEvolution enables tool-call logging and approved prompt rules. Call once
// during startup, before serving requests.
func (o *Orchestrator) SetEvolution(e Evolution) { o.evo = e }

// WorldTools are the NASA / World data tools the chat agent can call. Each
// returns compact plain text (see internal/worldtools).
type WorldTools interface {
	APOD(ctx context.Context) (string, error)
	Asteroids(ctx context.Context) (string, error)
	Country(ctx context.Context, q string) (string, error)
	Weather(ctx context.Context, q string) (string, error)
	News(ctx context.Context, q string) (string, error)
}

// SetWorldTools enables the nasa_* and world_* agent tools. Call once during
// startup, before serving requests.
func (o *Orchestrator) SetWorldTools(w WorldTools) { o.world = w }

// Complete runs one system+user completion on the configured LLM.
func (o *Orchestrator) Complete(ctx context.Context, system, user string) (string, error) {
	return o.chatComplete(ctx, []chatMessage{
		{Role: "system", Content: system},
		{Role: "user", Content: user},
	})
}

func (o *Orchestrator) Research(ctx context.Context, query string, maxSources int) (*models.ResearchResponse, error) {
	pipelineStart := time.Now()

	if maxSources > o.cfg.MaxFetchCount {
		maxSources = o.cfg.MaxFetchCount
	}
	if maxSources <= 0 {
		maxSources = 5
	}

	// Stage 1: Generate search query via Ollama
	stage1Start := time.Now()
	o.logger.Info("[STAGE 1/5] generating search query via ollama", zap.String("user_query", query))
	searchQuery, err := o.llm.GenerateSearchQuery(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to generate search query: %w", err)
	}
	o.logger.Info("[STAGE 1/5] search query generated",
		zap.String("search_query", searchQuery),
		zap.Duration("duration", time.Since(stage1Start)))

	// Stage 2: Search Google
	stage2Start := time.Now()
	o.logger.Info("[STAGE 2/5] searching google", zap.String("search_query", searchQuery), zap.Int("max_results", maxSources))
	searchResults, err := o.search.Search(ctx, searchQuery, maxSources)
	if err != nil {
		return nil, fmt.Errorf("failed to search: %w", err)
	}
	o.logger.Info("[STAGE 2/5] google search complete",
		zap.Int("results_found", len(searchResults)),
		zap.Duration("duration", time.Since(stage2Start)))

	// Stage 3: Fetch pages
	stage3Start := time.Now()
	o.logger.Info("[STAGE 3/5] fetching pages", zap.Int("count", len(searchResults)))
	var fetchResults []tools.FetchResult
	var citations []models.Citation

	for i, result := range searchResults {
		if i >= maxSources {
			break
		}

		fetchStart := time.Now()
		fetchResult, err := o.fetch.Fetch(ctx, result.URL)
		if err != nil {
			o.logger.Warn("[STAGE 3/5] failed to fetch URL",
				zap.String("url", result.URL),
				zap.Error(err),
				zap.Duration("duration", time.Since(fetchStart)))
			continue
		}

		o.logger.Info("[STAGE 3/5] page fetched",
			zap.Int("source_num", i+1),
			zap.String("url", result.URL),
			zap.Int("content_length", len(fetchResult.Content)),
			zap.Duration("duration", time.Since(fetchStart)))

		fetchResults = append(fetchResults, *fetchResult)
		citations = append(citations, models.Citation{
			URL:   result.URL,
			Title: result.Title,
		})
	}
	o.logger.Info("[STAGE 3/5] all pages fetched",
		zap.Int("successful", len(fetchResults)),
		zap.Int("total", len(searchResults)),
		zap.Duration("duration", time.Since(stage3Start)))

	if len(fetchResults) == 0 {
		return nil, fmt.Errorf("no content could be fetched")
	}

	// Stage 4: Summarize via Ollama — inject similar past research as background context
	stage4Start := time.Now()
	o.logger.Info("[STAGE 4/5] summarizing content via ollama", zap.Int("sources", len(fetchResults)))
	summarizeInputs := fetchResults
	if o.mem != nil {
		if pastEntries, memErr := o.mem.Search(ctx, query, 3); memErr == nil && len(pastEntries) > 0 {
			var sb strings.Builder
			sb.WriteString("RELEVANT PAST RESEARCH (background context — do not repeat verbatim):\n")
			for _, e := range pastEntries {
				sb.WriteString("---\n")
				sb.WriteString(e.Content)
				sb.WriteString("\n")
			}
			summarizeInputs = append([]tools.FetchResult{{
				URL:     "",
				Title:   "Past Research Context",
				Content: sb.String(),
			}}, fetchResults...)
			o.logger.Info("[STAGE 4/5] injected past research context", zap.Int("entries", len(pastEntries)))
		}
	}
	summary, err := o.llm.Summarize(ctx, query, summarizeInputs)
	if err != nil {
		return nil, fmt.Errorf("failed to summarize: %w", err)
	}
	o.logger.Info("[STAGE 4/5] summarization complete",
		zap.Int("summary_length", len(summary)),
		zap.Duration("duration", time.Since(stage4Start)))

	// Stage 5: Propose draft note via Ollama
	stage5Start := time.Now()
	o.logger.Info("[STAGE 5/5] proposing draft note via ollama")
	title, content, err := o.llm.ProposeDraft(ctx, summary, searchResults)
	if err != nil {
		return nil, fmt.Errorf("failed to propose draft: %w", err)
	}
	o.logger.Info("[STAGE 5/5] draft note proposed",
		zap.String("title", title),
		zap.Int("content_length", len(content)),
		zap.Duration("duration", time.Since(stage5Start)))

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

	o.logger.Info("[PIPELINE COMPLETE] research finished",
		zap.String("query", query),
		zap.Int("sources_used", len(fetchResults)),
		zap.Int("summary_length", len(summary)),
		zap.Duration("total_duration", time.Since(pipelineStart)))

	// Store this session in memory so future similar queries can use it as context
	if o.mem != nil {
		_ = o.mem.Store(ctx, memory.Entry{
			Type:    memory.TypeConversation,
			Content: fmt.Sprintf("Query: %s\n\nSummary: %s", query, summary),
			Summary: query,
		})
	}

	return response, nil
}

// ResearchMulti runs the search+fetch pipeline once, then summarizes with every
// provided LLM in parallel. Returns one ModelResponse per LLM (skips failures).
func (o *Orchestrator) ResearchMulti(ctx context.Context, query string, maxSources int, llms []NamedLLM) ([]models.ModelResponse, []tools.FetchResult, error) {
	if maxSources <= 0 {
		maxSources = 3
	}

	// Step 1: generate search query with primary LLM
	searchQuery, err := o.llm.GenerateSearchQuery(ctx, query)
	if err != nil {
		searchQuery = query // fallback
	}

	// Step 2: search
	searchResults, err := o.search.Search(ctx, searchQuery, maxSources)
	if err != nil {
		return nil, nil, fmt.Errorf("search failed: %w", err)
	}

	// Step 3: fetch pages
	var fetchResults []tools.FetchResult
	for i, r := range searchResults {
		if i >= maxSources {
			break
		}
		fr, err := o.fetch.Fetch(ctx, r.URL)
		if err != nil {
			continue
		}
		fetchResults = append(fetchResults, *fr)
	}
	if len(fetchResults) == 0 {
		return nil, nil, fmt.Errorf("no content could be fetched")
	}

	// Step 4: summarize with all LLMs in parallel
	var mu sync.Mutex
	var wg sync.WaitGroup
	responses := make([]models.ModelResponse, 0, len(llms))

	for _, named := range llms {
		named := named // capture
		wg.Add(1)
		go func() {
			defer wg.Done()
			summary, err := named.Tool.Summarize(ctx, query, fetchResults)
			if err != nil {
				o.logger.Warn("LLM summarize failed", zap.String("provider", named.Provider), zap.Error(err))
				return
			}
			mu.Lock()
			responses = append(responses, models.ModelResponse{
				Provider: named.Provider,
				Model:    named.Model,
				Text:     summary,
			})
			mu.Unlock()
		}()
	}
	wg.Wait()

	return responses, fetchResults, nil
}

// ApplyCorrection asks the LLM to update an existing answer based on a spoken correction.
func (o *Orchestrator) ApplyCorrection(ctx context.Context, currentAnswer, correction string) (string, error) {
	fetchResults := []tools.FetchResult{{
		URL:     "",
		Title:   "correction",
		Content: "Current answer:\n" + currentAnswer + "\n\nUser correction:\n" + correction,
	}}
	updated, err := o.llm.Summarize(ctx,
		"Rewrite the answer incorporating this correction: "+correction,
		fetchResults)
	if err != nil {
		return "", err
	}
	return updated, nil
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
