package main

import (
	"context"
	"fmt"

	"github.com/google/go-github/v57/github"
)

// FileContent represents a file from GitHub
type FileContent struct {
	Path     string `json:"path"`
	Name     string `json:"name"`
	SHA      string `json:"sha"`
	Size     int    `json:"size"`
	Type     string `json:"type"`
	Content  string `json:"content,omitempty"`
	Encoding string `json:"encoding,omitempty"`
	HTMLURL  string `json:"html_url"`
}

// TreeEntry represents an entry in a git tree
type TreeEntry struct {
	Path string `json:"path"`
	Mode string `json:"mode"`
	Type string `json:"type"`
	SHA  string `json:"sha"`
	Size int    `json:"size,omitempty"`
}

// CodeSearchResult represents a code search result
type CodeSearchResult struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	SHA        string `json:"sha"`
	Repository string `json:"repository"`
	HTMLURL    string `json:"html_url"`
}

// GetFile gets a file from a repository
func (g *GitHubClient) GetFile(ctx context.Context, repo, path, ref string) (*FileContent, error) {
	owner, repoName, err := parseRepo(repo)
	if err != nil {
		return nil, err
	}

	opts := &github.RepositoryContentGetOptions{Ref: ref}
	content, _, _, err := g.client.Repositories.GetContents(ctx, owner, repoName, path, opts)
	if err != nil {
		return nil, fmt.Errorf("failed to get file: %w", err)
	}

	if content == nil {
		return nil, fmt.Errorf("path is a directory, not a file")
	}

	result := &FileContent{
		Path:     content.GetPath(),
		Name:     content.GetName(),
		SHA:      content.GetSHA(),
		Size:     content.GetSize(),
		Type:     content.GetType(),
		Encoding: content.GetEncoding(),
		HTMLURL:  content.GetHTMLURL(),
	}

	// Decode content if it's base64 encoded
	// Use the helper method that handles decoding
	decodedContent, err := content.GetContent()
	if err != nil {
		// Fallback to raw content if decoding fails
		result.Content = *content.Content
	} else {
		result.Content = decodedContent
		result.Encoding = "utf-8"
	}

	return result, nil
}

// ListDirectory lists files in a directory
func (g *GitHubClient) ListDirectory(ctx context.Context, repo, path, ref string) ([]*FileContent, error) {
	owner, repoName, err := parseRepo(repo)
	if err != nil {
		return nil, err
	}

	opts := &github.RepositoryContentGetOptions{Ref: ref}
	_, dirContents, _, err := g.client.Repositories.GetContents(ctx, owner, repoName, path, opts)
	if err != nil {
		return nil, fmt.Errorf("failed to list directory: %w", err)
	}

	result := make([]*FileContent, 0, len(dirContents))
	for _, item := range dirContents {
		result = append(result, &FileContent{
			Path:    item.GetPath(),
			Name:    item.GetName(),
			SHA:     item.GetSHA(),
			Size:    item.GetSize(),
			Type:    item.GetType(),
			HTMLURL: item.GetHTMLURL(),
		})
	}

	return result, nil
}

// GetTree gets the tree (file structure) of a repository
func (g *GitHubClient) GetTree(ctx context.Context, repo, ref string, recursive bool) ([]*TreeEntry, error) {
	owner, repoName, err := parseRepo(repo)
	if err != nil {
		return nil, err
	}

	tree, _, err := g.client.Git.GetTree(ctx, owner, repoName, ref, recursive)
	if err != nil {
		return nil, fmt.Errorf("failed to get tree: %w", err)
	}

	result := make([]*TreeEntry, 0, len(tree.Entries))
	for _, entry := range tree.Entries {
		result = append(result, &TreeEntry{
			Path: entry.GetPath(),
			Mode: entry.GetMode(),
			Type: entry.GetType(),
			SHA:  entry.GetSHA(),
			Size: entry.GetSize(),
		})
	}

	return result, nil
}

