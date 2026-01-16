package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/sashabaranov/go-openai"
	"github.com/raghulr/voice-research-assistant/internal/models"
	"github.com/raghulr/voice-research-assistant/internal/storage"
)

// OpenAILLM implements the LLMTool interface using OpenAI's API
// It also logs all interactions to the training_data table for future fine-tuning
type OpenAILLM struct {
	client         *openai.Client
	model          string
	storage        *storage.Storage
	enableLogging  bool
	requestIDFunc  func() string // Function to get current request ID from context
}

// NewOpenAILLM creates a new OpenAI LLM tool
func NewOpenAILLM(apiKey, model string, storage *storage.Storage, enableLogging bool) *OpenAILLM {
	return &OpenAILLM{
		client:        openai.NewClient(apiKey),
		model:         model,
		storage:       storage,
		enableLogging: enableLogging,
		requestIDFunc: func() string { return "" },
	}
}

// SetRequestIDFunc sets the function to retrieve the current request ID
func (l *OpenAILLM) SetRequestIDFunc(fn func() string) {
	l.requestIDFunc = fn
}

// GenerateSearchQuery converts a user query to an optimized search query
func (l *OpenAILLM) GenerateSearchQuery(ctx context.Context, userQuery string) (string, error) {
	systemPrompt := `You are a search query optimization expert. Convert conversational user queries into optimized search queries for web search engines.

Guidelines:
- Extract key terms and concepts
- Remove filler words and conversational elements
- Add relevant technical terms if applicable
- Keep it concise (3-8 words typically)
- Consider current year (2026) for time-sensitive queries
- Return ONLY the optimized search query, no explanations`

	resp, err := l.client.CreateChatCompletion(ctx, openai.ChatCompletionRequest{
		Model: l.model,
		Messages: []openai.ChatCompletionMessage{
			{
				Role:    openai.ChatMessageRoleSystem,
				Content: systemPrompt,
			},
			{
				Role:    openai.ChatMessageRoleUser,
				Content: userQuery,
			},
		},
		Temperature: 0.3, // Lower temperature for more consistent query generation
		MaxTokens:   100,
	})

	if err != nil {
		return "", fmt.Errorf("openai api error: %w", err)
	}

	if len(resp.Choices) == 0 {
		return "", fmt.Errorf("no response from openai")
	}

	searchQuery := resp.Choices[0].Message.Content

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

		// Log asynchronously to not block the request
		go func() {
			bgCtx := context.Background()
			if err := l.storage.StoreTrainingData(bgCtx, record); err != nil {
				// Log error but don't fail the request
				fmt.Printf("Failed to store training data: %v\n", err)
			}
		}()
	}

	return searchQuery, nil
}

// Summarize creates a summary from fetched web content
func (l *OpenAILLM) Summarize(ctx context.Context, query string, contents []FetchResult) (string, error) {
	if len(contents) == 0 {
		return "", fmt.Errorf("no content to summarize")
	}

	// Build the input for summarization
	contentText := fmt.Sprintf("User Query: %s\n\nWeb Content to Summarize:\n\n", query)
	sourceURLs := make([]string, 0, len(contents))
	sourceTitles := make([]string, 0, len(contents))
	totalLen := 0

	for i, content := range contents {
		contentText += fmt.Sprintf("=== Source %d: %s ===\nURL: %s\n%s\n\n",
			i+1, content.Title, content.URL, content.Content)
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

	resp, err := l.client.CreateChatCompletion(ctx, openai.ChatCompletionRequest{
		Model: l.model,
		Messages: []openai.ChatCompletionMessage{
			{
				Role:    openai.ChatMessageRoleSystem,
				Content: systemPrompt,
			},
			{
				Role:    openai.ChatMessageRoleUser,
				Content: contentText,
			},
		},
		Temperature: 0.5,
		MaxTokens:   1000,
	})

	if err != nil {
		return "", fmt.Errorf("openai api error: %w", err)
	}

	if len(resp.Choices) == 0 {
		return "", fmt.Errorf("no response from openai")
	}

	summary := resp.Choices[0].Message.Content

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
func (l *OpenAILLM) ProposeDraft(ctx context.Context, summary string, citations []SearchResult) (title, content string, err error) {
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

	resp, err := l.client.CreateChatCompletion(ctx, openai.ChatCompletionRequest{
		Model: l.model,
		Messages: []openai.ChatCompletionMessage{
			{
				Role:    openai.ChatMessageRoleSystem,
				Content: systemPrompt,
			},
			{
				Role:    openai.ChatMessageRoleUser,
				Content: input,
			},
		},
		Temperature: 0.7,
		MaxTokens:   1500,
	})

	if err != nil {
		return "", "", fmt.Errorf("openai api error: %w", err)
	}

	if len(resp.Choices) == 0 {
		return "", "", fmt.Errorf("no response from openai")
	}

	output := resp.Choices[0].Message.Content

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

// parseDraftOutput extracts title and content from the LLM output
func parseDraftOutput(output string) (title, content string) {
	// Simple parsing logic - look for TITLE: and CONTENT: markers
	lines := []rune(output)
	titleMarker := "TITLE:"
	contentMarker := "CONTENT:"

	titleStart := -1
	contentStart := -1

	// Find markers - use the longer marker length for the loop bound
	maxMarkerLen := len(titleMarker)
	if len(contentMarker) > maxMarkerLen {
		maxMarkerLen = len(contentMarker)
	}

	// Find markers
	for i := 0; i <= len(output)-maxMarkerLen; i++ {
		if i+len(titleMarker) <= len(output) && output[i:i+len(titleMarker)] == titleMarker {
			titleStart = i + len(titleMarker)
		}
		if i+len(contentMarker) <= len(output) && output[i:i+len(contentMarker)] == contentMarker {
			contentStart = i + len(contentMarker)
		}
	}

	if titleStart != -1 && contentStart != -1 {
		title = output[titleStart:contentStart-len(contentMarker)]
		content = output[contentStart:]
	} else {
		// Fallback: use first line as title, rest as content
		for i, r := range lines {
			if r == '\n' {
				title = string(lines[:i])
				if i+1 < len(lines) {
					content = string(lines[i+1:])
				}
				break
			}
		}
		if title == "" {
			title = "Research Note"
			content = output
		}
	}

	// Trim whitespace
	title = trimWhitespace(title)
	content = trimWhitespace(content)

	return title, content
}

func trimWhitespace(s string) string {
	start := 0
	end := len(s)

	for start < end && (s[start] == ' ' || s[start] == '\n' || s[start] == '\r' || s[start] == '\t') {
		start++
	}

	for end > start && (s[end-1] == ' ' || s[end-1] == '\n' || s[end-1] == '\r' || s[end-1] == '\t') {
		end--
	}

	return s[start:end]
}
