package main

import (
	"context"
	"fmt"
	"strings"
)

// RegisterShellTools registers all shell tools
func RegisterShellTools(server *MCPServer, executor *ShellExecutor) {
	// run_command - Run a shell command
	server.RegisterTool(
		Tool{
			Name:        "run_command",
			Description: "Run a shell command (restricted to allowlist for security)",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"command": {
						Type:        "string",
						Description: "The command to run",
					},
					"timeout": {
						Type:        "integer",
						Description: "Timeout in seconds (default: 300)",
						Default:     300,
					},
				},
				Required: []string{"command"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			command := GetString(args, "command")
			timeout := GetInt(args, "timeout")

			if command == "" {
				return nil, fmt.Errorf("command is required")
			}
			if timeout == 0 {
				timeout = 300
			}

			result, err := executor.Execute(ctx, command, timeout)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(result), nil
		},
	)

	// run_tests - Run project tests
	server.RegisterTool(
		Tool{
			Name:        "run_tests",
			Description: "Run tests for the project (auto-detects test command if not specified)",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"command": {
						Type:        "string",
						Description: "Test command (auto-detected if empty)",
					},
					"timeout": {
						Type:        "integer",
						Description: "Timeout in seconds (default: 600)",
						Default:     600,
					},
				},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			command := GetString(args, "command")
			timeout := GetInt(args, "timeout")

			if timeout == 0 {
				timeout = 600
			}

			result, err := executor.RunTest(ctx, command, timeout)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(result), nil
		},
	)

	// run_build - Run project build
	server.RegisterTool(
		Tool{
			Name:        "run_build",
			Description: "Build the project (auto-detects build command if not specified)",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"command": {
						Type:        "string",
						Description: "Build command (auto-detected if empty)",
					},
					"timeout": {
						Type:        "integer",
						Description: "Timeout in seconds (default: 600)",
						Default:     600,
					},
				},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			command := GetString(args, "command")
			timeout := GetInt(args, "timeout")

			if timeout == 0 {
				timeout = 600
			}

			result, err := executor.RunBuild(ctx, command, timeout)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(result), nil
		},
	)

	// run_lint - Run linter
	server.RegisterTool(
		Tool{
			Name:        "run_lint",
			Description: "Run linter on the project (auto-detects lint command if not specified)",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"command": {
						Type:        "string",
						Description: "Lint command (auto-detected if empty)",
					},
					"timeout": {
						Type:        "integer",
						Description: "Timeout in seconds (default: 300)",
						Default:     300,
					},
				},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			command := GetString(args, "command")
			timeout := GetInt(args, "timeout")

			if timeout == 0 {
				timeout = 300
			}

			result, err := executor.RunLint(ctx, command, timeout)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(result), nil
		},
	)

	// git - Run git commands (safe operations only)
	server.RegisterTool(
		Tool{
			Name:        "git",
			Description: "Run git commands (restricted to safe read operations and basic commits)",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"operation": {
						Type:        "string",
						Description: "Git operation (e.g., 'status', 'diff', 'log --oneline -10', 'add .', 'commit -m \"message\"')",
					},
				},
				Required: []string{"operation"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			operation := GetString(args, "operation")

			if operation == "" {
				return nil, fmt.Errorf("operation is required")
			}

			result, err := executor.GitOperation(ctx, operation)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(result), nil
		},
	)

	// list_allowed_commands - List all allowed commands
	server.RegisterTool(
		Tool{
			Name:        "list_allowed_commands",
			Description: "List all commands that are allowed to be executed",
			InputSchema: JSONSchema{
				Type:       "object",
				Properties: map[string]Property{},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			// Group commands by category
			categories := map[string][]string{
				"Build Tools": {
					"go build", "go test", "go fmt", "go vet", "go mod",
					"npm test", "npm run", "npm install",
					"yarn test", "yarn build", "yarn install",
					"cargo build", "cargo test", "cargo fmt",
					"make",
					"python -m pytest", "pytest",
					"mvn", "gradle",
				},
				"Linters": {
					"eslint", "prettier", "tsc",
					"golangci-lint", "staticcheck",
					"ruff", "black", "flake8", "mypy",
				},
				"Git (read-only)": {
					"git status", "git diff", "git log", "git show",
					"git branch", "git remote", "git fetch",
				},
				"File Operations": {
					"ls", "cat", "head", "tail", "wc", "find", "grep",
					"pwd", "which", "env",
				},
			}

			var result strings.Builder
			result.WriteString("Allowed Commands by Category:\n\n")

			for category, commands := range categories {
				result.WriteString(fmt.Sprintf("## %s\n", category))
				for _, cmd := range commands {
					result.WriteString(fmt.Sprintf("  - %s\n", cmd))
				}
				result.WriteString("\n")
			}

			return TextResult(result.String()), nil
		},
	)

	// validate_command - Check if a command is allowed
	server.RegisterTool(
		Tool{
			Name:        "validate_command",
			Description: "Check if a command is allowed to be executed",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"command": {
						Type:        "string",
						Description: "The command to validate",
					},
				},
				Required: []string{"command"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			command := GetString(args, "command")

			if command == "" {
				return nil, fmt.Errorf("command is required")
			}

			err := executor.ValidateCommand(command)
			if err != nil {
				return JSONResult(map[string]interface{}{
					"command": command,
					"allowed": false,
					"reason":  err.Error(),
				}), nil
			}

			return JSONResult(map[string]interface{}{
				"command": command,
				"allowed": true,
			}), nil
		},
	)
}
