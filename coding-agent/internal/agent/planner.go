package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/raghulr/friday/coding-agent/internal/llm"
)

// Planner creates plans for tasks and determines next actions during execution
type Planner struct {
	llm    llm.Client
	memory *Memory
}

// NewPlanner creates a new planner
func NewPlanner(llmClient llm.Client, memory *Memory) *Planner {
	return &Planner{
		llm:    llmClient,
		memory: memory,
	}
}

// CreatePlan analyzes a task and creates a plan
func (p *Planner) CreatePlan(ctx context.Context, task *Task) (*Plan, error) {
	// Prepare the prompt for planning
	prompt := p.preparePlanningPrompt(task)

	// Call LLM to get the plan
	response, err := p.llm.Complete(ctx, &llm.CompletionRequest{
		Messages: []llm.Message{
			{
				Role:    "user",
				Content: prompt,
			},
		},
		Temperature: 0.3, // Lower temperature for more deterministic planning
	})

	if err != nil {
		return nil, fmt.Errorf("failed to generate plan: %w", err)
	}

	// Parse the plan from response
	plan, err := p.parsePlanResponse(response.Content)
	if err != nil {
		return nil, fmt.Errorf("failed to parse plan: %w", err)
	}

	// Store the plan in memory
	p.memory.StorePlan(task.ID, plan)

	return plan, nil
}

// GetNextAction determines the next action to take during execution
func (p *Planner) GetNextAction(ctx context.Context, task *Task) (*Action, int, error) {
	// Check if all steps are completed
	if task.Steps != nil {
		allDone := true
		nextPendingIdx := -1

		for i, step := range task.Steps {
			if step.Status == TaskStatusPending {
				if nextPendingIdx == -1 {
					nextPendingIdx = i
				}
				allDone = false
			} else if step.Status == TaskStatusFailed {
				allDone = false
			}
		}

		if allDone {
			return nil, -1, nil // All done
		}

		// If there's a pending step, decide what action to take for it
		if nextPendingIdx >= 0 {
			step := task.Steps[nextPendingIdx]
			action, err := p.determineAction(ctx, task, step, nextPendingIdx)
			if err != nil {
				return nil, nextPendingIdx, err
			}
			return action, nextPendingIdx, nil
		}
	}

	return nil, -1, nil
}

// HandleFailure handles a failed step and updates the plan if needed
func (p *Planner) HandleFailure(ctx context.Context, task *Task, step *Step, err error) {
	// Store the failure in memory
	p.memory.AddError(task.ID, step.ID, err.Error())

	// For now, just log it. In a more sophisticated system, we could re-plan
	fmt.Printf("Step %s failed: %v\n", step.ID, err)
}

// preparePlanningPrompt creates the prompt for the planning phase
func (p *Planner) preparePlanningPrompt(task *Task) string {
	contextStr := p.memory.GetContext(task.ID)

	prompt := fmt.Sprintf(`You are an AI coding assistant helping with development tasks.

Task: %s

Available tools:
- GitHub MCP Server: Tools for reading issues, code, creating PRs, managing branches
- Filesystem MCP Server: Tools for reading/writing files securely
- Shell MCP Server: Tools for running tests, builds, lints, and shell commands

Please analyze this task and create a detailed plan. Your response MUST be valid JSON with this exact structure:
{
  "analysis": "Your analysis of the task",
  "approach": "Your approach to solving this task",
  "steps": ["Step 1 description", "Step 2 description", ...],
  "files_to_read": ["file1.go", "file2.go", ...],
  "files_to_edit": ["file1.go", ...],
  "test_plan": "How to test the implementation"
}

Think step-by-step. Consider:
1. What files need to be read to understand the codebase?
2. What changes need to be made?
3. How should the implementation be tested?
4. Should a PR be created?

%s

Respond with ONLY the JSON object, no markdown formatting or extra text.`, task.Query, contextStr)

	return prompt
}

// parsePlanResponse parses the LLM's plan response
func (p *Planner) parsePlanResponse(content string) (*Plan, error) {
	// Try to parse as JSON directly
	var plan Plan
	err := json.Unmarshal([]byte(content), &plan)
	if err == nil {
		return &plan, nil
	}

	// Try to extract JSON from the content
	jsonStr := extractJSON(content)
	if jsonStr == "" {
		return nil, fmt.Errorf("could not extract JSON from response: %s", content)
	}

	err = json.Unmarshal([]byte(jsonStr), &plan)
	if err != nil {
		return nil, fmt.Errorf("failed to parse plan JSON: %w", err)
	}

	// Validate the plan
	if len(plan.Steps) == 0 {
		return nil, fmt.Errorf("plan must contain at least one step")
	}

	return &plan, nil
}

// determineAction determines the action to take for a given step
func (p *Planner) determineAction(ctx context.Context, task *Task, step *Step, stepIdx int) (*Action, error) {
	// Prepare prompt for action determination
	prompt := fmt.Sprintf(`Given the task and current step, determine what action should be taken.

Task: %s
Step %d: %s
Plan Analysis: %s

Previous results:
%s

Determine the next action. Your response MUST be valid JSON with this exact structure:
{
  "server": "github|filesystem|shell",
  "tool": "tool_name",
  "arguments": {
    "arg1": "value1",
    "arg2": "value2"
  }
}

Examples:
- To read a file: {"server": "filesystem", "tool": "read_file", "arguments": {"path": "main.go"}}
- To get an issue: {"server": "github", "tool": "get_issue", "arguments": {"issue_number": 123}}
- To run tests: {"server": "shell", "tool": "run_tests", "arguments": {"args": "-v"}}

Respond with ONLY the JSON object.`,
		task.Query, stepIdx+1, step.Description,
		task.Plan.Analysis,
		p.memory.GetResults(task.ID))

	response, err := p.llm.Complete(ctx, &llm.CompletionRequest{
		Messages: []llm.Message{
			{
				Role:    "user",
				Content: prompt,
			},
		},
		Temperature: 0.2, // Very low temperature for deterministic action selection
	})

	if err != nil {
		return nil, fmt.Errorf("failed to determine action: %w", err)
	}

	// Parse the action
	action, err := p.parseActionResponse(response.Content)
	if err != nil {
		return nil, fmt.Errorf("failed to parse action: %w", err)
	}

	return action, nil
}

// parseActionResponse parses the LLM's action response
func (p *Planner) parseActionResponse(content string) (*Action, error) {
	// Try to parse as JSON directly
	var action Action
	err := json.Unmarshal([]byte(content), &action)
	if err == nil {
		return &action, nil
	}

	// Try to extract JSON from the content
	jsonStr := extractJSON(content)
	if jsonStr == "" {
		return nil, fmt.Errorf("could not extract JSON from response: %s", content)
	}

	err = json.Unmarshal([]byte(jsonStr), &action)
	if err != nil {
		return nil, fmt.Errorf("failed to parse action JSON: %w", err)
	}

	// Validate the action
	if action.Server == "" || action.Tool == "" {
		return nil, fmt.Errorf("action must have server and tool specified")
	}

	return &action, nil
}

// extractJSON extracts JSON object from text that may contain other content
func extractJSON(text string) string {
	// Find the first { and last }
	start := strings.Index(text, "{")
	if start == -1 {
		return ""
	}

	// Find the matching closing brace
	braceCount := 0
	end := -1
	for i := start; i < len(text); i++ {
		if text[i] == '{' {
			braceCount++
		} else if text[i] == '}' {
			braceCount--
			if braceCount == 0 {
				end = i
				break
			}
		}
	}

	if end == -1 {
		return ""
	}

	return text[start : end+1]
}
