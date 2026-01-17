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

// Message represents a chat message
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ToolCall represents a tool call from the LLM
type ToolCall struct {
	Name      string                 `json:"name"`
	Arguments map[string]interface{} `json:"arguments"`
}

// ToolDefinition defines a tool for the LLM
type ToolDefinition struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Parameters  map[string]interface{} `json:"parameters"`
}

// CompletionRequest represents a request to the LLM
type CompletionRequest struct {
	Messages    []Message        `json:"messages"`
	Tools       []ToolDefinition `json:"tools,omitempty"`
	Temperature float64          `json:"temperature,omitempty"`
	MaxTokens   int              `json:"max_tokens,omitempty"`
}

// CompletionResponse represents a response from the LLM
type CompletionResponse struct {
	Content   string     `json:"content"`
	ToolCalls []ToolCall `json:"tool_calls,omitempty"`
	Done      bool       `json:"done"`
}

// Client interface for LLM providers
type Client interface {
	// Complete generates a completion for the given messages
	Complete(ctx context.Context, req *CompletionRequest) (*CompletionResponse, error)
	// CompleteWithTools generates a completion that may include tool calls
	CompleteWithTools(ctx context.Context, req *CompletionRequest) (*CompletionResponse, error)
}

// OllamaClient implements Client for Ollama
type OllamaClient struct {
	baseURL    string
	model      string
	httpClient *http.Client
}

// OllamaConfig contains configuration for OllamaClient
type OllamaConfig struct {
	BaseURL string
	Model   string
	Timeout time.Duration
}

// NewOllamaClient creates a new Ollama client
func NewOllamaClient(config OllamaConfig) *OllamaClient {
	if config.BaseURL == "" {
		config.BaseURL = "http://localhost:11434"
	}
	if config.Model == "" {
		config.Model = "mistral:7b"
	}
	if config.Timeout == 0 {
		config.Timeout = 5 * time.Minute
	}

	return &OllamaClient{
		baseURL: config.BaseURL,
		model:   config.Model,
		httpClient: &http.Client{
			Timeout: config.Timeout,
		},
	}
}

// ollamaRequest represents the Ollama API request format
type ollamaRequest struct {
	Model    string          `json:"model"`
	Messages []ollamaMessage `json:"messages"`
	Stream   bool            `json:"stream"`
	Options  ollamaOptions   `json:"options,omitempty"`
}

type ollamaMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ollamaOptions struct {
	Temperature float64 `json:"temperature,omitempty"`
	NumPredict  int     `json:"num_predict,omitempty"`
}

// ollamaResponse represents the Ollama API response format
type ollamaResponse struct {
	Model     string        `json:"model"`
	CreatedAt string        `json:"created_at"`
	Message   ollamaMessage `json:"message"`
	Done      bool          `json:"done"`
}

// Complete generates a completion for the given messages
func (c *OllamaClient) Complete(ctx context.Context, req *CompletionRequest) (*CompletionResponse, error) {
	// Convert messages to Ollama format
	ollamaMessages := make([]ollamaMessage, len(req.Messages))
	for i, msg := range req.Messages {
		ollamaMessages[i] = ollamaMessage{
			Role:    msg.Role,
			Content: msg.Content,
		}
	}

	ollamaReq := ollamaRequest{
		Model:    c.model,
		Messages: ollamaMessages,
		Stream:   false,
		Options: ollamaOptions{
			Temperature: req.Temperature,
			NumPredict:  req.MaxTokens,
		},
	}

	body, err := json.Marshal(ollamaReq)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", c.baseURL+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("ollama returned status %d: %s", resp.StatusCode, string(body))
	}

	var ollamaResp ollamaResponse
	if err := json.NewDecoder(resp.Body).Decode(&ollamaResp); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	return &CompletionResponse{
		Content: ollamaResp.Message.Content,
		Done:    ollamaResp.Done,
	}, nil
}

// CompleteWithTools generates a completion that may include tool calls
// Since Ollama doesn't natively support tool calling, we simulate it with prompts
func (c *OllamaClient) CompleteWithTools(ctx context.Context, req *CompletionRequest) (*CompletionResponse, error) {
	// Build a system prompt that includes tool definitions
	toolsPrompt := buildToolsPrompt(req.Tools)

	// Prepend tools system message
	messages := make([]Message, 0, len(req.Messages)+1)
	messages = append(messages, Message{
		Role:    "system",
		Content: toolsPrompt,
	})
	messages = append(messages, req.Messages...)

	// Create modified request
	modifiedReq := &CompletionRequest{
		Messages:    messages,
		Temperature: req.Temperature,
		MaxTokens:   req.MaxTokens,
	}

	// Get completion
	resp, err := c.Complete(ctx, modifiedReq)
	if err != nil {
		return nil, err
	}

	// Parse tool calls from response
	toolCalls := parseToolCalls(resp.Content)
	if len(toolCalls) > 0 {
		resp.ToolCalls = toolCalls
	}

	return resp, nil
}

