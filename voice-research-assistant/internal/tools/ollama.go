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

// OllamaLLM implements the LLMTool interface using Ollama (local LLM)
// It also logs all interactions to the training_data table for future fine-tuning
type OllamaLLM struct {
	baseURL       string
	model         string
	httpClient    *http.Client
	storage       *storage.Storage
	enableLogging bool
	requestIDFunc func() string
}

// OllamaRequest represents a request to Ollama API
type OllamaRequest struct {
	Model  string `json:"model"`
	Prompt string `json:"prompt"`
	Stream bool   `json:"stream"`
	System string `json:"system,omitempty"`
}

// OllamaResponse represents a response from Ollama API
type OllamaResponse struct {
	Model     string    `json:"model"`
	CreatedAt time.Time `json:"created_at"`
	Response  string    `json:"response"`
	Done      bool      `json:"done"`
}

// NewOllamaLLM creates a new Ollama LLM tool
func NewOllamaLLM(baseURL, model string, storage *storage.Storage, enableLogging bool) *OllamaLLM {
	return &OllamaLLM{
		baseURL: baseURL,
		model:   model,
		httpClient: &http.Client{
			Timeout: 300 * time.Second, // LLM calls can be slow, especially for summarization
		},
		storage:       storage,
		enableLogging: enableLogging,
		requestIDFunc: func() string { return "" },
	}
}

// SetRequestIDFunc sets the function to retrieve the current request ID
func (l *OllamaLLM) SetRequestIDFunc(fn func() string) {
	l.requestIDFunc = fn
}

// callOllama makes a request to the Ollama API
func (l *OllamaLLM) callOllama(ctx context.Context, system, prompt string) (string, error) {
	reqBody := OllamaRequest{
		Model:  l.model,
		Prompt: prompt,
		Stream: false,
		System: system,
	}

	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("failed to marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", l.baseURL+"/api/generate", bytes.NewBuffer(jsonData))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := l.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("ollama api error: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("ollama api returned status %d: %s", resp.StatusCode, string(body))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response: %w", err)
	}

	var ollamaResp OllamaResponse
	if err := json.Unmarshal(body, &ollamaResp); err != nil {
		return "", fmt.Errorf("failed to parse response: %w", err)
	}

	return ollamaResp.Response, nil
}

// GenerateSearchQuery converts a user query to an optimized search query
func (l *OllamaLLM) GenerateSearchQuery(ctx context.Context, userQuery string) (string, error) {
	systemPrompt := `You convert user questions into web search queries.

RULES:
1. Output ONLY the search query - nothing else
2. No explanations, no examples, no formatting
3. 3-8 words maximum
4. Do not add years unless the query is about current events

Example input: "what is a dictionary"
Example output: dictionary definition

Example input: "how do I make pasta"
Example output: how to cook pasta recipe

Now convert this query:`

	searchQuery, err := l.callOllama(ctx, systemPrompt, userQuery)
	if err != nil {
		return "", err
	}

	// Clean up the response - take only the first line
	searchQuery = trimWhitespace(searchQuery)
	if idx := strings.Index(searchQuery, "\n"); idx != -1 {
		searchQuery = searchQuery[:idx]
	}
	// Remove any quotes that might wrap the query
	searchQuery = strings.Trim(searchQuery, "\"'")

	// Log training data
	if l.enableLogging && l.storage != nil {
		contextData := models.SearchQueryContext{
			UserQuery:      userQuery,
			GeneratedQuery: searchQuery,
		}
		contextJSON, _ := json.Marshal(contextData)

		record := &models.TrainingDataRecord{
			ID:        uuid.New(),
			CreatedAt: time.Now(),
			TaskType:  models.TrainingDataTypeSearchQuery,
			Input:     userQuery,
			Output:    searchQuery,
			Context:   contextJSON,
			ModelUsed: l.model,
			RequestID: l.requestIDFunc(),
			Validated: false,
		}

		go func() {
			bgCtx := context.Background()
			if err := l.storage.StoreTrainingData(bgCtx, record); err != nil {
				fmt.Printf("Failed to store training data: %v\n", err)
			}
		}()
	}

	return searchQuery, nil
}

