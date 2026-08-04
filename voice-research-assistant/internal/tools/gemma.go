package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/raghulr/voice-research-assistant/internal/models"
	"github.com/raghulr/voice-research-assistant/internal/storage"
)

// GemmaLLM implements the LLMTool interface using any OpenAI-compatible server
// running Gemma locally (llama.cpp server, LM Studio, etc.).
// Default base URL: http://localhost:8080/v1/ — set GEMMA_BASE_URL to override.
type GemmaLLM struct {
	baseURL       string
	apiKey        string
	model         string
	httpClient    *http.Client
	storage       *storage.Storage
	enableLogging bool
	requestIDFunc func() string
}

// NewGemmaLLM creates a GemmaLLM pointed at a local OpenAI-compatible server.
// baseURL example: "http://localhost:8080/v1/"
// apiKey can be empty for local servers that don't require auth.
func NewGemmaLLM(baseURL, apiKey, model string, store *storage.Storage, enableLogging bool) *GemmaLLM {
	baseURL = strings.TrimSuffix(baseURL, "/")
	return &GemmaLLM{
		baseURL: baseURL,
		apiKey:  apiKey,
		model:   model,
		httpClient: &http.Client{
			Timeout: 300 * time.Second,
		},
		storage:       store,
		enableLogging: enableLogging,
		requestIDFunc: func() string { return "" },
	}
}

func (l *GemmaLLM) SetRequestIDFunc(fn func() string) {
	l.requestIDFunc = fn
}

// gemmaMessage is an OpenAI-compatible chat message.
type gemmaMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// gemmaRequest is the OpenAI-compatible chat completion request body.
type gemmaRequest struct {
	Model       string         `json:"model"`
	Messages    []gemmaMessage `json:"messages"`
	Temperature float64        `json:"temperature"`
	MaxTokens   int            `json:"max_tokens"`
}

// gemmaResponseMessage captures both content and reasoning_content (thinking models).
type gemmaResponseMessage struct {
	Role             string `json:"role"`
	Content          string `json:"content"`
	ReasoningContent string `json:"reasoning_content"`
}

type gemmaChoice struct {
	Message      gemmaResponseMessage `json:"message"`
	FinishReason string               `json:"finish_reason"`
}

type gemmaResponse struct {
	Choices []gemmaChoice `json:"choices"`
}

