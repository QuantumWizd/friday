package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

// ClaudeClient implements Client for Anthropic Claude API
type ClaudeClient struct {
	apiKey     string
	model      string
	httpClient *http.Client
	baseURL    string
}

// ClaudeConfig contains configuration for ClaudeClient
type ClaudeConfig struct {
	APIKey  string
	Model   string
	Timeout time.Duration
	BaseURL string
}

// NewClaudeClient creates a new Claude client.
// If APIKey is empty it falls back to the ANTHROPIC_API_KEY environment variable.
func NewClaudeClient(config ClaudeConfig) *ClaudeClient {
	if config.APIKey == "" {
		config.APIKey = os.Getenv("ANTHROPIC_API_KEY")
	}
	if config.Model == "" {
		config.Model = "claude-sonnet-4-6"
	}
	if config.Timeout == 0 {
		config.Timeout = 5 * time.Minute
	}
	if config.BaseURL == "" {
		config.BaseURL = "https://api.anthropic.com"
	}

	return &ClaudeClient{
		apiKey:  config.APIKey,
		model:   config.Model,
		baseURL: config.BaseURL,
		httpClient: &http.Client{
			Timeout: config.Timeout,
		},
	}
}

// --- internal API types ---

type claudeContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type claudeAPIMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type claudeAPIRequest struct {
	Model       string             `json:"model"`
	MaxTokens   int                `json:"max_tokens"`
	Messages    []claudeAPIMessage `json:"messages"`
	System      string             `json:"system,omitempty"`
	Temperature float64            `json:"temperature,omitempty"`
}

type claudeAPIResponse struct {
	ID         string               `json:"id"`
	Type       string               `json:"type"`
	Role       string               `json:"role"`
	Content    []claudeContentBlock `json:"content"`
	Model      string               `json:"model"`
	StopReason string               `json:"stop_reason"`
}

type claudeAPIError struct {
	Type  string `json:"type"`
	Error struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

// Complete generates a completion via the Claude Messages API.
func (c *ClaudeClient) Complete(ctx context.Context, req *CompletionRequest) (*CompletionResponse, error) {
	// Separate system messages from the conversation
	var systemContent string
	var messages []claudeAPIMessage

	for _, msg := range req.Messages {
		if msg.Role == "system" {
			systemContent = msg.Content
		} else {
			messages = append(messages, claudeAPIMessage{
				Role:    msg.Role,
				Content: msg.Content,
			})
		}
	}

	// Ensure there's at least one message
	if len(messages) == 0 {
		return nil, fmt.Errorf("no user/assistant messages provided")
	}

	maxTokens := req.MaxTokens
	if maxTokens == 0 {
		maxTokens = 8096
	}

	apiReq := claudeAPIRequest{
		Model:       c.model,
		MaxTokens:   maxTokens,
		Messages:    messages,
		System:      systemContent,
		Temperature: req.Temperature,
	}

	body, err := json.Marshal(apiReq)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", c.baseURL+"/v1/messages", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", c.apiKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")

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
		var apiErr claudeAPIError
		if jsonErr := json.Unmarshal(respBody, &apiErr); jsonErr == nil && apiErr.Error.Message != "" {
			return nil, fmt.Errorf("claude API error (%d): %s", resp.StatusCode, apiErr.Error.Message)
		}
		return nil, fmt.Errorf("claude API returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var apiResp claudeAPIResponse
	if err := json.Unmarshal(respBody, &apiResp); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	// Concatenate all text blocks
	var content string
	for _, block := range apiResp.Content {
		if block.Type == "text" {
			content += block.Text
		}
	}

	return &CompletionResponse{
		Content: content,
		Done:    apiResp.StopReason == "end_turn",
	}, nil
}

// CompleteWithTools delegates to Complete (Claude follows tool instructions in the prompt).
func (c *ClaudeClient) CompleteWithTools(ctx context.Context, req *CompletionRequest) (*CompletionResponse, error) {
	return c.Complete(ctx, req)
}
