package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"

	"github.com/raghulr/friday/coding-agent/internal/learning"
	"github.com/raghulr/friday/coding-agent/internal/llm"
)

// Planner creates plans for tasks and determines next actions during execution
type Planner struct {
	llm        llm.Client
	memory     *Memory
	retriever  *learning.Retriever // nil when RAG is disabled
	workDir    string              // base directory for cloning repos
	baseBranch string              // branch to target PRs against (detected from current git HEAD)
}

// currentGitBranch returns the branch that HEAD points to in dir, falling back to "main".
func currentGitBranch(dir string) string {
	cmd := exec.Command("git", "-C", dir, "rev-parse", "--abbrev-ref", "HEAD")
	out, err := cmd.Output()
	if err != nil || strings.TrimSpace(string(out)) == "" {
		return "main"
	}
	return strings.TrimSpace(string(out))
}

// NewPlanner creates a new planner. retriever may be nil to disable RAG.
func NewPlanner(llmClient llm.Client, memory *Memory, config *AgentConfig, retriever *learning.Retriever) *Planner {
	workDir := config.WorkDir
	baseBranch := currentGitBranch(workDir)
	return &Planner{
		llm:        llmClient,
		memory:     memory,
		retriever:  retriever,
		workDir:    workDir,
		baseBranch: baseBranch,
	}
}

// CreatePlan analyzes a task and creates a plan
func (p *Planner) CreatePlan(ctx context.Context, task *Task) (*Plan, error) {
	// Fetch similar past tasks and prepend them as few-shot context
	var fewShot string
	if p.retriever != nil {
		if similar, err := p.retriever.FindSimilar(ctx, task.Query); err == nil && len(similar) > 0 {
			var sb strings.Builder
			sb.WriteString("\nSIMILAR PAST TASKS (use as reference patterns, not exact templates):\n")
			for _, s := range similar {
				sb.WriteString("---\nTask: ")
				sb.WriteString(s.Query)
				sb.WriteString("\nApproach: ")
				sb.WriteString(s.PlanSummary)
				sb.WriteString("\n")
			}
			sb.WriteString("---\n")
			fewShot = sb.String()
		}
	}

	// Prepare the prompt for planning
	prompt := fewShot + p.preparePlanningPrompt(task)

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

	cloneBase := p.workDir
	if cloneBase == "" {
		cloneBase = "/Users/raghulr/Documents/Friday"
	}

	// Extract repo name from query for the clone path hint
	// e.g. "QuantumWizd/confido-server" → "confido-server"
	repoHint := "repo"
	if idx := strings.LastIndex(task.Query, "/"); idx >= 0 {
		end := idx + 1
		for end < len(task.Query) && (task.Query[end] == '-' || task.Query[end] == '_' ||
			(task.Query[end] >= 'a' && task.Query[end] <= 'z') ||
			(task.Query[end] >= 'A' && task.Query[end] <= 'Z') ||
			(task.Query[end] >= '0' && task.Query[end] <= '9')) {
			end++
		}
		if end > idx+1 {
			repoHint = task.Query[idx+1 : end]
		}
	}
	localRepoPath := cloneBase + "/" + repoHint

	prompt := fmt.Sprintf(`You are an AI coding assistant. Create a COMPLETE step-by-step plan to fix a GitHub issue and open a PR.

TASK: %s

KEY PATHS (use these exactly):
- Clone the repo to: %s
- Branch name: fix/issue-<N>   (replace <N> with the actual issue number)

YOU MUST PRODUCE EXACTLY THESE 10 STEPS (fill in the blanks):
1. Use github server get_issue to fetch the issue body and understand what needs fixing
2. Use shell server git to clone the repo: clone https://github.com/<owner>/<repo>.git %s
3. Use shell server git to create the fix branch: -C %s checkout -b fix/issue-<N>
4. Use filesystem server list_directory to explore the repo structure at %s
5. Use filesystem server read_file to read the relevant source file(s) that need changing
6. Use filesystem server write_file to apply the code fix
7. Use shell server run_tests to verify the fix does not break anything
8. Use shell server git to stage changes: -C %s add .
9. Use shell server git to commit: -C %s commit -m "fix: <description> (closes #<N>)"
10. Use shell server git to push and then use github server create_pull_request with base branch "%s"

AVAILABLE SERVERS: "shell", "filesystem", "github"
IMPORTANT: Use exactly these server names — not "SHELL_SERVER", not "GithubServer".

RESPOND WITH ONLY THIS JSON — no markdown, no code fences, no explanation:
{
  "analysis": "brief description of what the issue asks for",
  "approach": "brief description of how to fix it",
  "steps": [
    "Fetch issue #<N> from <owner>/<repo> using github get_issue",
    "Clone repo to %s using shell git",
    "Create branch fix/issue-<N> inside %s using shell git",
    "List directory %s using filesystem to understand the structure",
    "Read the relevant source file(s) using filesystem read_file",
    "Apply the fix using filesystem write_file",
    "Run tests using shell run_tests",
    "Stage all changes: git add . inside %s",
    "Commit: git commit -m 'fix: description' inside %s",
    "Push branch and open PR on <owner>/<repo> targeting base branch %s"
  ],
  "files_to_read": [],
  "files_to_edit": [],
  "test_plan": "run tests and verify fix"
}

CONTEXT:
%s`,
		task.Query,
		localRepoPath, localRepoPath,
		localRepoPath, localRepoPath, localRepoPath,
		localRepoPath, localRepoPath,
		p.baseBranch,
		localRepoPath, localRepoPath, localRepoPath, localRepoPath,
		p.baseBranch,
		contextStr)

	return prompt
}