// call makes a raw HTTP request to the OpenAI-compatible endpoint and returns the
// assistant text. For thinking models (e.g. gemma-4-e4b) the actual answer is in
// content; reasoning_content holds the chain-of-thought. We fall back to
// reasoning_content when content is empty.
func (l *GemmaLLM) call(ctx context.Context, system, user string, maxTokens int) (string, error) {
	messages := []gemmaMessage{
		{Role: "system", Content: system},
		{Role: "user", Content: user},
	}

	body, err := json.Marshal(gemmaRequest{
		Model:       l.model,
		Messages:    messages,
		Temperature: 0.5,
		MaxTokens:   maxTokens,
	})
	if err != nil {
		return "", fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", l.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if l.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+l.apiKey)
	}

	resp, err := l.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("gemma api error: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("gemma api returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var gr gemmaResponse
	if err := json.Unmarshal(respBody, &gr); err != nil {
		return "", fmt.Errorf("decode response: %w", err)
	}
	if len(gr.Choices) == 0 {
		return "", fmt.Errorf("no response from gemma")
	}

	text := strings.TrimSpace(gr.Choices[0].Message.Content)
	if text == "" {
		// Thinking model: answer is still being reasoned — fall back to reasoning_content
		text = strings.TrimSpace(gr.Choices[0].Message.ReasoningContent)
	}
	if text == "" {
		return "", fmt.Errorf("no response from gemma")
	}
	return text, nil
}

// ChatMessage is a single turn in a multi-turn conversation.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatComplete sends a full conversation history to Gemma and returns the
// assistant reply. This powers the hybrid ADK agentic loop.
func (l *GemmaLLM) ChatComplete(ctx context.Context, messages []ChatMessage) (string, error) {
	type apiMsg struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	type apiReq struct {
		Model       string   `json:"model"`
		Messages    []apiMsg `json:"messages"`
		Temperature float64  `json:"temperature"`
		MaxTokens   int      `json:"max_tokens"`
	}

	msgs := make([]apiMsg, len(messages))
	for i, m := range messages {
		msgs[i] = apiMsg{Role: m.Role, Content: m.Content}
	}

	body, err := json.Marshal(apiReq{
		Model:       l.model,
		Messages:    msgs,
		Temperature: 0.3,
		MaxTokens:   512,
	})
	if err != nil {
		return "", fmt.Errorf("marshal: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", l.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if l.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+l.apiKey)
	}

	resp, err := l.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("gemma api error: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("gemma api returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var gr gemmaResponse
	if err := json.Unmarshal(respBody, &gr); err != nil {
		return "", fmt.Errorf("decode response: %w", err)
	}
	if len(gr.Choices) == 0 {
		return "", fmt.Errorf("no response from gemma")
	}

	text := strings.TrimSpace(gr.Choices[0].Message.Content)
	if text == "" {
		text = strings.TrimSpace(gr.Choices[0].Message.ReasoningContent)
	}
	if text == "" {
		return "", fmt.Errorf("no response from gemma")
	}
	return text, nil
}

func (l *GemmaLLM) GenerateSearchQuery(ctx context.Context, userQuery string) (string, error) {
	systemPrompt := `You convert user questions into web search queries.

RULES:
1. Output ONLY the search query - nothing else
2. No explanations, no examples, no formatting
3. 3-8 words maximum

Now convert this query:`

	searchQuery, err := l.call(ctx, systemPrompt, userQuery, 2048)
	if err != nil {
		return "", err
	}

	// Take only the first line and strip quotes
	if idx := strings.Index(searchQuery, "\n"); idx != -1 {
		searchQuery = searchQuery[:idx]
	}
	searchQuery = strings.Trim(strings.TrimSpace(searchQuery), "\"'")

	if l.enableLogging && l.storage != nil {
		contextData := models.SearchQueryContext{UserQuery: userQuery, GeneratedQuery: searchQuery}
		contextJSON, _ := json.Marshal(contextData)
		l.logAsync(&models.TrainingDataRecord{
			ID: uuid.New(), CreatedAt: time.Now(),
			TaskType:  models.TrainingDataTypeSearchQuery,
			Input:     userQuery, Output: searchQuery,
			Context:   contextJSON, ModelUsed: l.model,
			RequestID: l.requestIDFunc(),
		})
	}

	return searchQuery, nil
}

func (l *GemmaLLM) Summarize(ctx context.Context, query string, contents []FetchResult) (string, error) {
	if len(contents) == 0 {
		return "", fmt.Errorf("no content to summarize")
	}

	contentText := fmt.Sprintf("User Query: %s\n\nWeb Content:\n\n", query)
	sourceURLs := make([]string, 0, len(contents))
	sourceTitles := make([]string, 0, len(contents))
	totalLen := 0

	for i, c := range contents {
		snippet := c.Content
		if len(snippet) > 3000 {
			snippet = snippet[:3000] + "..."
		}
		contentText += fmt.Sprintf("=== Source %d: %s ===\nURL: %s\n%s\n\n", i+1, c.Title, c.URL, snippet)
		sourceURLs = append(sourceURLs, c.URL)
		sourceTitles = append(sourceTitles, c.Title)
		totalLen += len(c.Content)
	}

	systemPrompt := `You are a research summarization expert. Create concise, accurate summaries.
- Answer the user's query directly
- Extract key facts and cite sources inline as [1], [2]
- 200-400 words`

	summary, err := l.call(ctx, systemPrompt, contentText, 16384)
	if err != nil {
		return "", err
	}

	if l.enableLogging && l.storage != nil {
		contextData := models.SummarizeContext{
			OriginalQuery: query, SourceURLs: sourceURLs,
			SourceTitles: sourceTitles, TotalContentLen: totalLen,
			Summary: summary, CitationCount: len(contents),
		}
		contextJSON, _ := json.Marshal(contextData)
		l.logAsync(&models.TrainingDataRecord{
			ID: uuid.New(), CreatedAt: time.Now(),
			TaskType:  models.TrainingDataTypeSummarize,
			Input:     contentText, Output: summary,
			Context:   contextJSON, ModelUsed: l.model,
			RequestID: l.requestIDFunc(),
		})
	}

	return summary, nil
}

func (l *GemmaLLM) ProposeDraft(ctx context.Context, summary string, citations []SearchResult) (title, content string, err error) {
	var citationBuf strings.Builder
	citationBuf.WriteString("\n\nCitations:\n")
	citationURLs := make([]string, 0, len(citations))
	citationTitles := make([]string, 0, len(citations))

	for i, c := range citations {
		fmt.Fprintf(&citationBuf, "[%d] %s - %s\n", i+1, c.Title, c.URL)
		citationURLs = append(citationURLs, c.URL)
		citationTitles = append(citationTitles, c.Title)
	}

	input := fmt.Sprintf("Summary:\n%s%s", summary, citationBuf.String())

	systemPrompt := `Create well-organized research notes.

Output format:
TITLE: [Your generated title here]

CONTENT:
[The summary content here]

## Sources
1. [Title] - URL
...`

	output, err := l.call(ctx, systemPrompt, input, 16384)
	if err != nil {
		return "", "", err
	}

	title, content = parseDraftOutput(output)

	if l.enableLogging && l.storage != nil {
		contextData := models.ProposeDraftContext{
			Summary: summary, CitationURLs: citationURLs,
			CitationTitles: citationTitles,
			ProposedTitle: title, ProposedContent: content,
		}
		contextJSON, _ := json.Marshal(contextData)
		l.logAsync(&models.TrainingDataRecord{
			ID: uuid.New(), CreatedAt: time.Now(),
			TaskType:  models.TrainingDataTypeProposeDraft,
			Input:     input, Output: output,
			Context:   contextJSON, ModelUsed: l.model,
			RequestID: l.requestIDFunc(),
		})
	}

	return title, content, nil
}

func (l *GemmaLLM) logAsync(record *models.TrainingDataRecord) {
	go func() {
		if err := l.storage.StoreTrainingData(context.Background(), record); err != nil {
			fmt.Printf("failed to store training data: %v\n", err)
		}
	}()
}
