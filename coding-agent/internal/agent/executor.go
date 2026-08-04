package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/raghulr/friday/coding-agent/pkg/mcp"
)

// Executor executes actions via MCP servers
type Executor struct {
	mcp    *mcp.MultiClient
	config *AgentConfig
}

// NewExecutor creates a new executor
func NewExecutor(mcpClient *mcp.MultiClient, config *AgentConfig) *Executor {
	return &Executor{
		mcp:    mcpClient,
		config: config,
	}
}

// Execute executes an action and returns the result
func (e *Executor) Execute(ctx context.Context, action *Action) (*ActionResult, error) {
	if action == nil {
		return &ActionResult{
			Success: false,
			Error:   "action is nil",
		}, nil
	}

	// Validate the action
	if action.Server == "" || action.Tool == "" {
		return &ActionResult{
			Success: false,
			Error:   "action must specify server and tool",
		}, nil
	}

	// Handle special tools
	if action.Server == "shell" {
		return e.executeShellAction(ctx, action)
	}

	// Execute the action via MCP
	result, err := e.mcp.CallToolOnServer(ctx, action.Server, action.Tool, action.Arguments)
	if err != nil {
		return &ActionResult{
			Success: false,
			Error:   err.Error(),
		}, nil
	}

	// Format the result
	return e.formatResult(result), nil
}

// executeShellAction handles shell-specific actions
func (e *Executor) executeShellAction(ctx context.Context, action *Action) (*ActionResult, error) {
	// For shell actions, we might want to apply additional checks
	// For now, just forward to MCP
	result, err := e.mcp.CallToolOnServer(ctx, action.Server, action.Tool, action.Arguments)
	if err != nil {
		return &ActionResult{
			Success: false,
			Error:   err.Error(),
		}, nil
	}

	return e.formatResult(result), nil
}

// formatResult converts an MCP CallToolResult to an ActionResult
func (e *Executor) formatResult(result *mcp.CallToolResult) *ActionResult {
	if result == nil {
		return &ActionResult{
			Success: false,
			Error:   "nil result from tool",
		}
	}

	// Extract text content
	var output string
	var data interface{}

	if len(result.Content) > 0 {
		// Try to extract text from the first content
		content := result.Content[0]
		if content.Type == "text" && content.Text != "" {
			output = content.Text
		}

		// Try to parse JSON data if available
		if content.Type == "text" && content.Text != "" {
			// Try to parse as JSON for structured data
			var jsonData interface{}
			if err := json.Unmarshal([]byte(content.Text), &jsonData); err == nil {
				data = jsonData
			}
		}
	}

	success := !result.IsError

	return &ActionResult{
		Success: success,
		Output:  output,
		Data:    data,
	}
}

// ValidateAction checks if an action is safe to execute
func (e *Executor) ValidateAction(action *Action) error {
	if action.Server == "" {
		return fmt.Errorf("action must specify a server")
	}

	if action.Tool == "" {
		return fmt.Errorf("action must specify a tool")
	}

	// Validate GitHub actions
	if action.Server == "github" {
		return e.validateGitHubAction(action)
	}

	// Validate filesystem actions
	if action.Server == "filesystem" {
		return e.validateFilesystemAction(action)
	}

	// Validate shell actions
	if action.Server == "shell" {
		return e.validateShellAction(action)
	}

	return fmt.Errorf("unknown server: %s", action.Server)
}

// validateGitHubAction validates GitHub-specific actions
func (e *Executor) validateGitHubAction(action *Action) error {
	// Block actions that modify the repository inappropriately
	switch action.Tool {
	case "delete_branch":
		// Only allow deleting feature branches, not main/master
		if branch, ok := action.Arguments["branch"].(string); ok {
			if strings.ToLower(branch) == "main" || strings.ToLower(branch) == "master" {
				return fmt.Errorf("cannot delete %s branch", branch)
			}
		}
	case "merge_pull_request":
		// Can be allowed but might need approval
		return nil
	}

	return nil
}

// validateFilesystemAction validates filesystem-specific actions
func (e *Executor) validateFilesystemAction(action *Action) error {
	// Block writing to sensitive files
	blockedPaths := []string{".git", ".env", ".ssh", "config"}

	switch action.Tool {
	case "write_file":
		if path, ok := action.Arguments["path"].(string); ok {
			for _, blocked := range blockedPaths {
				if strings.Contains(path, blocked) {
					return fmt.Errorf("cannot write to %s", path)
				}
			}
		}
	case "delete_file":
		if path, ok := action.Arguments["path"].(string); ok {
			for _, blocked := range blockedPaths {
				if strings.Contains(path, blocked) {
					return fmt.Errorf("cannot delete %s", path)
				}
			}
		}
	}

	return nil
}

// validateShellAction validates shell-specific actions
func (e *Executor) validateShellAction(action *Action) error {
	// Shell actions are already validated by the shell MCP server
	// But we can add additional checks here if needed
	return nil
}

// ExecuteSequence executes a sequence of actions and returns results
func (e *Executor) ExecuteSequence(ctx context.Context, actions []*Action) ([]*ActionResult, error) {
	results := make([]*ActionResult, len(actions))

	for i, action := range actions {
		result, err := e.Execute(ctx, action)
		if err != nil {
			return results, fmt.Errorf("failed to execute action %d: %w", i, err)
		}

		results[i] = result

		// If an action failed, might want to stop or continue based on config
		if !result.Success {
			// For now, continue with next action
			// In a more sophisticated system, we might re-plan
		}
	}

	return results, nil
}