// parsePlanResponse parses the LLM's plan response
func (p *Planner) parsePlanResponse(content string) (*Plan, error) {
	// Clean content - remove comments and strip whitespace
	cleanedContent := stripJSONComments(strings.TrimSpace(content))

	// Remove common prefixes from LLM output
	prefixes := []string{"Here's", "Here is", "Certainly", "Sure", "Let me", "I'll", "Based on", ".", "```json", "```"}
	for _, prefix := range prefixes {
		if strings.HasPrefix(strings.ToLower(cleanedContent), strings.ToLower(prefix)) {
			// Find the first { after the prefix
			idx := strings.Index(cleanedContent, "{")
			if idx != -1 {
				cleanedContent = cleanedContent[idx:]
				break
			}
		}
	}

	// Try to parse as JSON directly
	var plan Plan
	err := json.Unmarshal([]byte(cleanedContent), &plan)
	if err == nil && len(plan.Steps) > 0 {
		return &plan, nil
	}

	// Try to extract JSON from the content
	jsonStr := extractJSON(cleanedContent)
	if jsonStr == "" {
		// Try with original content
		jsonStr = extractJSON(content)
		if jsonStr == "" {
			return nil, fmt.Errorf("could not extract JSON from response: %s", content)
		}
	}

	// Clean extracted JSON - remove comments and sanitize
	jsonStr = stripJSONComments(jsonStr)
	jsonStr = sanitizeJSONArray(jsonStr)

	err = json.Unmarshal([]byte(jsonStr), &plan)
	if err != nil {
		// Last resort: extract steps from plain text
		steps := extractStepsFromText(content)
		if len(steps) > 0 {
			return &Plan{
				Analysis: "Extracted from response",
				Approach: "Auto-extracted plan",
				Steps:    steps,
			}, nil
		}
		return nil, fmt.Errorf("failed to parse plan JSON: %w", err)
	}

	// Validate the plan
	if len(plan.Steps) == 0 {
		return nil, fmt.Errorf("plan must contain at least one step")
	}

	return &plan, nil
}

// extractStepsFromText extracts numbered/bulleted steps from plain text as a fallback
func extractStepsFromText(content string) []string {
	var steps []string
	lines := strings.Split(content, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if len(line) < 5 {
			continue
		}
		// Match numbered steps: "1." "1)" "Step 1:" or bullet "- " "* "
		if len(line) > 2 && (line[1] == '.' || line[1] == ')') && line[0] >= '1' && line[0] <= '9' {
			steps = append(steps, strings.TrimSpace(line[2:]))
		} else if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") {
			steps = append(steps, strings.TrimSpace(line[2:]))
		} else if strings.HasPrefix(strings.ToLower(line), "step ") && strings.Contains(line, ":") {
			idx := strings.Index(line, ":")
			steps = append(steps, strings.TrimSpace(line[idx+1:]))
		}
	}
	return steps
}

