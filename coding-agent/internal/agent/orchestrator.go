package agent

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/raghulr/friday/coding-agent/internal/db"
	"github.com/raghulr/friday/coding-agent/internal/learning"
	"github.com/raghulr/friday/coding-agent/internal/llm"
	"github.com/raghulr/friday/coding-agent/pkg/mcp"
)


// Orchestrator coordinates the agent's planning, execution, and review cycle
type Orchestrator struct {
	config    *AgentConfig
	llm       llm.Client
	mcp       *mcp.MultiClient
	planner   *Planner
	executor  *Executor
	reviewer  *Reviewer
	memory    *Memory
	store     *db.Store
	pgstore   *db.PGStore // nil when no DATABASE_URL configured
	retriever *learning.Retriever // nil when RAG is disabled

	eventHandlers []EventHandler
	mu            sync.RWMutex

	currentTask *Task
}

// NewOrchestrator creates a new orchestrator
func NewOrchestrator(config *AgentConfig) (*Orchestrator, error) {
	// Build LLM client. Priority can be forced with llm_provider: "claude" | "openai" | "llama".
	// When llm_provider is empty, the first provider with a key wins, falling back to
	// the local Llama server (LM Studio / llama.cpp) if no cloud key is configured.

	claudeKey := config.ClaudeAPIKey
	if claudeKey == "" {
		claudeKey = os.Getenv("ANTHROPIC_API_KEY")
	}
	openaiKey := config.OpenAIAPIKey
	if openaiKey == "" {
		openaiKey = os.Getenv("OPENAI_API_KEY")
	}

	llamaClient := llm.NewLlamaClient(llm.LlamaConfig{
		BaseURL: config.LlamaBaseURL,
		APIKey:  config.LlamaAPIKey,
		Model:   config.LlamaModel,
	})

	// Determine active provider
	provider := config.LLMProvider
	if provider == "" {
		switch {
		case claudeKey != "":
			provider = "claude"
		case openaiKey != "":
			provider = "openai"
		default:
			provider = "llama"
		}
	}

	var llmClient llm.Client
	switch provider {
	case "claude":
		model := config.ClaudeModel
		if model == "" {
			model = "claude-sonnet-4-6"
		}
		claudeClient := llm.NewClaudeClient(llm.ClaudeConfig{
			APIKey: claudeKey,
			Model:  model,
		})
		// Fallback chain: Claude → OpenAI → local Llama
		if openaiKey != "" {
			openaiClient := llm.NewOpenAIClient(llm.OpenAIConfig{
				APIKey: openaiKey,
				Model:  config.OpenAIModel,
			})
			middle := llm.NewFallbackClient(claudeClient, "Claude", openaiClient, "OpenAI")
			llmClient = llm.NewFallbackClient(middle, "Claude/OpenAI", llamaClient, "Llama")
		} else {
			llmClient = llm.NewFallbackClient(claudeClient, "Claude", llamaClient, "Llama")
		}
	case "openai":
		openaiClient := llm.NewOpenAIClient(llm.OpenAIConfig{
			APIKey: openaiKey,
			Model:  config.OpenAIModel,
		})
		llmClient = llm.NewFallbackClient(openaiClient, "OpenAI", llamaClient, "Llama")
	default: // "llama"
		llmClient = llamaClient
	}

	// Create persistent store
	dbPath := config.DBPath
	if dbPath == "" {
		home, _ := os.UserHomeDir()
		dbPath = home + "/.friday/db"
	}
	store, err := db.NewStore(dbPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open DB store: %w", err)
	}

	// Create MCP multi-client
	mcpClient := mcp.NewMultiClient()

	// Connect to PostgreSQL if DATABASE_URL is configured
	var pgStore *db.PGStore
	dbURL := config.DatabaseURL
	if dbURL == "" {
		dbURL = os.Getenv("DATABASE_URL")
	}
	if dbURL != "" {
		pg, err := db.NewPGStore(context.Background(), dbURL)
		if err != nil {
			fmt.Printf("warning: could not connect to PostgreSQL (%v) — falling back to local JSON store\n", err)
		} else {
			pgStore = pg
			fmt.Println("connected to PostgreSQL for training data collection")
		}
	}

	// Create RAG retriever — always on; returns no results until data accumulates.
	var retriever *learning.Retriever
	if embedStore, embedErr := learning.NewEmbedStore(dbPath); embedErr == nil {
		topN := config.RAGTopN
		if topN == 0 {
			topN = 3
		}
		embedBaseURL := config.LlamaBaseURL
		if embedBaseURL == "" {
			embedBaseURL = "http://localhost:1234/v1"
		}
		retriever = learning.NewRetriever(embedStore, embedBaseURL, topN)
	}

	// Create components
	memory := NewMemory()
	planner := NewPlanner(llmClient, memory, config, retriever)
	executor := NewExecutor(mcpClient, config)
	reviewer := NewReviewer(llmClient, memory)

	return &Orchestrator{
		config:        config,
		llm:           llmClient,
		mcp:           mcpClient,
		planner:       planner,
		executor:      executor,
		reviewer:      reviewer,
		memory:        memory,
		store:         store,
		pgstore:       pgStore,
		retriever:     retriever,
		eventHandlers: make([]EventHandler, 0),
	}, nil
}

