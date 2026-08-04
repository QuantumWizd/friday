package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

const (
	serverName    = "github-mcp-server"
	serverVersion = "0.1.0"
)

func main() {
	// Create context with signal handling
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Handle signals
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigChan
		cancel()
	}()

	// Create GitHub client
	gh, err := NewGitHubClient()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to create GitHub client: %v\n", err)
		fmt.Fprintf(os.Stderr, "Make sure GITHUB_TOKEN environment variable is set\n")
		os.Exit(1)
	}

	// Create MCP server
	server := NewMCPServer(serverName, serverVersion)

	// Set instructions
	server.SetInstructions(`GitHub MCP Server - Full GitHub integration for AI agents.

Available tools:
- Issues: get_issue, list_issues, create_issue, update_issue, add_issue_comment, list_issue_comments, search_issues
- Code: get_file, list_files, get_tree, search_code
- Pull Requests: get_pull_request, list_pull_requests, create_pull_request, get_pull_request_files, get_pull_request_diff, merge_pull_request, list_pull_request_reviews
- Branches: list_branches, get_branch, create_branch, delete_branch, get_commit, compare_commits, create_commit

Repository format: Use 'owner/repo' format for all repo parameters.

Example usage:
1. Get an issue: {"name": "get_issue", "arguments": {"repo": "owner/repo", "number": 42}}
2. Search code: {"name": "search_code", "arguments": {"query": "function login repo:owner/repo"}}
3. Create PR: {"name": "create_pull_request", "arguments": {"repo": "owner/repo", "title": "Fix bug", "head": "fix-branch", "base": "main"}}`)

	// Register all tools
	RegisterIssueTools(server, gh)
	RegisterCodeTools(server, gh)
	RegisterPullRequestTools(server, gh)
	RegisterBranchTools(server, gh)

	// Run the server
	if err := server.Run(ctx); err != nil && ctx.Err() == nil {
		fmt.Fprintf(os.Stderr, "Server error: %v\n", err)
		os.Exit(1)
	}
}