// sanitizeJSONArray removes problematic patterns from JSON arrays like "<more>" or "..."
// and fixes trailing comma issues
func sanitizeJSONArray(s string) string {
	// Remove patterns like <anything> that are outside of quoted strings
	var result strings.Builder
	inString := false
	escapeNext := false
	lastWrittenNonSpace := byte(0)
	i := 0

	for i < len(s) {
		if escapeNext {
			result.WriteByte(s[i])
			escapeNext = false
			lastWrittenNonSpace = s[i]
			i++
			continue
		}

		if s[i] == '\\' && inString {
			result.WriteByte(s[i])
			escapeNext = true
			i++
			continue
		}

		if s[i] == '"' {
			wasInString := inString
			inString = !inString
			result.WriteByte(s[i])
			if wasInString {
				// Closing quote
				lastWrittenNonSpace = '"'
			}
			i++
			continue
		}

		// Skip <...> patterns outside strings (common LLM artifacts)
		if !inString && s[i] == '<' {
			// Find closing > (skip safely without re-entering string tracking)
			j := i + 1
			for j < len(s) && s[j] != '>' {
				j++
			}
			if j < len(s) {
				// If prev non-space was closing quote and next non-space is opening quote,
				// inject a comma so we don't get adjacent string literals
				nextNonSpace := j + 1
				for nextNonSpace < len(s) && (s[nextNonSpace] == ' ' || s[nextNonSpace] == '\t' || s[nextNonSpace] == '\n') {
					nextNonSpace++
				}
				if lastWrittenNonSpace == '"' && nextNonSpace < len(s) && s[nextNonSpace] == '"' {
					result.WriteByte(',')
				}
				i = j + 1
				continue
			}
		}

		// Remove "..." placeholders outside strings
		if !inString && i+2 < len(s) && s[i] == '.' && s[i+1] == '.' && s[i+2] == '.' {
			i += 3
			// Skip any trailing whitespace and comma
			for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == ',') {
				i++
			}
			continue
		}

		result.WriteByte(s[i])
		if s[i] != ' ' && s[i] != '\t' && s[i] != '\n' && s[i] != '\r' {
			lastWrittenNonSpace = s[i]
		}
		i++
	}

	// Fix trailing commas before } or ]
	cleaned := result.String()
	cleaned = fixTrailingCommas(cleaned)
	// Fix any remaining adjacent string literals (e.g. "a""b" → "a","b")
	cleaned = fixMissingCommas(cleaned)

	return cleaned
}

// fixMissingCommas adds missing commas between adjacent JSON string literals.
// This handles cases where removing LLM artifacts leaves "str1""str2" without a comma.
func fixMissingCommas(s string) string {
	// Replace patterns: closing quote + optional whitespace + opening quote → add comma between
	// We only do this outside of strings, using a simple state machine
	var result strings.Builder
	inString := false
	escapeNext := false
	prevCloseQuotePos := -1 // position in result right after a closing quote

	for i := 0; i < len(s); i++ {
		if escapeNext {
			result.WriteByte(s[i])
			escapeNext = false
			continue
		}
		if s[i] == '\\' && inString {
			result.WriteByte(s[i])
			escapeNext = true
			continue
		}
		if s[i] == '"' {
			if inString {
				// Closing quote
				inString = false
				result.WriteByte(s[i])
				prevCloseQuotePos = result.Len()
			} else {
				// Opening quote - check if we need a comma
				if prevCloseQuotePos >= 0 {
					// Get what was written between the close quote and here
					between := result.String()[prevCloseQuotePos:]
					// If only whitespace between the two quotes (no comma, colon, bracket)
					hasSeparator := false
					for _, ch := range between {
						if ch == ',' || ch == ':' || ch == '{' || ch == '}' || ch == '[' || ch == ']' {
							hasSeparator = true
							break
						}
					}
					if !hasSeparator && strings.TrimSpace(between) == "" {
						result.WriteByte(',')
					}
				}
				inString = true
				prevCloseQuotePos = -1
				result.WriteByte(s[i])
			}
			continue
		}
		// Reset prevCloseQuotePos if we see a non-whitespace non-quote char
		if prevCloseQuotePos >= 0 && !inString {
			ch := s[i]
			if ch != ' ' && ch != '\t' && ch != '\n' && ch != '\r' {
				prevCloseQuotePos = -1
			}
		}
		result.WriteByte(s[i])
	}

	return result.String()
}