// buildToolsPrompt creates a system prompt describing available tools
func buildToolsPrompt(tools []ToolDefinition) string {
	if len(tools) == 0 {
		return ""
	}

	var sb strings.Builder
	sb.WriteString("You are an AI coding agent with access to the following tools:\n\n")

	for _, tool := range tools {
		sb.WriteString(fmt.Sprintf("## %s\n", tool.Name))
		sb.WriteString(fmt.Sprintf("%s\n", tool.Description))
		if tool.Parameters != nil {
			params, _ := json.MarshalIndent(tool.Parameters, "", "  ")
			sb.WriteString(fmt.Sprintf("Parameters: %s\n", string(params)))
		}
		sb.WriteString("\n")
	}

	sb.WriteString(`
To use a tool, respond with a JSON block in this exact format:
` + "```" + `tool
{
  "name": "tool_name",
  "arguments": {
    "arg1": "value1",
    "arg2": "value2"
  }
}
` + "```" + `

You can call multiple tools by including multiple JSON blocks.
After tool results are provided, continue your analysis and call more tools if needed.
When the task is complete, provide a final summary without any tool calls.
`)

	return sb.String()
}

// parseToolCalls extracts tool calls from LLM response
func parseToolCalls(content string) []ToolCall {
	var calls []ToolCall

	// Look for ```tool blocks
	parts := strings.Split(content, "```tool")
	for i := 1; i < len(parts); i++ {
		endIdx := strings.Index(parts[i], "```")
		if endIdx == -1 {
			continue
		}

		jsonStr := strings.TrimSpace(parts[i][:endIdx])

		var call ToolCall
		if err := json.Unmarshal([]byte(jsonStr), &call); err == nil && call.Name != "" {
			calls = append(calls, call)
		}
	}

	// Also try to find JSON blocks without the tool marker
	if len(calls) == 0 {
		parts = strings.Split(content, "```json")
		for i := 1; i < len(parts); i++ {
			endIdx := strings.Index(parts[i], "```")
			if endIdx == -1 {
				continue
			}

			jsonStr := strings.TrimSpace(parts[i][:endIdx])

			var call ToolCall
			if err := json.Unmarshal([]byte(jsonStr), &call); err == nil && call.Name != "" {
				calls = append(calls, call)
			}
		}
	}

	return calls
}

// Chat provides a simple interface for multi-turn conversations
type Chat struct {
	client   Client
	messages []Message
	tools    []ToolDefinition
}

// NewChat creates a new chat session
func NewChat(client Client) *Chat {
	return &Chat{
		client:   client,
		messages: make([]Message, 0),
	}
}

// SetTools sets the available tools for the chat
func (c *Chat) SetTools(tools []ToolDefinition) {
	c.tools = tools
}

// AddSystemMessage adds a system message
func (c *Chat) AddSystemMessage(content string) {
	c.messages = append(c.messages, Message{
		Role:    "system",
		Content: content,
	})
}

// AddUserMessage adds a user message
func (c *Chat) AddUserMessage(content string) {
	c.messages = append(c.messages, Message{
		Role:    "user",
		Content: content,
	})
}

// AddAssistantMessage adds an assistant message
func (c *Chat) AddAssistantMessage(content string) {
	c.messages = append(c.messages, Message{
		Role:    "assistant",
		Content: content,
	})
}

// AddToolResult adds a tool result message
func (c *Chat) AddToolResult(toolName string, result string) {
	c.messages = append(c.messages, Message{
		Role:    "user",
		Content: fmt.Sprintf("Tool '%s' returned:\n%s", toolName, result),
	})
}

// Complete generates the next response
func (c *Chat) Complete(ctx context.Context) (*CompletionResponse, error) {
	req := &CompletionRequest{
		Messages:    c.messages,
		Tools:       c.tools,
		Temperature: 0.7,
	}

	var resp *CompletionResponse
	var err error

	if len(c.tools) > 0 {
		resp, err = c.client.CompleteWithTools(ctx, req)
	} else {
		resp, err = c.client.Complete(ctx, req)
	}

	if err != nil {
		return nil, err
	}

	// Add assistant response to history
	c.AddAssistantMessage(resp.Content)

	return resp, nil
}

// GetMessages returns all messages in the chat
func (c *Chat) GetMessages() []Message {
	return c.messages
}

// Clear clears the chat history
func (c *Chat) Clear() {
	c.messages = make([]Message, 0)
}
