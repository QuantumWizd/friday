package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/raghulr/friday/coding-agent/internal/llm"
)

// Reviewer validates the results of execution and determines if the task is complete
type Reviewer struct {
	llm    llm.Client
	memory *Memory
}

// NewReviewer creates a new reviewer
func NewReviewer(llmClient llm.Client, memory *Memory) *Reviewer {
	return &Reviewer{
		llm:    llmClient,
		memory: memory,
	}
}

// Review analyzes the execution results and creates a final summary
func (r *Reviewer) Review(ctx context.Context, task *Task) (*TaskResult, error) {
	// Collect all results from steps
	stepResults := r.collectStepResults(task)

	// Prepare review prompt
	prompt := r.prepareReviewPrompt(task, stepResults)

	// Call LLM to review
	response, err := r.llm.Complete(ctx, &llm.CompletionRequest{
		Messages: []llm.Message{
			{
				Role:    "user",
				Content: prompt,
			},
		},
		Temperature: 0.3,
	})

	if err != nil {
		return nil, fmt.Errorf("failed to generate review: %w", err)
	}

	// Parse the review result
	result, err := r.parseReviewResponse(response.Content)
	if err != nil {
		return nil, fmt.Errorf("failed to parse review: %w", err)
	}

	// Extract metadata from steps
	result.FilesChanged = r.extractChangedFiles(task)

	// Store the result in memory
	r.memory.StoreResult(task.ID, result)

	return result, nil
}

// ValidateResults checks if the results meet the requirements
func (r *Reviewer) ValidateResults(ctx context.Context, task *Task) (bool, string, error) {
	// Check if all critical steps were successful
	if task.Steps != nil {
		failedSteps := 0
		for _, step := range task.Steps {
			if step.Status == TaskStatusFailed {
				failedSteps++
			}
		}

		if failedSteps > 0 {
			return false, fmt.Sprintf("%d steps failed", failedSteps), nil
		}
	}

	// Prepare validation prompt
	prompt := fmt.Sprintf(`Review the following task execution and validate the results:

Task: %s

Results:
%s

Check:
1. Were all steps completed successfully?
2. Did the implementation match the plan?
3. Are there any quality issues?
4. Should this be merged/deployed?

Respond with JSON:
{
  "valid": true/false,
  "reason": "explanation",
  "issues": ["issue1", "issue2"]
}`, task.Query, r.formatStepsForReview(task))

	response, err := r.llm.Complete(ctx, &llm.CompletionRequest{
		Messages: []llm.Message{
			{
				Role:    "user",
				Content: prompt,
			},
		},
		Temperature: 0.3,
	})

	if err != nil {
		return false, "", err
	}

	// Parse validation response
	var validation map[string]interface{}
	jsonStr := extractJSON(response.Content)
	if jsonStr == "" {
		return false, "could not parse validation", nil
	}

	if err := json.Unmarshal([]byte(jsonStr), &validation); err != nil {
		return false, "validation parsing failed", nil
	}

	valid, ok := validation["valid"].(bool)
	if !ok {
		valid = false
	}

	reason, ok := validation["reason"].(string)
	if !ok {
		reason = "Unknown reason"
	}

	return valid, reason, nil
}

// collectStepResults gathers results from all executed steps
func (r *Reviewer) collectStepResults(task *Task) []string {
	var results []string

	if task.Steps == nil {
		return results
	}

	for i, step := range task.Steps {
		resultStr := fmt.Sprintf("Step %d (%s):\n", i+1, step.Description)
		resultStr += fmt.Sprintf("  Status: %s\n", step.Status)

		if step.Result != nil {
			resultStr += fmt.Sprintf("  Success: %v\n", step.Result.Success)
			resultStr += fmt.Sprintf("  Output: %s\n", step.Result.Output)
		}

		if step.Error != "" {
			resultStr += fmt.Sprintf("  Error: %s\n", step.Error)
		}

		results = append(results, resultStr)
	}

	return results
}

// formatStepsForReview formats steps for display in review prompt
func (r *Reviewer) formatStepsForReview(task *Task) string {
	var sb strings.Builder

	if task.Steps == nil {
		return "No steps"
	}

	for i, step := range task.Steps {
		sb.WriteString(fmt.Sprintf("\nStep %d: %s\n", i+1, step.Description))
		sb.WriteString(fmt.Sprintf("Status: %s\n", step.Status))

		if step.Result != nil {
			sb.WriteString(fmt.Sprintf("Success: %v\n", step.Result.Success))
			if step.Result.Output != "" {
				// Truncate long outputs
				output := step.Result.Output
				if len(output) > 500 {
					output = output[:500] + "..."
				}
				sb.WriteString(fmt.Sprintf("Output: %s\n", output))
			}
		}

		if step.Error != "" {
			sb.WriteString(fmt.Sprintf("Error: %s\n", step.Error))
		}
	}

	return sb.String()
}

