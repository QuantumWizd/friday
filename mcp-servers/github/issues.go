package main

import (
	"context"
	"fmt"
)

// RegisterIssueTools registers all issue-related tools
func RegisterIssueTools(server *MCPServer, gh *GitHubClient) {
	// get_issue - Get a single issue
	server.RegisterTool(
		Tool{
			Name:        "get_issue",
			Description: "Get details of a GitHub issue including title, body, labels, and assignees",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"repo": {
						Type:        "string",
						Description: "Repository in format 'owner/repo'",
					},
					"number": {
						Type:        "integer",
						Description: "Issue number",
					},
				},
				Required: []string{"repo", "number"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			repo := GetString(args, "repo")
			number := GetInt(args, "number")

			if repo == "" {
				return nil, fmt.Errorf("repo is required")
			}
			if number == 0 {
				return nil, fmt.Errorf("number is required")
			}

			issue, err := gh.GetIssue(ctx, repo, number)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(issue), nil
		},
	)

	// list_issues - List issues in a repo
	server.RegisterTool(
		Tool{
			Name:        "list_issues",
			Description: "List issues in a GitHub repository with optional filters",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"repo": {
						Type:        "string",
						Description: "Repository in format 'owner/repo'",
					},
					"state": {
						Type:        "string",
						Description: "Filter by state",
						Enum:        []string{"open", "closed", "all"},
						Default:     "open",
					},
					"labels": {
						Type:        "array",
						Description: "Filter by labels",
					},
					"limit": {
						Type:        "integer",
						Description: "Maximum number of issues to return",
						Default:     30,
					},
				},
				Required: []string{"repo"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			repo := GetString(args, "repo")
			state := GetString(args, "state")
			labels := GetStringSlice(args, "labels")
			limit := GetInt(args, "limit")

			if repo == "" {
				return nil, fmt.Errorf("repo is required")
			}
			if state == "" {
				state = "open"
			}
			if limit == 0 {
				limit = 30
			}

			issues, err := gh.ListIssues(ctx, repo, state, labels, limit)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(issues), nil
		},
	)

	// create_issue - Create a new issue
	server.RegisterTool(
		Tool{
			Name:        "create_issue",
			Description: "Create a new GitHub issue",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"repo": {
						Type:        "string",
						Description: "Repository in format 'owner/repo'",
					},
					"title": {
						Type:        "string",
						Description: "Issue title",
					},
					"body": {
						Type:        "string",
						Description: "Issue body (markdown supported)",
					},
					"labels": {
						Type:        "array",
						Description: "Labels to add to the issue",
					},
					"assignees": {
						Type:        "array",
						Description: "Users to assign to the issue",
					},
				},
				Required: []string{"repo", "title"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			repo := GetString(args, "repo")
			title := GetString(args, "title")
			body := GetString(args, "body")
			labels := GetStringSlice(args, "labels")
			assignees := GetStringSlice(args, "assignees")

			if repo == "" {
				return nil, fmt.Errorf("repo is required")
			}
			if title == "" {
				return nil, fmt.Errorf("title is required")
			}

			issue, err := gh.CreateIssue(ctx, repo, title, body, labels, assignees)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(issue), nil
		},
	)

	// update_issue - Update an existing issue
	server.RegisterTool(
		Tool{
			Name:        "update_issue",
			Description: "Update an existing GitHub issue",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"repo": {
						Type:        "string",
						Description: "Repository in format 'owner/repo'",
					},
					"number": {
						Type:        "integer",
						Description: "Issue number",
					},
					"title": {
						Type:        "string",
						Description: "New issue title",
					},
					"body": {
						Type:        "string",
						Description: "New issue body",
					},
					"state": {
						Type:        "string",
						Description: "New state",
						Enum:        []string{"open", "closed"},
					},
					"labels": {
						Type:        "array",
						Description: "Labels to set (replaces existing)",
					},
					"assignees": {
						Type:        "array",
						Description: "Assignees to set (replaces existing)",
					},
				},
				Required: []string{"repo", "number"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			repo := GetString(args, "repo")
			number := GetInt(args, "number")

			if repo == "" {
				return nil, fmt.Errorf("repo is required")
			}
			if number == 0 {
				return nil, fmt.Errorf("number is required")
			}

			var title, body, state *string
			if v := GetString(args, "title"); v != "" {
				title = &v
			}
			if v := GetString(args, "body"); v != "" {
				body = &v
			}
			if v := GetString(args, "state"); v != "" {
				state = &v
			}

			labels := GetStringSlice(args, "labels")
			assignees := GetStringSlice(args, "assignees")

			issue, err := gh.UpdateIssue(ctx, repo, number, title, body, state, labels, assignees)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(issue), nil
		},
	)

	// add_issue_comment - Add a comment to an issue
	server.RegisterTool(
		Tool{
			Name:        "add_issue_comment",
			Description: "Add a comment to a GitHub issue",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"repo": {
						Type:        "string",
						Description: "Repository in format 'owner/repo'",
					},
					"number": {
						Type:        "integer",
						Description: "Issue number",
					},
					"body": {
						Type:        "string",
						Description: "Comment body (markdown supported)",
					},
				},
				Required: []string{"repo", "number", "body"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			repo := GetString(args, "repo")
			number := GetInt(args, "number")
			body := GetString(args, "body")

			if repo == "" {
				return nil, fmt.Errorf("repo is required")
			}
			if number == 0 {
				return nil, fmt.Errorf("number is required")
			}
			if body == "" {
				return nil, fmt.Errorf("body is required")
			}

			comment, err := gh.AddIssueComment(ctx, repo, number, body)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(comment), nil
		},
	)

	// list_issue_comments - List comments on an issue
	server.RegisterTool(
		Tool{
			Name:        "list_issue_comments",
			Description: "List comments on a GitHub issue",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"repo": {
						Type:        "string",
						Description: "Repository in format 'owner/repo'",
					},
					"number": {
						Type:        "integer",
						Description: "Issue number",
					},
				},
				Required: []string{"repo", "number"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			repo := GetString(args, "repo")
			number := GetInt(args, "number")

			if repo == "" {
				return nil, fmt.Errorf("repo is required")
			}
			if number == 0 {
				return nil, fmt.Errorf("number is required")
			}

			comments, err := gh.ListIssueComments(ctx, repo, number)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(comments), nil
		},
	)

	// search_issues - Search issues
	server.RegisterTool(
		Tool{
			Name:        "search_issues",
			Description: "Search for GitHub issues using GitHub search syntax",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"query": {
						Type:        "string",
						Description: "Search query using GitHub search syntax (e.g., 'repo:owner/repo is:open label:bug')",
					},
					"limit": {
						Type:        "integer",
						Description: "Maximum number of results",
						Default:     30,
					},
				},
				Required: []string{"query"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			query := GetString(args, "query")
			limit := GetInt(args, "limit")

			if query == "" {
				return nil, fmt.Errorf("query is required")
			}
			if limit == 0 {
				limit = 30
			}

			issues, err := gh.SearchIssues(ctx, query, limit)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(issues), nil
		},
	)
}
