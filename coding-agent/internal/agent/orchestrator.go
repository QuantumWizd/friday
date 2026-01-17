package agent

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/raghulr/friday/coding-agent/internal/llm"
	"github.com/raghulr/friday/coding-agent/pkg/mcp"
)

// Orchestrator coordinates the agent's planning, execution, and review cycle
type Orchestrator struct {
	config   *AgentConfig
	llm      llm.Client
	mcp      *mcp.MultiClient
	planner  *Planner
	executor *Executor
	reviewer *Reviewer
	memory   *Memory

	eventHandlers []EventHandler
	mu            sync.RWMutex

	currentTask *Task
}

// NewOrchestrator creates a new orchestrator
func NewOrchestrator(config *AgentConfig) (*Orchestrator, error) {
	// Create LLM client
	llmClient := llm.NewOllamaClient(llm.OllamaConfig{
		BaseURL: config.OllamaURL,
		Model:   config.Model,
	})

	// Create MCP multi-client
	mcpClient := mcp.NewMultiClient()

	// Create components
	memory := NewMemory()
	planner := NewPlanner(llmClient, memory)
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

	// Run the agent loop
	result, err := o.runAgentLoop(ctx, task)
	if err != nil {
		task.Status = TaskStatusFailed
		task.Error = err.Error()

		o.emit(&Event{
			Type:    EventTaskFailed,
			TaskID:  task.ID,
			Message: fmt.Sprintf("Task failed: %v", err),
		})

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

	return result, nil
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

	// Phase 3: Review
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