// OnEvent registers an event handler
func (o *Orchestrator) OnEvent(handler EventHandler) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.eventHandlers = append(o.eventHandlers, handler)
}

// emit sends an event to all handlers
func (o *Orchestrator) emit(event *Event) {
	o.mu.RLock()
	handlers := o.eventHandlers
	o.mu.RUnlock()

	event.Timestamp = time.Now()
	for _, handler := range handlers {
		handler(event)
	}
}

// ConnectMCPServers connects to all configured MCP servers
func (o *Orchestrator) ConnectMCPServers(ctx context.Context) error {
	for name, serverConfig := range o.config.MCPServers {
		o.emit(&Event{
			Type:    EventThinking,
			Message: fmt.Sprintf("Connecting to %s MCP server...", name),
		})

		err := o.mcp.AddServer(ctx, name, mcp.ServerConfig{
			Name:    name,
			Command: serverConfig.Command,
			Args:    serverConfig.Args,
			Env:     serverConfig.Env,
			WorkDir: serverConfig.WorkDir,
		})

		if err != nil {
			return fmt.Errorf("failed to connect to %s: %w", name, err)
		}

		o.emit(&Event{
			Type:    EventThinking,
			Message: fmt.Sprintf("Connected to %s MCP server", name),
		})
	}

	return nil
}

