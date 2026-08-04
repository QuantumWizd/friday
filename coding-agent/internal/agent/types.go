package agent

import (
	"time"
)

// TaskStatus represents the status of a task
type TaskStatus string

const (
	TaskStatusPending   TaskStatus = "pending"
	TaskStatusPlanning  TaskStatus = "planning"
	TaskStatusExecuting TaskStatus = "executing"
	TaskStatusReviewing TaskStatus = "reviewing"
	TaskStatusCompleted TaskStatus = "completed"
	TaskStatusFailed    TaskStatus = "failed"
	TaskStatusCancelled TaskStatus = "cancelled"
)

// Task represents a high-level task for the agent
type Task struct {
	ID          string                 `json:"id"`
	Query       string                 `json:"query"`
	Status      TaskStatus             `json:"status"`
	Plan        *Plan                  `json:"plan,omitempty"`
	Steps       []*Step                `json:"steps,omitempty"`
	Result      *TaskResult            `json:"result,omitempty"`
	Context     map[string]interface{} `json:"context,omitempty"`
	CreatedAt   time.Time              `json:"created_at"`
	CompletedAt *time.Time             `json:"completed_at,omitempty"`
	Error       string                 `json:"error,omitempty"`
}

// Plan represents the agent's plan for completing a task
type Plan struct {
	Analysis    string   `json:"analysis"`
	Approach    string   `json:"approach"`
	Steps       []string `json:"steps"`
	FilesToRead []string `json:"files_to_read,omitempty"`
	FilesToEdit []string `json:"files_to_edit,omitempty"`
	TestPlan    string   `json:"test_plan,omitempty"`
}

// Step represents a single step in the execution plan
type Step struct {
	ID          string        `json:"id"`
	Description string        `json:"description"`
	Status      TaskStatus    `json:"status"`
	Action      *Action       `json:"action,omitempty"`
	Result      *ActionResult `json:"result,omitempty"`
	StartedAt   *time.Time    `json:"started_at,omitempty"`
	CompletedAt *time.Time    `json:"completed_at,omitempty"`
	Error       string        `json:"error,omitempty"`
}

// Action represents an action to be executed via MCP
type Action struct {
	Server    string                 `json:"server"`
	Tool      string                 `json:"tool"`
	Arguments map[string]interface{} `json:"arguments"`
}

// ActionResult represents the result of an action
type ActionResult struct {
	Success bool        `json:"success"`
	Output  string      `json:"output"`
	Error   string      `json:"error,omitempty"`
	Data    interface{} `json:"data,omitempty"`
}

// TaskResult represents the final result of a task
type TaskResult struct {
	Success      bool     `json:"success"`
	Summary      string   `json:"summary"`
	FilesChanged []string `json:"files_changed,omitempty"`
	PRCreated    *PRInfo  `json:"pr_created,omitempty"`
	TestsPassed  bool     `json:"tests_passed,omitempty"`
}

// PRInfo represents pull request information
type PRInfo struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
	Title  string `json:"title"`
	Branch string `json:"branch"`
}

// AgentConfig contains configuration for the agent
type AgentConfig struct {
	// LLM provider: "claude", "openai", or "llama" (default: "claude" when ClaudeAPIKey is set)
	LLMProvider string `json:"llm_provider"`

	// Claude settings
	ClaudeAPIKey string `json:"claude_api_key"`
	ClaudeModel  string `json:"claude_model"`

	// OpenAI / ChatGPT settings
	OpenAIAPIKey string `json:"openai_api_key"`
	OpenAIModel  string `json:"openai_model"`

	// Llama settings (local LM Studio / llama.cpp server)
	LlamaBaseURL string `json:"llama_base_url"`
	LlamaAPIKey  string `json:"llama_api_key"`
	LlamaModel   string `json:"llama_model"`

	// MCP servers
	MCPServers map[string]MCPServerConfig `json:"mcp_servers"`

	// Agent behavior
	MaxIterations     int  `json:"max_iterations"`
	AutoApproveTests  bool `json:"auto_approve_tests"`
	AutoApproveBuild  bool `json:"auto_approve_build"`
	AutoApproveLint   bool `json:"auto_approve_lint"`
	RequireApprovalPR bool `json:"require_approval_pr"`

	// Working directory
	WorkDir string `json:"work_dir"`

	// Repository info
	RepoOwner string `json:"repo_owner"`
	RepoName  string `json:"repo_name"`

	// Database path for persisting task history (default: ~/.friday/db)
	DBPath string `json:"db_path"`

	// PostgreSQL URL for persisting all agent data (tasks, fixes, MCP calls, LLM interactions)
	// e.g. postgres://user:pass@host:5432/db?sslmode=require
	DatabaseURL string `json:"database_url"`

	// Self-learning / RAG settings
	EnableRAG         bool   `json:"enable_rag"`
	RAGTopN           int    `json:"rag_top_n"`           // how many past tasks to inject (default 3)
	FineTuneThreshold int    `json:"fine_tune_threshold"` // emit suggestion after N successes (default 50)
	ModelVersion      string `json:"model_version"`       // label stamped on training records
}

// MCPServerConfig contains configuration for an MCP server
type MCPServerConfig struct {
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
	WorkDir string            `json:"work_dir"`
}

// Event represents an agent event for logging/callbacks
type Event struct {
	Type      EventType   `json:"type"`
	Timestamp time.Time   `json:"timestamp"`
	TaskID    string      `json:"task_id,omitempty"`
	StepID    string      `json:"step_id,omitempty"`
	Message   string      `json:"message"`
	Data      interface{} `json:"data,omitempty"`
}

// EventType represents the type of event
type EventType string

const (
	EventTaskStarted    EventType = "task_started"
	EventTaskCompleted  EventType = "task_completed"
	EventTaskFailed     EventType = "task_failed"
	EventPlanCreated    EventType = "plan_created"
	EventStepStarted    EventType = "step_started"
	EventStepCompleted  EventType = "step_completed"
	EventStepFailed     EventType = "step_failed"
	EventToolCalled     EventType = "tool_called"
	EventToolResult     EventType = "tool_result"
	EventThinking       EventType = "thinking"
	EventApprovalNeeded EventType = "approval_needed"
)

// EventHandler is called when events occur
type EventHandler func(event *Event)

// ApprovalRequest represents a request for user approval
type ApprovalRequest struct {
	ID          string  `json:"id"`
	Type        string  `json:"type"`
	Description string  `json:"description"`
	Action      *Action `json:"action,omitempty"`
}

// ApprovalResponse represents user response to an approval request
type ApprovalResponse struct {
	Approved bool   `json:"approved"`
	Message  string `json:"message,omitempty"`
}
