package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// LlamaClient implements Client for any OpenAI-compatible local server running
// a Llama (or other thinking) model via LM Studio / llama.cpp.
// It handles the reasoning_content fallback that thinking models use when
// content is empty.
type LlamaClient struct {
	baseURL    string
	apiKey     string
	model      string
	httpClient *http.Client
}

// LlamaConfig holds configuration for LlamaClient.
type LlamaConfig struct {
	BaseURL string // e.g. "http://localhost:1234/v1"
	APIKey  string // e.g. "lm-studio" (can be any non-empty string)
	Model   string // e.g. "llama-3.2-3b-instruct" (must match the model id LM Studio reports at /v1/models)
	Timeout time.Duration
}

// NewLlamaClient creates a LlamaClient.
func NewLlamaClient(config LlamaConfig) *LlamaClient {
	if config.BaseURL == "" {
		config.BaseURL = "http://localhost:1234/v1"
	}
	if config.Timeout == 0 {
		config.Timeout = 10 * time.Minute
	}
	return &LlamaClient{
		baseURL: strings.TrimSuffix(config.BaseURL, "/"),
		apiKey:  config.APIKey,
		model:   config.Model,
		httpClient: &http.Client{
			Timeout: config.Timeout,
		},
	}
}

// llamaRawMessage captures both content and reasoning_content from thinking models.
type llamaRawMessage struct {
	Role             string `json:"role"`
	Content          string `json:"content"`
	ReasoningContent string `json:"reasoning_content"`
}

type llamaRawChoice struct {
	Message      llamaRawMessage `json:"message"`
	FinishReason string          `json:"finish_reason"`
}

type llamaRawResponse struct {
	Choices []llamaRawChoice `json:"choices"`
}

type llamaRawError struct {
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Complete sends a chat completion request and returns the assistant reply.
// For thinking models, falls back to reasoning_content when content is empty.
func (c *LlamaClient) Complete(ctx context.Context, req *CompletionRequest) (*CompletionResponse, error) {
	type msg struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	type apiReq struct {
		Model       string  `json:"model"`
		Messages    []msg   `json:"messages"`
		Temperature float64 `json:"temperature,omitempty"`
		MaxTokens   int     `json:"max_tokens,omitempty"`
	}

	msgs := make([]msg, len(req.Messages))
	for i, m := range req.Messages {
		msgs[i] = msg{Role: m.Role, Content: m.Content}
	}

	maxTokens := req.MaxTokens
	if maxTokens == 0 {
		maxTokens = 8192
	}

	body, err := json.Marshal(apiReq{
		Model:       c.model,
		Messages:    msgs,
		Temperature: req.Temperature,
		MaxTokens:   maxTokens,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	}

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		var apiErr llamaRawError
		if jsonErr := json.Unmarshal(respBody, &apiErr); jsonErr == nil && apiErr.Error.Message != "" {
			return nil, fmt.Errorf("llama API error (%d): %s", resp.StatusCode, apiErr.Error.Message)
		}
		return nil, fmt.Errorf("llama API returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var apiResp llamaRawResponse
	if err := json.Unmarshal(respBody, &apiResp); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}
	if len(apiResp.Choices) == 0 {
		return nil, fmt.Errorf("llama returned no choices")
	}

	content := strings.TrimSpace(apiResp.Choices[0].Message.Content)
	if content == "" {
		// Thinking model: fall back to reasoning_content
		content = strings.TrimSpace(apiResp.Choices[0].Message.ReasoningContent)
	}
	if content == "" {
		return nil, fmt.Errorf("llama returned empty response")
	}

	return &CompletionResponse{
		Content: content,
		Done:    apiResp.Choices[0].FinishReason == "stop",
	}, nil
}

// CompleteWithTools delegates to Complete.
func (c *LlamaClient) CompleteWithTools(ctx context.Context, req *CompletionRequest) (*CompletionResponse, error) {
	return c.Complete(ctx, req)
}
