package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io/ioutil"
	"os"
	"os/signal"
	"syscall"

	"github.com/raghulr/friday/coding-agent/internal/agent"
)

func main() {
	// Parse command line flags
	var (
		configPath string
		query      string
		verbose    bool
	)

	flag.StringVar(&configPath, "config", "config.json", "Path to config file")
	flag.StringVar(&query, "query", "", "Task to execute (e.g., 'Fix issue #42 in my-repo')")
	flag.BoolVar(&verbose, "verbose", false, "Enable verbose logging")
	flag.Parse()

	// If no query, use positional argument
	if query == "" && len(flag.Args()) > 0 {
		query = flag.Args()[0]
	}

	if query == "" {
		fmt.Println("Friday - AI Coding Agent with MCP")
		fmt.Println()
		fmt.Println("Usage:")
		fmt.Println("  friday \"Fix issue #42 in my-repo\"")
		fmt.Println("  friday --query \"Add tests for user service\"")
		fmt.Println()
		fmt.Println("Options:")
		fmt.Println("  --config    Path to config file (default: config.json)")
		fmt.Println("  --query     Task to execute")
		fmt.Println("  --verbose   Enable verbose logging")
		fmt.Println()
		fmt.Println("MCP Servers:")
		fmt.Println("  The agent connects to configured MCP servers for:")
		fmt.Println("  - GitHub: Issues, PRs, code, branches")
		fmt.Println("  - Filesystem: Read/write files")
		fmt.Println("  - Shell: Run tests, build, lint")
		fmt.Println("  - Memory: Codebase knowledge, session context")
		os.Exit(0)
	}

	// Create context with signal handling
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Handle signals
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigChan
		fmt.Println("\nShutting down...")
		cancel()
	}()

	// Run the agent
	if err := run(ctx, query, verbose); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, query string, verbose bool) error {
	fmt.Printf("🤖 Friday AI Coding Agent\n\n")
	fmt.Printf("Task: %s\n\n", query)

	// Load config
	config, err := loadConfig("config.json")
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	// Create orchestrator
	fmt.Println("🔧 Initializing agent...")
	orch, err := agent.NewOrchestrator(config)
	if err != nil {
		return fmt.Errorf("failed to create orchestrator: %w", err)
	}
	defer orch.Close()

	// Register event handlers
	orch.OnEvent(func(event *agent.Event) {
		printEvent(event, verbose)
	})

	// Connect to MCP servers
	fmt.Println("\n📡 Connecting to MCP servers...")
	if err := orch.ConnectMCPServers(ctx); err != nil {
		return fmt.Errorf("failed to connect to MCP servers: %w", err)
	}

	// List available tools
	tools, err := orch.GetAvailableTools(ctx)
	if err != nil {
		if verbose {
			fmt.Printf("⚠️  Failed to list tools: %v\n", err)
		}
	} else {
		fmt.Println("\n📦 Available Tools:")
		for serverName, serverTools := range tools {
			fmt.Printf("  %s:\n", serverName)
			for _, tool := range serverTools {
				fmt.Printf("    - %s: %s\n", tool.Name, tool.Description)
			}
		}
	}

	// Run the agent
	fmt.Printf("\n▶️  Starting agent loop for: %s\n\n", query)
	result, err := orch.Run(ctx, query)
	if err != nil {
		return fmt.Errorf("agent failed: %w", err)
	}

	// Print final result
	fmt.Printf("\n✅ Task Completed!\n\n")
	fmt.Printf("Summary: %s\n", result.Summary)
	fmt.Printf("Success: %v\n", result.Success)

	if len(result.FilesChanged) > 0 {
		fmt.Println("\nFiles Changed:")
		for _, file := range result.FilesChanged {
			fmt.Printf("  - %s\n", file)
		}
	}

	if result.PRCreated != nil {
		fmt.Printf("\nPull Request Created:\n")
		fmt.Printf("  Number: #%d\n", result.PRCreated.Number)
		fmt.Printf("  Title: %s\n", result.PRCreated.Title)
		fmt.Printf("  Branch: %s\n", result.PRCreated.Branch)
		fmt.Printf("  URL: %s\n", result.PRCreated.URL)
	}

	if result.TestsPassed {
		fmt.Println("\n✅ Tests Passed")
	}

	return nil
}

func loadConfig(configPath string) (*agent.AgentConfig, error) {
	data, err := ioutil.ReadFile(configPath)
	if err != nil {
		// Return default config if file doesn't exist
		return getDefaultConfig(), nil
	}

	var config agent.AgentConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("failed to parse config: %w", err)
	}

	return &config, nil
}

func getDefaultConfig() *agent.AgentConfig {
	return &agent.AgentConfig{
		OllamaURL:         "http://localhost:11434",
		Model:             "mistral",
		MaxIterations:     20,
		AutoApproveTests:  true,
		AutoApproveBuild:  true,
		AutoApproveLint:   true,
		RequireApprovalPR: false,
		WorkDir:           ".",
		MCPServers: map[string]agent.MCPServerConfig{
			"github": {
				Command: "bash",
				Args:    []string{"-c", "cd /path/to/github-mcp-server && go run main.go"},
				Env: map[string]string{
					"GITHUB_TOKEN": os.Getenv("GITHUB_TOKEN"),
				},
			},
			"filesystem": {
				Command: "bash",
				Args:    []string{"-c", "cd /path/to/filesystem-mcp-server && go run main.go"},
			},
			"shell": {
				Command: "bash",
				Args:    []string{"-c", "cd /path/to/shell-mcp-server && go run main.go"},
			},
		},
	}
}

func printEvent(event *agent.Event, verbose bool) {
	if event == nil {
		return
	}

	// Only print events if verbose or if they're important
	shouldPrint := verbose || event.Type == agent.EventTaskStarted ||
		event.Type == agent.EventTaskCompleted ||
		event.Type == agent.EventTaskFailed ||
		event.Type == agent.EventPlanCreated ||
		event.Type == agent.EventStepStarted ||
		event.Type == agent.EventStepCompleted ||
		event.Type == agent.EventStepFailed

	if !shouldPrint {
		return
	}

	prefix := ""
	switch event.Type {
	case agent.EventTaskStarted:
		prefix = "🚀"
	case agent.EventTaskCompleted:
		prefix = "✅"
	case agent.EventTaskFailed:
		prefix = "❌"
	case agent.EventPlanCreated:
		prefix = "📋"
	case agent.EventStepStarted:
		prefix = "▶️ "
	case agent.EventStepCompleted:
		prefix = "✓"
	case agent.EventStepFailed:
		prefix = "✗"
	case agent.EventThinking:
		prefix = "💭"
	case agent.EventToolCalled:
		prefix = "🔧"
	case agent.EventToolResult:
		prefix = "📊"
	case agent.EventApprovalNeeded:
		prefix = "⏳"
	default:
		prefix = "•"
	}

	fmt.Printf("%s %s\n", prefix, event.Message)
}