// fixTrailingCommas removes trailing commas before ] or } in JSON
func fixTrailingCommas(s string) string {
	var result strings.Builder
	inString := false
	escapeNext := false

	for i := 0; i < len(s); i++ {
		if escapeNext {
			result.WriteByte(s[i])
			escapeNext = false
			continue
		}

		if s[i] == '\\' && inString {
			result.WriteByte(s[i])
			escapeNext = true
			continue
		}

		if s[i] == '"' {
			inString = !inString
			result.WriteByte(s[i])
			continue
		}

		// Check for trailing comma
		if !inString && s[i] == ',' {
			// Look ahead for } or ] (skipping whitespace)
			j := i + 1
			for j < len(s) && (s[j] == ' ' || s[j] == '\t' || s[j] == '\n' || s[j] == '\r') {
				j++
			}
			if j < len(s) && (s[j] == '}' || s[j] == ']') {
				// Skip this trailing comma
				continue
			}
		}

		result.WriteByte(s[i])
	}

	return result.String()
}

// determineAction determines the action to take for a given step
func (p *Planner) determineAction(ctx context.Context, task *Task, step *Step, stepIdx int) (*Action, error) {
	cloneBase := p.workDir
	if cloneBase == "" {
		cloneBase = "/Users/raghulr/Documents/Friday"
	}

	prevResults := truncate(p.memory.GetResults(task.ID), 1200)

	// Prepare prompt for action determination
	prompt := fmt.Sprintf(`You are executing step %d of a coding task. Output the EXACT tool call JSON for this step.

=== ORIGINAL TASK ===
%s

=== CURRENT STEP ===
%s

=== PREVIOUS STEP OUTPUTS (use these to fill in real values — DO NOT use placeholders) ===
%s

=== AVAILABLE TOOLS ===

server "shell":
  tool "git"        → arguments: {"operation": "clone https://github.com/OWNER/REPO.git /abs/path"}
                                  {"operation": "-C /abs/path checkout -b fix/issue-N"}
                                  {"operation": "-C /abs/path add ."}
                                  {"operation": "-C /abs/path commit -m 'fix: description (closes #N)'"}
                                  {"operation": "-C /abs/path push origin fix/issue-N"}
  tool "run_tests"  → arguments: {}
  tool "run_command"→ arguments: {"command": "..."}

server "filesystem":
  tool "list_directory" → arguments: {"path": "/absolute/path"}
  tool "read_file"      → arguments: {"path": "/absolute/path/to/actual/file.ext"}
  tool "write_file"     → arguments: {"path": "/absolute/path/to/actual/file.ext", "content": "complete new file content here"}

server "github":
  tool "get_issue"           → arguments: {"repo": "owner/repo", "number": 1}
  tool "create_pull_request" → arguments: {"repo": "owner/repo", "title": "fix: ...", "head": "fix/issue-1", "base": "%s", "body": "Fixes #1\n\n..."}

=== RULES ===
1. Use REAL file paths from previous step outputs — never use <filename>, <path>, or any placeholder
2. For git tool: put the git command in "operation" argument, NOT in the "tool" field
3. server must be exactly: "shell", "filesystem", or "github"
4. Clone base: %s

Output ONLY this JSON on one line, nothing else:
{"server": "...", "tool": "...", "arguments": {...}}`,
		stepIdx+1,
		task.Query,
		step.Description,
		prevResults,
		p.baseBranch,
		cloneBase)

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

	// If arguments still contain placeholders, retry once with a stricter prompt
	if hasPlaceholders(action.Arguments) {
		fmt.Printf("⚠️  Placeholders detected in action — retrying with explicit context\n")
		strictPrompt := fmt.Sprintf(
			`The previous response used placeholder values. Use ONLY real values.\n\nTask: %s\nStep: %s\n\nActual results so far:\n%s\n\nOutput ONLY JSON: {"server":"...","tool":"...","arguments":{...}}`,
			task.Query, step.Description,
			p.memory.GetResults(task.ID),
		)
		resp2, err2 := p.llm.Complete(ctx, &llm.CompletionRequest{
			Messages:    []llm.Message{{Role: "user", Content: strictPrompt}},
			Temperature: 0.0,
		})
		if err2 == nil {
			if action2, err2 := p.parseActionResponse(resp2.Content); err2 == nil && !hasPlaceholders(action2.Arguments) {
				return action2, nil
			}
		}
	}

	return action, nil
}