// SearchCode searches for code in repositories
func (g *GitHubClient) SearchCode(ctx context.Context, query string, limit int) ([]*CodeSearchResult, error) {
	opts := &github.SearchOptions{
		ListOptions: github.ListOptions{PerPage: limit},
	}

	result, _, err := g.client.Search.Code(ctx, query, opts)
	if err != nil {
		return nil, fmt.Errorf("failed to search code: %w", err)
	}

	results := make([]*CodeSearchResult, 0, len(result.CodeResults))
	for _, item := range result.CodeResults {
		results = append(results, &CodeSearchResult{
			Name:       item.GetName(),
			Path:       item.GetPath(),
			SHA:        item.GetSHA(),
			Repository: item.GetRepository().GetFullName(),
			HTMLURL:    item.GetHTMLURL(),
		})
	}

	return results, nil
}

// RegisterCodeTools registers all code-related tools
func RegisterCodeTools(server *MCPServer, gh *GitHubClient) {
	// get_file - Get a file from a repository
	server.RegisterTool(
		Tool{
			Name:        "get_file",
			Description: "Get the contents of a file from a GitHub repository",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"repo": {
						Type:        "string",
						Description: "Repository in format 'owner/repo'",
					},
					"path": {
						Type:        "string",
						Description: "Path to the file (e.g., 'src/main.go')",
					},
					"ref": {
						Type:        "string",
						Description: "Git ref (branch, tag, or commit SHA). Defaults to default branch",
					},
				},
				Required: []string{"repo", "path"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			repo := GetString(args, "repo")
			path := GetString(args, "path")
			ref := GetString(args, "ref")

			if repo == "" {
				return nil, fmt.Errorf("repo is required")
			}
			if path == "" {
				return nil, fmt.Errorf("path is required")
			}

			file, err := gh.GetFile(ctx, repo, path, ref)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(file), nil
		},
	)

	// list_files - List files in a directory
	server.RegisterTool(
		Tool{
			Name:        "list_files",
			Description: "List files in a directory of a GitHub repository",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"repo": {
						Type:        "string",
						Description: "Repository in format 'owner/repo'",
					},
					"path": {
						Type:        "string",
						Description: "Path to the directory (empty string for root)",
					},
					"ref": {
						Type:        "string",
						Description: "Git ref (branch, tag, or commit SHA). Defaults to default branch",
					},
				},
				Required: []string{"repo"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			repo := GetString(args, "repo")
			path := GetString(args, "path")
			ref := GetString(args, "ref")

			if repo == "" {
				return nil, fmt.Errorf("repo is required")
			}

			files, err := gh.ListDirectory(ctx, repo, path, ref)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(files), nil
		},
	)

	// get_tree - Get the file tree of a repository
	server.RegisterTool(
		Tool{
			Name:        "get_tree",
			Description: "Get the complete file tree (structure) of a GitHub repository",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"repo": {
						Type:        "string",
						Description: "Repository in format 'owner/repo'",
					},
					"ref": {
						Type:        "string",
						Description: "Git ref (branch, tag, or commit SHA). Defaults to 'HEAD'",
					},
					"recursive": {
						Type:        "boolean",
						Description: "If true, get the entire tree recursively. If false, only top level.",
						Default:     true,
					},
				},
				Required: []string{"repo"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			repo := GetString(args, "repo")
			ref := GetString(args, "ref")
			recursive := GetBool(args, "recursive")

			if repo == "" {
				return nil, fmt.Errorf("repo is required")
			}
			if ref == "" {
				ref = "HEAD"
			}

			// Default to recursive if not specified
			if _, ok := args["recursive"]; !ok {
				recursive = true
			}

			tree, err := gh.GetTree(ctx, repo, ref, recursive)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(tree), nil
		},
	)

	// search_code - Search code in GitHub
	server.RegisterTool(
		Tool{
			Name:        "search_code",
			Description: "Search for code in GitHub repositories using GitHub search syntax",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"query": {
						Type:        "string",
						Description: "Search query using GitHub code search syntax (e.g., 'login repo:owner/repo language:go')",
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

			results, err := gh.SearchCode(ctx, query, limit)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(results), nil
		},
	)
}
