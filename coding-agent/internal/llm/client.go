package llm

import (
	"context"
	"fmt"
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