// hasPlaceholders returns true if any argument value looks like a template placeholder.
func hasPlaceholders(args map[string]interface{}) bool {
	for _, v := range args {
		s, ok := v.(string)
		if !ok {
			continue
		}
		if strings.Contains(s, "<") && strings.Contains(s, ">") {
			return true
		}
		placeholders := []string{"<filename>", "<path>", "<file>", "<content>", "path/to/", "/fix/path/"}
		for _, p := range placeholders {
			if strings.Contains(strings.ToLower(s), p) {
				return true
			}
		}
	}
	return false
}

// parseActionResponse parses the LLM's action response.
// It tries multiple strategies to handle Mistral/ChatGPT formatting quirks.
func (p *Planner) parseActionResponse(content string) (*Action, error) {
	// Always show what the LLM returned so failures are easy to diagnose
	fmt.Printf("🔍 LLM action response: %s\n", truncate(content, 300))

	cleaned := stripJSONComments(strings.TrimSpace(content))

	// Strip leading prose / markdown fences to reach the first {
	if idx := strings.Index(cleaned, "{"); idx > 0 {
		cleaned = cleaned[idx:]
	}
	// Strip trailing markdown fences
	if idx := strings.LastIndex(cleaned, "}"); idx >= 0 && idx < len(cleaned)-1 {
		cleaned = cleaned[:idx+1]
	}

	// Strategy 1: direct parse
	var action Action
	if err := json.Unmarshal([]byte(cleaned), &action); err == nil {
		if a := resolveAction(action, cleaned); a != nil {
			return a, nil
		}
	}

	// Strategy 2: extractJSON then parse
	jsonStr := extractJSON(cleaned)
	if jsonStr == "" {
		jsonStr = extractJSON(content)
	}
	if jsonStr != "" {
		jsonStr = stripJSONComments(jsonStr)
		jsonStr = sanitizeJSONArray(jsonStr)
		if err := json.Unmarshal([]byte(jsonStr), &action); err == nil {
			if a := resolveAction(action, jsonStr); a != nil {
				return a, nil
			}
		}
	}

	// Strategy 3: look for all JSON objects in the text and pick the first
	// that has server/tool fields
	for _, candidate := range extractAllJSONObjects(content) {
		candidate = stripJSONComments(candidate)
		candidate = sanitizeJSONArray(candidate)
		var a Action
		if err := json.Unmarshal([]byte(candidate), &a); err == nil {
			if resolved := resolveAction(a, candidate); resolved != nil {
				return resolved, nil
			}
		}
	}

	return nil, fmt.Errorf("action must have server and tool specified — LLM returned: %s", truncate(content, 200))
}

// normalizeServer maps LLM-invented server names to the real ones.
func normalizeServer(s string) string {
	switch strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(s, "_SERVER"), "_server")) {
	case "shell", "sh", "bash", "terminal", "cmd":
		return "shell"
	case "github", "gh", "git_hub":
		return "github"
	case "filesystem", "fs", "file", "files", "file_system":
		return "filesystem"
	}
	return strings.ToLower(s)
}