// prepareReviewPrompt creates the prompt for the review phase
func (r *Reviewer) prepareReviewPrompt(task *Task, stepResults []string) string {
	stepsStr := strings.Join(stepResults, "\n")

	prompt := fmt.Sprintf(`Review the task execution and create a summary.

Original Task: %s

Execution Results:
%s

Create a comprehensive review. Your response MUST be valid JSON with this exact structure:
{
  "success": true/false,
  "summary": "Brief summary of what was accomplished",
  "files_changed": ["file1.go", "file2.go"],
  "pr_created": {
    "number": 123,
    "url": "https://github.com/...",
    "title": "PR Title",
    "branch": "feature-branch"
  },
  "tests_passed": true/false
}

Note:
- success should be true if the task was completed as requested
- summarize the key accomplishments
- list any files that were modified
- if a PR was created, include its details
- indicate test status

Respond with ONLY the JSON object.`, task.Query, stepsStr)

	return prompt
}

// parseReviewResponse parses the LLM's review response
func (r *Reviewer) parseReviewResponse(content string) (*TaskResult, error) {
	// Clean the content - remove comments that LLMs sometimes add
	cleanedContent := stripJSONComments(content)

	// Try to parse as JSON directly
	var result TaskResult
	err := json.Unmarshal([]byte(cleanedContent), &result)
	if err == nil {
		return &result, nil
	}

	// Try to extract JSON from the content
	jsonStr := extractJSON(cleanedContent)
	if jsonStr == "" {
		// Fallback: try with original content
		jsonStr = extractJSON(content)
		if jsonStr == "" {
			// Last resort: create a basic result from the content
			return &TaskResult{
				Success: !strings.Contains(strings.ToLower(content), "fail"),
				Summary: extractSummaryFromText(content),
			}, nil
		}
	}

	// Clean extracted JSON as well
	jsonStr = stripJSONComments(jsonStr)

	err = json.Unmarshal([]byte(jsonStr), &result)
	if err != nil {
		// Last resort: create a basic result from the content
		return &TaskResult{
			Success: !strings.Contains(strings.ToLower(content), "fail"),
			Summary: extractSummaryFromText(content),
		}, nil
	}

	return &result, nil
}

// stripJSONComments removes // and /* */ style comments from JSON
func stripJSONComments(s string) string {
	var result strings.Builder
	inString := false
	escapeNext := false
	i := 0

	for i < len(s) {
		// Handle escape sequences in strings
		if escapeNext {
			result.WriteByte(s[i])
			escapeNext = false
			i++
			continue
		}

		if s[i] == '\\' && inString {
			result.WriteByte(s[i])
			escapeNext = true
			i++
			continue
		}

		// Toggle string state
		if s[i] == '"' {
			inString = !inString
			result.WriteByte(s[i])
			i++
			continue
		}

		// Handle comments outside of strings
		if !inString && i+1 < len(s) {
			// Single-line comment //
			if s[i] == '/' && s[i+1] == '/' {
				// Skip until end of line
				for i < len(s) && s[i] != '\n' {
					i++
				}
				continue
			}
			// Multi-line comment /* */
			if s[i] == '/' && s[i+1] == '*' {
				i += 2
				for i+1 < len(s) && !(s[i] == '*' && s[i+1] == '/') {
					i++
				}
				i += 2 // skip */
				continue
			}
		}

		result.WriteByte(s[i])
		i++
	}

	return result.String()
}

// extractSummaryFromText tries to extract a summary from non-JSON text
func extractSummaryFromText(content string) string {
	// Look for summary-like content
	lines := strings.Split(content, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if len(line) > 20 && len(line) < 500 {
			// Skip lines that look like code or JSON
			if !strings.HasPrefix(line, "{") && !strings.HasPrefix(line, "[") &&
				!strings.HasPrefix(line, "```") && !strings.Contains(line, "\":") {
				return line
			}
		}
	}
	return "Task execution completed"
}

// extractChangedFiles extracts the list of changed files from execution results
func (r *Reviewer) extractChangedFiles(task *Task) []string {
	changedFiles := make(map[string]bool)

	if task.Steps == nil {
		return nil
	}

	for _, step := range task.Steps {
		if step.Result == nil {
			continue
		}

		// Look for file operations in the output
		output := step.Result.Output
		if strings.Contains(output, "write_file") || strings.Contains(output, "created") {
			// Try to extract filenames from output
			// This is a simple heuristic - could be improved
			lines := strings.Split(output, "\n")
			for _, line := range lines {
				if strings.Contains(line, ".go") || strings.Contains(line, ".md") {
					// Extract filename-like patterns
					parts := strings.Fields(line)
					for _, part := range parts {
						if strings.HasSuffix(part, ".go") || strings.HasSuffix(part, ".md") {
							changedFiles[part] = true
						}
					}
				}
			}
		}
	}

	// Convert map to slice
	var files []string
	for file := range changedFiles {
		files = append(files, file)
	}

	return files
}

// ShouldRetry determines if execution should be retried based on review
func (r *Reviewer) ShouldRetry(task *Task) bool {
	// Check if there are failed steps that could be retried
	if task.Steps == nil {
		return false
	}

	for _, step := range task.Steps {
		if step.Status == TaskStatusFailed && step.Error != "" {
			// Only retry if it looks like a transient error
			if isRetryableError(step.Error) {
				return true
			}
		}
	}

	return false
}

// isRetryableError checks if an error is worth retrying
func isRetryableError(errMsg string) bool {
	retryablePatterns := []string{
		"timeout",
		"connection",
		"network",
		"temporary",
		"unavailable",
		"rate limit",
	}

	lowerErr := strings.ToLower(errMsg)
	for _, pattern := range retryablePatterns {
		if strings.Contains(lowerErr, pattern) {
			return true
		}
	}

	return false
}