// Summarize creates a summary from fetched web content
func (l *OllamaLLM) Summarize(ctx context.Context, query string, contents []FetchResult) (string, error) {
	if len(contents) == 0 {
		return "", fmt.Errorf("no content to summarize")
	}

	// Build the input for summarization
	contentText := fmt.Sprintf("User Query: %s\n\nWeb Content to Summarize:\n\n", query)
	sourceURLs := make([]string, 0, len(contents))
	sourceTitles := make([]string, 0, len(contents))
	totalLen := 0

	for i, content := range contents {
		// Limit content length to avoid overwhelming the model
		contentSnippet := content.Content
		if len(contentSnippet) > 3000 {
			contentSnippet = contentSnippet[:3000] + "..."
		}

		contentText += fmt.Sprintf("=== Source %d: %s ===\nURL: %s\n%s\n\n",
			i+1, content.Title, content.URL, contentSnippet)
		sourceURLs = append(sourceURLs, content.URL)
		sourceTitles = append(sourceTitles, content.Title)
		totalLen += len(content.Content)
	}

	systemPrompt := `You are a research summarization expert. Create concise, accurate summaries of web content.

Guidelines:
- Focus on answering the user's query
- Extract key facts and insights
- Maintain accuracy and cite sources
- Be objective and balanced
- Include specific data points and examples when relevant
- Organize information logically
- Keep the summary comprehensive yet concise (200-400 words typically)
- IMPORTANT: Include inline citations like [1], [2] corresponding to source numbers`

	summary, err := l.callOllama(ctx, systemPrompt, contentText)
	if err != nil {
		return "", err
	}

	// Log training data
	if l.enableLogging && l.storage != nil {
		contextData := models.SummarizeContext{
			OriginalQuery:   query,
			SourceURLs:      sourceURLs,
			SourceTitles:    sourceTitles,
			TotalContentLen: totalLen,
			Summary:         summary,
			CitationCount:   len(contents),
		}
		contextJSON, _ := json.Marshal(contextData)

		record := &models.TrainingDataRecord{
			ID:        uuid.New(),
			CreatedAt: time.Now(),
			TaskType:  models.TrainingDataTypeSummarize,
			Input:     contentText,
			Output:    summary,
			Context:   contextJSON,
			ModelUsed: l.model,
			RequestID: l.requestIDFunc(),
			Validated: false,
		}

		go func() {
			bgCtx := context.Background()
			if err := l.storage.StoreTrainingData(bgCtx, record); err != nil {
				fmt.Printf("Failed to store training data: %v\n", err)
			}
		}()
	}

	return summary, nil
}

// ProposeDraft creates a structured note draft from a summary
func (l *OllamaLLM) ProposeDraft(ctx context.Context, summary string, citations []SearchResult) (title, content string, err error) {
	citationText := "\n\nCitations:\n"
	citationURLs := make([]string, 0, len(citations))
	citationTitles := make([]string, 0, len(citations))

	for i, citation := range citations {
		citationText += fmt.Sprintf("[%d] %s - %s\n", i+1, citation.Title, citation.URL)
		citationURLs = append(citationURLs, citation.URL)
		citationTitles = append(citationTitles, citation.Title)
	}

	input := fmt.Sprintf("Summary:\n%s%s", summary, citationText)

	systemPrompt := `You are a note structuring expert. Create well-organized research notes from summaries and citations.

Guidelines:
- Generate a clear, descriptive title (5-10 words)
- Structure the content with proper formatting
- Include all citations at the end in a "Sources" section
- Use markdown formatting for better readability
- Keep the title concise and informative
- The content should be the summary plus a properly formatted sources section

Output format:
TITLE: [Your generated title here]

CONTENT:
[The summary content here]

## Sources
1. [Citation 1 title] - URL
2. [Citation 2 title] - URL
...`

	output, err := l.callOllama(ctx, systemPrompt, input)
	if err != nil {
		return "", "", err
	}

	// Parse the output to extract title and content
	title, content = parseDraftOutput(output)

	// Log training data
	if l.enableLogging && l.storage != nil {
		contextData := models.ProposeDraftContext{
			Summary:         summary,
			CitationURLs:    citationURLs,
			CitationTitles:  citationTitles,
			ProposedTitle:   title,
			ProposedContent: content,
		}
		contextJSON, _ := json.Marshal(contextData)

		record := &models.TrainingDataRecord{
			ID:        uuid.New(),
			CreatedAt: time.Now(),
			TaskType:  models.TrainingDataTypeProposeDraft,
			Input:     input,
			Output:    output,
			Context:   contextJSON,
			ModelUsed: l.model,
			RequestID: l.requestIDFunc(),
			Validated: false,
		}

		go func() {
			bgCtx := context.Background()
			if err := l.storage.StoreTrainingData(bgCtx, record); err != nil {
				fmt.Printf("Failed to store training data: %v\n", err)
			}
		}()
	}

	return title, content, nil
}