// Run executes a task from start to finish
func (o *Orchestrator) Run(ctx context.Context, query string) (*TaskResult, error) {
	// Create task
	task := &Task{
		ID:        generateID(),
		Query:     query,
		Status:    TaskStatusPending,
		Context:   make(map[string]interface{}),
		CreatedAt: time.Now(),
	}

	o.mu.Lock()
	o.currentTask = task
	o.mu.Unlock()

	o.emit(&Event{
		Type:    EventTaskStarted,
		TaskID:  task.ID,
		Message: fmt.Sprintf("Starting task: %s", query),
	})

	// Route to the right workflow based on query intent
	var result *TaskResult
	var err error
	if repo, prNum, ok := ParseCommentFix(query); ok {
		o.emit(&Event{Type: EventThinking, TaskID: task.ID,
			Message: fmt.Sprintf("Detected comment-resolution workflow: repo=%s PR=#%d", repo, prNum)})
		wf := newCommentWorkflow(o.llm, o.mcp, o.config, o.pgstore, task.ID)
		result, err = wf.Run(ctx, repo, prNum, func(e *Event) {
			e.TaskID = task.ID
			o.emit(e)
		})
	} else if repo, issueNum, ok := ParseIssueFix(query); ok {
		o.emit(&Event{Type: EventThinking, TaskID: task.ID,
			Message: fmt.Sprintf("Detected issue-fix workflow: repo=%s issue=#%d", repo, issueNum)})
		wf := newIssueWorkflow(o.llm, o.mcp, o.config, o.pgstore, task.ID, o.planner.baseBranch)
		result, err = wf.Run(ctx, repo, issueNum, func(e *Event) {
			e.TaskID = task.ID
			o.emit(e)
		})
	} else {
		result, err = o.runAgentLoop(ctx, task)
	}
	if err != nil {
		task.Status = TaskStatusFailed
		task.Error = err.Error()

		o.emit(&Event{
			Type:    EventTaskFailed,
			TaskID:  task.ID,
			Message: fmt.Sprintf("Task failed: %v", err),
		})

		// Persist failed task
		failedRec := o.toTaskRecord(task, nil)
		_ = o.store.SaveTask(failedRec)
		if o.pgstore != nil {
			_ = o.pgstore.SaveTask(ctx, failedRec)
		}

		return nil, err
	}

	task.Status = TaskStatusCompleted
	task.Result = result
	now := time.Now()
	task.CompletedAt = &now

	o.emit(&Event{
		Type:    EventTaskCompleted,
		TaskID:  task.ID,
		Message: "Task completed successfully",
		Data:    result,
	})

	// Persist completed task and fix record
	taskRec := o.toTaskRecord(task, result)
	_ = o.store.SaveTask(taskRec)
	if o.pgstore != nil {
		_ = o.pgstore.SaveTask(ctx, taskRec)
	}

	// Save enriched training record and index embedding for future RAG retrieval
	if result != nil && result.Success {
		quality := computeQuality(result)
		modelVer := o.config.ModelVersion
		if modelVer == "" {
			modelVer = o.config.ClaudeModel
			if modelVer == "" {
				modelVer = o.config.LlamaModel
			}
		}
		planSummary := ""
		if task.Plan != nil {
			planSummary = task.Plan.Analysis + " " + task.Plan.Approach
		}
		_ = o.store.SaveTraining(db.TrainingRecord{
			ID:           fmt.Sprintf("tr-%d", time.Now().UnixNano()),
			TaskID:       task.ID,
			Role:         "task",
			Prompt:       task.Query,
			Response:     result.Summary,
			CreatedAt:    time.Now(),
			Success:      true,
			QualityScore: quality,
			ModelVersion: modelVer,
		})
		if o.retriever != nil {
			_ = o.retriever.IndexTask(ctx, task.ID, task.Query, planSummary, quality)
		}

		// Suggest fine-tuning when a milestone is hit
		threshold := o.config.FineTuneThreshold
		if threshold == 0 {
			threshold = 50
		}
		count := o.store.CountSuccessfulTasks()
		if count > 0 && count%threshold == 0 {
			o.emit(&Event{
				Type:    EventThinking,
				TaskID:  task.ID,
				Message: fmt.Sprintf("🎓 Learning milestone: %d successful tasks collected. Run `friday-train finetune` to improve your local model.", count),
			})
		}
	}

	if result != nil && result.PRCreated != nil {
		// Extract repo owner/name from the query if not set in config
		repoOwner, repoName := o.config.RepoOwner, o.config.RepoName
		if repoOwner == "" || repoName == "" {
			if repo, _, ok := ParseIssueFix(task.Query); ok {
				parts := strings.SplitN(repo, "/", 2)
				if len(parts) == 2 {
					repoOwner, repoName = parts[0], parts[1]
				}
			}
		}
		fixRec := db.FixRecord{
			ID:        fmt.Sprintf("fix-%d", time.Now().UnixNano()),
			TaskID:    task.ID,
			PRURL:     result.PRCreated.URL,
			PRNumber:  result.PRCreated.Number,
			RepoOwner: repoOwner,
			RepoName:  repoName,
			CreatedAt: time.Now(),
		}
		_ = o.store.SaveFix(fixRec)
		if o.pgstore != nil {
			_ = o.pgstore.SaveFix(ctx, fixRec)
		}
	}

	return result, nil
}

// toTaskRecord converts an in-memory Task to a DB record.
func (o *Orchestrator) toTaskRecord(task *Task, result *TaskResult) db.TaskRecord {
	r := db.TaskRecord{
		ID:          task.ID,
		Query:       task.Query,
		Status:      string(task.Status),
		CreatedAt:   task.CreatedAt,
		CompletedAt: task.CompletedAt,
		Error:       task.Error,
	}
	if result != nil {
		r.Summary = result.Summary
		r.FilesChanged = result.FilesChanged
		r.TestsPassed = result.TestsPassed
		if result.PRCreated != nil {
			r.PRNumber = result.PRCreated.Number
			r.PRURL = result.PRCreated.URL
			r.PRTitle = result.PRCreated.Title
		}
	}
	return r
}

