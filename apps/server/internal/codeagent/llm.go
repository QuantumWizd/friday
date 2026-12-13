package codeagent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Message is an OpenAI-style chat message, including tool calls.
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// LLM is a minimal OpenAI-compatible chat client with native tool calling
// (NVIDIA NIM / Groq), plus an optional fallback when the primary stalls.
type LLM struct {
	BaseURL        string
	APIKey         string
	Model          string
	HTTP           *http.Client
	TemplateKwargs map[string]any // e.g. {"enable_thinking": false} for Nemotron

	Fallback      *LLM
	FallbackAfter time.Duration

	mu               sync.Mutex
	skipPrimaryUntil time.Time
}

// primaryCooldown: once the primary stalls, go straight to the fallback for
// a while instead of paying FallbackAfter on every step of an agent run.
const primaryCooldown = 5 * time.Minute

func (l *LLM) Chat(ctx context.Context, msgs []Message, tools []map[string]any) (Message, error) {
	if l.Fallback == nil {
		return l.chatOnce(ctx, msgs, tools)
	}
	l.mu.Lock()
	skip := time.Now().Before(l.skipPrimaryUntil)
	l.mu.Unlock()
	if skip {
		return l.Fallback.chatOnce(ctx, msgs, tools)
	}

	pctx, cancel := context.WithTimeout(ctx, l.FallbackAfter)
	m, err := l.chatOnce(pctx, msgs, tools)
	cancel()
	if err == nil || ctx.Err() != nil {
		return m, err
	}
	l.mu.Lock()
	l.skipPrimaryUntil = time.Now().Add(primaryCooldown)
	l.mu.Unlock()
	log.Printf("codeagent: %s failed or took over %s — using %s for the next %s: %v", l.Model, l.FallbackAfter, l.Fallback.Model, primaryCooldown, err)
	return l.Fallback.chatOnce(ctx, msgs, tools)
}

func (l *LLM) chatOnce(ctx context.Context, msgs []Message, tools []map[string]any) (Message, error) {
	req := map[string]any{
		"model":       l.Model,
		"messages":    msgs,
		"tools":       tools,
		"temperature": 0.2,
		"max_tokens":  8192,
	}
	if l.TemplateKwargs != nil {
		req["chat_template_kwargs"] = l.TemplateKwargs
	}
	body, err := json.Marshal(req)
	if err != nil {
		return Message{}, err
	}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(l.BaseURL, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return Message{}, err
	}
	hreq.Header.Set("Content-Type", "application/json")
	hreq.Header.Set("Authorization", "Bearer "+l.APIKey)

	client := l.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(hreq)
	if err != nil {
		return Message{}, fmt.Errorf("llm request: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return Message{}, fmt.Errorf("llm read: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return Message{}, fmt.Errorf("llm status %d: %.300s", resp.StatusCode, data)
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content          string     `json:"content"`
				ReasoningContent string     `json:"reasoning_content"`
				ToolCalls        []ToolCall `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return Message{}, fmt.Errorf("llm decode: %w", err)
	}
	if len(out.Choices) == 0 {
		return Message{}, fmt.Errorf("llm returned no choices")
	}
	c := out.Choices[0].Message
	m := Message{Role: "assistant", Content: strings.TrimSpace(c.Content), ToolCalls: c.ToolCalls}
	for i := range m.ToolCalls {
		if m.ToolCalls[i].Type == "" {
			m.ToolCalls[i].Type = "function"
		}
		if m.ToolCalls[i].ID == "" {
			m.ToolCalls[i].ID = fmt.Sprintf("call_%d_%d", time.Now().UnixNano(), i)
		}
	}
	if m.Content == "" && len(m.ToolCalls) == 0 {
		m.Content = strings.TrimSpace(c.ReasoningContent)
	}
	return m, nil
}
