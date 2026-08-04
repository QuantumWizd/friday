package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

const (
	serverName    = "shell-mcp-server"
	serverVersion = "0.1.0"
)

func main() {
	// Parse command line flags
	var (
		workDir        string
		timeoutSeconds int
	)

	flag.StringVar(&workDir, "work-dir", "", "Working directory for commands (default: current directory)")
	flag.IntVar(&timeoutSeconds, "timeout", 300, "Default command timeout in seconds")
	flag.Parse()

	// Check environment variable for work directory
	if workDir == "" {
		workDir = os.Getenv("WORK_DIR")
	}

	// Default to current directory
	if workDir == "" {
		var err error
		workDir, err = os.Getwd()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Failed to get current directory: %v\n", err)
			os.Exit(1)
		}
	}

	// Create context with signal handling
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigChan
		cancel()
	}()

	// Create shell executor
	executor := NewShellExecutor(workDir, timeoutSeconds)

	// Create MCP server
	server := NewMCPServer(serverName, serverVersion)

	// Set instructions
	server.SetInstructions(fmt.Sprintf(`Shell MCP Server - Secure command execution for AI agents.

Working directory: %s
Default timeout: %d seconds

Available tools:
- run_command: Execute a shell command (restricted to allowlist)
- run_tests: Run project tests (auto-detects test framework)
- run_build: Build the project (auto-detects build system)
- run_lint: Run linter (auto-detects linting tool)
- git: Run git commands (restricted to safe operations)
- list_allowed_commands: Show all allowed commands
- validate_command: Check if a command is allowed

Security Features:
- Command allowlist (only approved commands can run)
- Dangerous pattern blocking (rm -rf /, sudo, etc.)
- Timeout enforcement
- Output size limits
- No shell injection (commands validated before execution)

Allowed command categories:
- Build tools: go, npm, yarn, cargo, make, python, mvn, gradle
- Linters: eslint, prettier, golangci-lint, ruff, etc.
- Git: status, diff, log, show, branch (read operations)
- File ops: ls, cat, head, tail, wc, find, grep`, workDir, timeoutSeconds))

	// Register tools
	RegisterShellTools(server, executor)

	// Run the server
	if err := server.Run(ctx); err != nil && ctx.Err() == nil {
		fmt.Fprintf(os.Stderr, "Server error: %v\n", err)
		os.Exit(1)
	}
}