// runAgentLoop is the main agent loop
func (o *Orchestrator) runAgentLoop(ctx context.Context, task *Task) (*TaskResult, error) {
	// Phase 1: Planning
	task.Status = TaskStatusPlanning
	o.emit(&Event{
		Type:    EventThinking,
		TaskID:  task.ID,
		Message: "Analyzing task and creating plan...",
	})

	plan, err := o.planner.CreatePlan(ctx, task)
	if err != nil {
		return nil, fmt.Errorf("planning failed: %w", err)
	}

	task.Plan = plan
	o.emit(&Event{
		Type:    EventPlanCreated,
		TaskID:  task.ID,
		Message: "Plan created",
		Data:    plan,
	})

	// Convert plan steps to executable steps
	task.Steps = make([]*Step, len(plan.Steps))
	for i, stepDesc := range plan.Steps {
		task.Steps[i] = &Step{
			ID:          fmt.Sprintf("%s-step-%d", task.ID, i+1),
			Description: stepDesc,
			Status:      TaskStatusPending,
		}
	}

	// Phase 2: Execution
	task.Status = TaskStatusExecuting
	iteration := 0

	for iteration < o.config.MaxIterations {
		iteration++

		// Check context cancellation
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		// Get next action from planner
		action, stepIdx, err := o.planner.GetNextAction(ctx, task)
		if err != nil {
			return nil, fmt.Errorf("failed to get next action: %w", err)
		}

		// Check if we're done
		if action == nil {
			break
		}

		// Get the current step
		if stepIdx >= 0 && stepIdx < len(task.Steps) {
			step := task.Steps[stepIdx]
			step.Action = action
			step.Status = TaskStatusExecuting
			now := time.Now()
			step.StartedAt = &now

			o.emit(&Event{
				Type:    EventStepStarted,
				TaskID:  task.ID,
				StepID:  step.ID,
				Message: step.Description,
			})

			// Execute the action
			result, err := o.executor.Execute(ctx, action)
			if err != nil {
				step.Status = TaskStatusFailed
				step.Error = err.Error()

				o.emit(&Event{
					Type:    EventStepFailed,
					TaskID:  task.ID,
					StepID:  step.ID,
					Message: fmt.Sprintf("Step failed: %v", err),
				})

				// Let the planner decide how to handle the failure
				o.planner.HandleFailure(ctx, task, step, err)
				continue
			}

			step.Result = result
			step.Status = TaskStatusCompleted
			completedNow := time.Now()
			step.CompletedAt = &completedNow

			o.emit(&Event{
				Type:    EventStepCompleted,
				TaskID:  task.ID,
				StepID:  step.ID,
				Message: "Step completed",
				Data:    result,
			})

			// Update memory with result
			o.memory.AddStepResult(step.ID, result)
		}
	}

	if iteration >= o.config.MaxIterations {
		return nil, fmt.Errorf("max iterations (%d) reached", o.config.MaxIterations)
	}

	// Phase 3: Conflict resolution — check if the PR has merge conflicts and fix them
	if err := o.resolveConflictsIfNeeded(ctx, task); err != nil {
		// Non-fatal: log and continue to review
		fmt.Printf("⚠️  Conflict resolution: %v\n", err)
	}

	// Phase 4: Review
	task.Status = TaskStatusReviewing
	o.emit(&Event{
		Type:    EventThinking,
		TaskID:  task.ID,
		Message: "Reviewing results...",
	})

	result, err := o.reviewer.Review(ctx, task)
	if err != nil {
		return nil, fmt.Errorf("review failed: %w", err)
	}

	return result, nil
}

// mcpCall is a convenience wrapper around CallToolOnServer that returns the text content.
func (o *Orchestrator) mcpCall(ctx context.Context, server, tool string, args map[string]any) (string, error) {
	result, err := o.mcp.CallToolOnServer(ctx, server, tool, args)
	if err != nil {
		return "", err
	}
	if result == nil || len(result.Content) == 0 {
		return "", nil
	}
	return result.Content[0].Text, nil
}

