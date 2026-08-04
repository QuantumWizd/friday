package agent

import (
	"fmt"
	"sync"
	"time"
)

// Memory stores context and results from task execution
type Memory struct {
	// Task contexts indexed by task ID
	contexts map[string]*TaskContext

	// Conversation history
	conversations map[string][]*ConversationMessage

	mu sync.RWMutex
}

// TaskContext stores context information for a task
type TaskContext struct {
	TaskID        string
	Query         string
	Plan          *Plan
	StepResults   map[string]*ActionResult
	Errors        []ErrorRecord
	Metadata      map[string]interface{}
	CreatedAt     time.Time
	LastUpdatedAt time.Time
}

// ConversationMessage represents a message in the conversation history
type ConversationMessage struct {
	Role      string // "user", "assistant", "system"
	Content   string
	Timestamp time.Time
}

// ErrorRecord stores error information
type ErrorRecord struct {
	StepID    string
	Error     string
	Timestamp time.Time
}

// NewMemory creates a new memory instance
func NewMemory() *Memory {
	return &Memory{
		contexts:      make(map[string]*TaskContext),
		conversations: make(map[string][]*ConversationMessage),
	}
}

// GetContext retrieves the context for a task
func (m *Memory) GetContext(taskID string) string {
	m.mu.RLock()
	ctx, ok := m.contexts[taskID]
	m.mu.RUnlock()

	if !ok {
		return ""
	}

	// Format context as string for inclusion in prompts
	var contextStr string

	if ctx.Plan != nil {
		contextStr += fmt.Sprintf("Plan Analysis: %s\nApproach: %s\n\n", ctx.Plan.Analysis, ctx.Plan.Approach)
	}

	// Include previous results
	if len(ctx.StepResults) > 0 {
		contextStr += "Previous Results:\n"
		for stepID, result := range ctx.StepResults {
			if result.Success {
				contextStr += fmt.Sprintf("  %s: SUCCESS - %s\n", stepID, result.Output)
			} else {
				contextStr += fmt.Sprintf("  %s: FAILED - %s\n", stepID, result.Error)
			}
		}
		contextStr += "\n"
	}

	// Include recent errors
	if len(ctx.Errors) > 0 {
		contextStr += "Recent Errors:\n"
		for _, errRec := range ctx.Errors {
			contextStr += fmt.Sprintf("  %s: %s\n", errRec.StepID, errRec.Error)
		}
	}

	return contextStr
}

// StorePlan stores the plan for a task
func (m *Memory) StorePlan(taskID string, plan *Plan) {
	m.mu.Lock()
	defer m.mu.Unlock()

	ctx, ok := m.contexts[taskID]
	if !ok {
		ctx = &TaskContext{
			TaskID:      taskID,
			StepResults: make(map[string]*ActionResult),
			Metadata:    make(map[string]interface{}),
			CreatedAt:   time.Now(),
		}
		m.contexts[taskID] = ctx
	}

	ctx.Plan = plan
	ctx.LastUpdatedAt = time.Now()
}