// resolveAction handles Mistral quirks:
//   - uppercase/variant server names like "SHELL_SERVER"
//   - git command in "tool" field instead of arguments.operation
//   - fields nested under "action": {...}
//   - alternative field names ("mcp_server", "mcp_tool", "args", etc.)
func resolveAction(a Action, raw string) *Action {
	// Always normalize the server name first
	a.Server = normalizeServer(a.Server)
	if a.Arguments == nil {
		a.Arguments = make(map[string]interface{})
	}

	// Direct match — server and tool both present
	if a.Server != "" && a.Tool != "" {
		fixShellToolField(&a) // fix git-command-in-tool-field BEFORE returning
		return &a
	}

	// No direct match — dig through the raw JSON for nested/alternate keys
	var generic map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &generic); err != nil {
		return nil
	}

	result := &Action{Arguments: make(map[string]interface{})}

	// Nested: {"action": {"server": ..., "tool": ...}}
	if nested, ok := generic["action"]; ok {
		if nestedMap, ok := nested.(map[string]interface{}); ok {
			generic = nestedMap
		}
	}

	for _, key := range []string{"server", "mcp_server", "provider"} {
		if v, ok := generic[key].(string); ok && v != "" {
			result.Server = normalizeServer(v)
			break
		}
	}
	for _, key := range []string{"tool", "mcp_tool", "function", "method", "command"} {
		if v, ok := generic[key].(string); ok && v != "" {
			result.Tool = v
			break
		}
	}
	for _, key := range []string{"arguments", "args", "parameters", "params", "input"} {
		if v, ok := generic[key].(map[string]interface{}); ok {
			result.Arguments = v
			break
		}
	}

	if result.Server != "" && result.Tool != "" {
		fixShellToolField(result)
		return result
	}
	return nil
}

// fixShellToolField corrects the common Mistral mistake of putting a git command
// in the "tool" field instead of arguments.operation.
// Before: server="shell"  tool="-C /path checkout -b fix/issue-1"  arguments={}
// After:  server="shell"  tool="git"  arguments={"operation":"-C /path checkout -b fix/issue-1"}
func fixShellToolField(a *Action) {
	if a.Server != "shell" {
		return
	}
	knownShellTools := map[string]bool{
		"git": true, "run_tests": true, "run_build": true,
		"run_lint": true, "run_command": true,
		"list_allowed_commands": true, "validate_command": true,
	}
	if knownShellTools[a.Tool] {
		return
	}
	// tool field looks like a git sub-command — rescue it
	looksLikeGit := strings.HasPrefix(a.Tool, "-C ") ||
		strings.HasPrefix(a.Tool, "clone ") ||
		strings.HasPrefix(a.Tool, "checkout") ||
		strings.HasPrefix(a.Tool, "commit") ||
		strings.HasPrefix(a.Tool, "push") ||
		strings.HasPrefix(a.Tool, "add ") ||
		strings.HasPrefix(a.Tool, "pull") ||
		strings.HasPrefix(a.Tool, "status")
	if looksLikeGit {
		if a.Arguments == nil {
			a.Arguments = make(map[string]interface{})
		}
		a.Arguments["operation"] = a.Tool
		a.Tool = "git"
	}
}

// extractAllJSONObjects finds every {...} block in text, outermost first.
func extractAllJSONObjects(text string) []string {
	var results []string
	for i := 0; i < len(text); i++ {
		if text[i] == '{' {
			if obj := extractJSON(text[i:]); obj != "" {
				results = append(results, obj)
				i += len(obj) - 1
			}
		}
	}
	return results
}

// truncate shortens a string for display.
func truncate(s string, max int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}

// extractJSON extracts JSON object from text that may contain other content
func extractJSON(text string) string {
	// Find the first { and last }
	start := strings.Index(text, "{")
	if start == -1 {
		return ""
	}

	// Find the matching closing brace, accounting for strings
	braceCount := 0
	end := -1
	inString := false
	escapeNext := false

	for i := start; i < len(text); i++ {
		char := text[i]

		// Handle escape sequences in strings
		if escapeNext {
			escapeNext = false
			continue
		}

		if char == '\\' && inString {
			escapeNext = true
			continue
		}

		// Toggle string state
		if char == '"' {
			inString = !inString
			continue
		}

		// Only count braces outside of strings
		if !inString {
			if char == '{' {
				braceCount++
			} else if char == '}' {
				braceCount--
				if braceCount == 0 {
					end = i
					break
				}
			}
		}
	}

	if end == -1 {
		return ""
	}

	return text[start : end+1]
}