// resolveConflictsIfNeeded checks the PR raised in this task for merge conflicts.
// If conflicts exist it attempts a rebase, uses the LLM to resolve conflict markers,
// and force-pushes so the PR becomes mergeable.
func (o *Orchestrator) resolveConflictsIfNeeded(ctx context.Context, task *Task) error {
	results := o.memory.GetResults(task.ID)
	repo, prNumber, branch := extractPRInfo(results, task.Query)
	if repo == "" || prNumber == 0 {
		return nil // no PR found in results
	}

	fmt.Printf("🔍 Checking PR #%d in %s for merge conflicts...\n", prNumber, repo)

	prText, err := o.mcpCall(ctx, "github", "get_pull_request", map[string]any{
		"repo":   repo,
		"number": prNumber,
	})
	if err != nil {
		return fmt.Errorf("get_pull_request: %w", err)
	}

	// GitHub sets mergeable:false when there are conflicts (null means still computing)
	if !strings.Contains(prText, `"mergeable":false`) && !strings.Contains(prText, `mergeable: false`) {
		fmt.Println("✅ PR has no merge conflicts")
		return nil
	}

	fmt.Println("⚠️  Merge conflicts detected — attempting rebase fix...")

	repoPath := o.planner.workDir + "/" + repoNameFrom(repo)
	baseBranch := o.planner.baseBranch

	// Fetch latest base branch
	_, _ = o.mcpCall(ctx, "shell", "git", map[string]any{
		"operation": fmt.Sprintf("-C %s fetch origin %s", repoPath, baseBranch),
	})

	// Attempt rebase
	_, rebaseErr := o.mcpCall(ctx, "shell", "git", map[string]any{
		"operation": fmt.Sprintf("-C %s rebase origin/%s", repoPath, baseBranch),
	})
	if rebaseErr != nil {
		fmt.Printf("   rebase blocked: resolving conflict markers with LLM\n")
		if resolveErr := o.llmResolveConflicts(ctx, repoPath); resolveErr != nil {
			_, _ = o.mcpCall(ctx, "shell", "git", map[string]any{
				"operation": fmt.Sprintf("-C %s rebase --abort", repoPath),
			})
			return fmt.Errorf("could not auto-resolve conflicts: %w", resolveErr)
		}
		_, _ = o.mcpCall(ctx, "shell", "git", map[string]any{
			"operation": fmt.Sprintf("-C %s rebase --continue", repoPath),
		})
	}

	// Force-push the rebased branch
	_, _ = o.mcpCall(ctx, "shell", "git", map[string]any{
		"operation": fmt.Sprintf("-C %s push --force-with-lease origin %s", repoPath, branch),
	})

	// Comment on the PR
	_, _ = o.mcpCall(ctx, "github", "add_issue_comment", map[string]any{
		"repo":   repo,
		"number": prNumber,
		"body":   fmt.Sprintf("🤖 Friday detected merge conflicts and auto-resolved them by rebasing onto `%s`. Please re-review.", baseBranch),
	})

	fmt.Println("✅ Conflicts resolved and branch force-pushed")
	return nil
}