// AddStepResult adds the result of a step execution
func (m *Memory) AddStepResult(stepID string, result *ActionResult) {
	// Extract task ID from step ID (format: task-xxx-step-n)
	taskID := ""
	// Simple extraction - in production, might use a more robust method
	for i := 0; i < len(stepID); i++ {
		if stepID[i:i+6] == "-step-" {
			taskID = stepID[:i]
			break
		}
	}

	if taskID == "" {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	ctx, ok := m.contexts[taskID]
	if !ok {
		return
	}

	ctx.StepResults[stepID] = result
	ctx.LastUpdatedAt = time.Now()
}

// AddError records an error that occurred during execution
func (m *Memory) AddError(taskID, stepID string, errMsg string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	ctx, ok := m.contexts[taskID]
	if !ok {
		ctx = &TaskContext{
			TaskID:      taskID,
			StepResults: make(map[string]*ActionResult),
			Metadata:    make(map[string]interface{}),
			CreatedAt:   time.Now(),
		}
		m.contexts[taskID] = ctx
	}

	ctx.Errors = append(ctx.Errors, ErrorRecord{
		StepID:    stepID,
		Error:     errMsg,
		Timestamp: time.Now(),
	})
	ctx.LastUpdatedAt = time.Now()
}

// GetResults returns formatted execution results for inclusion in prompts
func (m *Memory) GetResults(taskID string) string {
	m.mu.RLock()
	ctx, ok := m.contexts[taskID]
	m.mu.RUnlock()

	if !ok {
		return "No previous results"
	}

	if len(ctx.StepResults) == 0 {
		return "No previous results"
	}

	var resultStr string
	for stepID, result := range ctx.StepResults {
		if result.Success {
			resultStr += fmt.Sprintf("✓ %s:\n  %s\n\n", stepID, result.Output)
		} else {
			resultStr += fmt.Sprintf("✗ %s:\n  Error: %s\n\n", stepID, result.Error)
		}
	}

	return resultStr
}

// AddMessage adds a message to the conversation history
func (m *Memory) AddMessage(taskID, role, content string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.conversations[taskID]; !ok {
		m.conversations[taskID] = make([]*ConversationMessage, 0)
	}

	m.conversations[taskID] = append(m.conversations[taskID], &ConversationMessage{
		Role:      role,
		Content:   content,
		Timestamp: time.Now(),
	})
}

// GetConversation returns the conversation history for a task
func (m *Memory) GetConversation(taskID string) []*ConversationMessage {
	m.mu.RLock()
	defer m.mu.RUnlock()

	messages, ok := m.conversations[taskID]
	if !ok {
		return nil
	}

	// Return a copy to avoid race conditions
	result := make([]*ConversationMessage, len(messages))
	copy(result, messages)
	return result
}

// StoreResult stores the final result of a task
func (m *Memory) StoreResult(taskID string, result *TaskResult) {
	m.mu.Lock()
	defer m.mu.Unlock()

	ctx, ok := m.contexts[taskID]
	if !ok {
		return
	}

	ctx.Metadata["final_result"] = result
	ctx.LastUpdatedAt = time.Now()
}

// GetMetadata retrieves metadata for a task
func (m *Memory) GetMetadata(taskID, key string) interface{} {
	m.mu.RLock()
	defer m.mu.RUnlock()

	ctx, ok := m.contexts[taskID]
	if !ok {
		return nil
	}

	return ctx.Metadata[key]
}

// SetMetadata stores metadata for a task
func (m *Memory) SetMetadata(taskID, key string, value interface{}) {
	m.mu.Lock()
	defer m.mu.Unlock()

	ctx, ok := m.contexts[taskID]
	if !ok {
		ctx = &TaskContext{
			TaskID:      taskID,
			StepResults: make(map[string]*ActionResult),
			Metadata:    make(map[string]interface{}),
			CreatedAt:   time.Now(),
		}
		m.contexts[taskID] = ctx
	}

	ctx.Metadata[key] = value
	ctx.LastUpdatedAt = time.Now()
}

// Clear removes all memory of a completed task
func (m *Memory) Clear(taskID string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	delete(m.contexts, taskID)
	delete(m.conversations, taskID)
}

// GetAllContexts returns all stored contexts (for debugging)
func (m *Memory) GetAllContexts() map[string]*TaskContext {
	m.mu.RLock()
	defer m.mu.RUnlock()

	// Return a copy
	result := make(map[string]*TaskContext)
	for k, v := range m.contexts {
		result[k] = v
	}
	return result
}

// Size returns the number of tasks in memory
func (m *Memory) Size() int {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return len(m.contexts)
}

// Prune removes old task contexts (older than duration)
func (m *Memory) Prune(duration time.Duration) int {
	m.mu.Lock()
	defer m.mu.Unlock()

	cutoff := time.Now().Add(-duration)
	removed := 0

	for taskID, ctx := range m.contexts {
		if ctx.LastUpdatedAt.Before(cutoff) {
			delete(m.contexts, taskID)
			delete(m.conversations, taskID)
			removed++
		}
	}

	return removed
}