// llmResolveConflicts finds files with conflict markers and uses the LLM to resolve them.
func (o *Orchestrator) llmResolveConflicts(ctx context.Context, repoPath string) error {
	out, err := o.mcpCall(ctx, "shell", "run_command", map[string]any{
		"command": fmt.Sprintf("grep -rl '<<<<<<<' %s --include='*.go' --include='*.py' --include='*.js' --include='*.ts' --include='*.java' 2>/dev/null | head -20", repoPath),
	})
	if err != nil {
		return fmt.Errorf("grep for conflicts: %w", err)
	}

	conflictedFiles := strings.Split(strings.TrimSpace(out), "\n")
	if len(conflictedFiles) == 0 || conflictedFiles[0] == "" {
		return nil
	}

	for _, filePath := range conflictedFiles {
		filePath = strings.TrimSpace(filePath)
		if filePath == "" {
			continue
		}

		content, readErr := o.mcpCall(ctx, "filesystem", "read_file", map[string]any{"path": filePath})
		if readErr != nil {
			continue
		}

		req := &llm.CompletionRequest{
			Messages: []llm.Message{
				{
					Role: "system",
					Content: `You are a code conflict resolver. You will be given a file with git merge conflict markers.
Resolve ALL conflicts by choosing the best version or merging both sides intelligently.
Return ONLY the fully resolved file content with NO conflict markers. No explanation.`,
				},
				{
					Role:    "user",
					Content: fmt.Sprintf("Resolve all conflicts in this file:\n\n%s", content),
				},
			},
			Temperature: 0.1,
		}
		resolved, llmErr := o.llm.Complete(ctx, req)
		if llmErr != nil {
			return fmt.Errorf("LLM resolution failed for %s: %w", filePath, llmErr)
		}

		resolvedText := resolved.Content
		// Strip markdown code fences if LLM wrapped the output
		if idx := strings.Index(resolvedText, "```"); idx != -1 {
			start := strings.Index(resolvedText[idx:], "\n")
			end := strings.LastIndex(resolvedText, "```")
			if start != -1 && end > idx {
				resolvedText = strings.TrimSpace(resolvedText[idx+start+1 : end])
			}
		}

		_, _ = o.mcpCall(ctx, "filesystem", "write_file", map[string]any{
			"path":    filePath,
			"content": resolvedText,
		})
		_, _ = o.mcpCall(ctx, "shell", "git", map[string]any{
			"operation": fmt.Sprintf("-C %s add %s", repoPath, filePath),
		})

		fmt.Printf("   ✓ Resolved conflicts in %s\n", filePath)
	}
	return nil
}

// extractPRInfo scans memory results for the repo path, PR number, and branch name.
func extractPRInfo(results, query string) (repo string, prNumber int, branch string) {
	// Look for PR URL pattern: github.com/owner/repo/pull/N
	for _, line := range strings.Split(results, "\n") {
		if strings.Contains(line, "github.com") && strings.Contains(line, "/pull/") {
			parts := strings.Split(line, "/pull/")
			if len(parts) == 2 {
				// extract owner/repo
				urlPart := parts[0]
				if idx := strings.LastIndex(urlPart, "github.com/"); idx != -1 {
					repo = strings.TrimSpace(urlPart[idx+len("github.com/"):])
				}
				// extract PR number
				numStr := strings.TrimSpace(parts[1])
				for i, c := range numStr {
					if c < '0' || c > '9' {
						numStr = numStr[:i]
						break
					}
				}
				fmt.Sscanf(numStr, "%d", &prNumber)
			}
		}
		// Look for branch name in git push lines
		if strings.Contains(line, "push origin fix/") {
			parts := strings.Fields(line)
			for _, p := range parts {
				if strings.HasPrefix(p, "fix/") {
					branch = p
				}
			}
		}
	}
	// Also scan query for owner/repo pattern
	if repo == "" {
		words := strings.Fields(query)
		for _, w := range words {
			if strings.Count(w, "/") == 1 && !strings.HasPrefix(w, "-") {
				repo = w
				break
			}
		}
	}
	return
}

// repoNameFrom extracts the repo name from "owner/repo".
func repoNameFrom(ownerRepo string) string {
	parts := strings.SplitN(ownerRepo, "/", 2)
	if len(parts) == 2 {
		return parts[1]
	}
	return ownerRepo
}

// GetCurrentTask returns the current task
func (o *Orchestrator) GetCurrentTask() *Task {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return o.currentTask
}

// GetAvailableTools returns all available tools from connected MCP servers
func (o *Orchestrator) GetAvailableTools(ctx context.Context) (map[string][]mcp.Tool, error) {
	return o.mcp.AllTools(ctx)
}

// Close closes all connections
func (o *Orchestrator) Close() error {
	return o.mcp.Close()
}

// generateID generates a unique ID
func generateID() string {
	return fmt.Sprintf("task-%d", time.Now().UnixNano())
}

// computeQuality scores a task result from 0.0 to 1.0 based on observable outcomes.
func computeQuality(r *TaskResult) float64 {
	if r == nil {
		return 0
	}
	score := 0.5
	if r.TestsPassed {
		score += 0.2
	}
	if r.PRCreated != nil {
		score += 0.2
	}
	if len(r.FilesChanged) > 0 {
		score += 0.1
	}
	return score
}
