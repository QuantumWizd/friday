package main

import (
	"context"
	"fmt"

	"github.com/google/go-github/v57/github"
)

// Branch represents a simplified GitHub branch
type Branch struct {
	Name      string `json:"name"`
	SHA       string `json:"sha"`
	Protected bool   `json:"protected"`
}

// Commit represents a simplified GitHub commit
type Commit struct {
	SHA       string   `json:"sha"`
	Message   string   `json:"message"`
	Author    string   `json:"author"`
	Committer string   `json:"committer"`
	Date      string   `json:"date"`
	HTMLURL   string   `json:"html_url"`
	Parents   []string `json:"parents"`
}

// CompareResult represents a comparison between two commits
type CompareResult struct {
	Status       string    `json:"status"`
	AheadBy      int       `json:"ahead_by"`
	BehindBy     int       `json:"behind_by"`
	TotalCommits int       `json:"total_commits"`
	Commits      []*Commit `json:"commits"`
	Files        []*PRFile `json:"files"`
}

// ListBranches lists branches in a repo
func (g *GitHubClient) ListBranches(ctx context.Context, repo string, limit int) ([]*Branch, error) {
	owner, repoName, err := parseRepo(repo)
	if err != nil {
		return nil, err
	}

	opts := &github.BranchListOptions{
		ListOptions: github.ListOptions{PerPage: limit},
	}

	branches, _, err := g.client.Repositories.ListBranches(ctx, owner, repoName, opts)
	if err != nil {
		return nil, fmt.Errorf("failed to list branches: %w", err)
	}

	result := make([]*Branch, 0, len(branches))
	for _, b := range branches {
		result = append(result, &Branch{
			Name:      b.GetName(),
			SHA:       b.GetCommit().GetSHA(),
			Protected: b.GetProtected(),
		})
	}

	return result, nil
}

// GetBranch gets a specific branch
func (g *GitHubClient) GetBranch(ctx context.Context, repo, branch string) (*Branch, error) {
	owner, repoName, err := parseRepo(repo)
	if err != nil {
		return nil, err
	}

	b, _, err := g.client.Repositories.GetBranch(ctx, owner, repoName, branch, 0)
	if err != nil {
		return nil, fmt.Errorf("failed to get branch: %w", err)
	}

	return &Branch{
		Name:      b.GetName(),
		SHA:       b.GetCommit().GetSHA(),
		Protected: b.GetProtected(),
	}, nil
}

// CreateBranch creates a new branch
func (g *GitHubClient) CreateBranch(ctx context.Context, repo, branchName, fromRef string) (*Branch, error) {
	owner, repoName, err := parseRepo(repo)
	if err != nil {
		return nil, err
	}

	// Get the SHA of the source ref
	var sha string
	if fromRef == "" {
		// Get default branch
		repository, _, err := g.client.Repositories.Get(ctx, owner, repoName)
		if err != nil {
			return nil, fmt.Errorf("failed to get repository: %w", err)
		}
		fromRef = repository.GetDefaultBranch()
	}

	// Try to get as branch first
	sourceBranch, resp, err := g.client.Repositories.GetBranch(ctx, owner, repoName, fromRef, 0)
	if err == nil {
		sha = sourceBranch.GetCommit().GetSHA()
	} else if resp != nil && resp.StatusCode == 404 {
		// Maybe it's a commit SHA
		sha = fromRef
	} else {
		return nil, fmt.Errorf("failed to get source ref: %w", err)
	}

	// Create the reference
	ref := &github.Reference{
		Ref: github.String("refs/heads/" + branchName),
		Object: &github.GitObject{
			SHA: &sha,
		},
	}

	newRef, _, err := g.client.Git.CreateRef(ctx, owner, repoName, ref)
	if err != nil {
		return nil, fmt.Errorf("failed to create branch: %w", err)
	}

	return &Branch{
		Name: branchName,
		SHA:  newRef.GetObject().GetSHA(),
	}, nil
}

// DeleteBranch deletes a branch
func (g *GitHubClient) DeleteBranch(ctx context.Context, repo, branch string) error {
	owner, repoName, err := parseRepo(repo)
	if err != nil {
		return err
	}

	_, err = g.client.Git.DeleteRef(ctx, owner, repoName, "refs/heads/"+branch)
	if err != nil {
		return fmt.Errorf("failed to delete branch: %w", err)
	}

	return nil
}

// GetCommit gets a specific commit
func (g *GitHubClient) GetCommit(ctx context.Context, repo, sha string) (*Commit, error) {
	owner, repoName, err := parseRepo(repo)
	if err != nil {
		return nil, err
	}

	commit, _, err := g.client.Repositories.GetCommit(ctx, owner, repoName, sha, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to get commit: %w", err)
	}

	parents := make([]string, 0)
	for _, p := range commit.Parents {
		parents = append(parents, p.GetSHA())
	}

	return &Commit{
		SHA:       commit.GetSHA(),
		Message:   commit.GetCommit().GetMessage(),
		Author:    commit.GetCommit().GetAuthor().GetName(),
		Committer: commit.GetCommit().GetCommitter().GetName(),
		Date:      commit.GetCommit().GetAuthor().GetDate().Format("2006-01-02T15:04:05Z"),
		HTMLURL:   commit.GetHTMLURL(),
		Parents:   parents,
	}, nil
}

// CompareCommits compares two commits
func (g *GitHubClient) CompareCommits(ctx context.Context, repo, base, head string) (*CompareResult, error) {
	owner, repoName, err := parseRepo(repo)
	if err != nil {
		return nil, err
	}

	comparison, _, err := g.client.Repositories.CompareCommits(ctx, owner, repoName, base, head, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to compare commits: %w", err)
	}

	commits := make([]*Commit, 0, len(comparison.Commits))
	for _, c := range comparison.Commits {
		parents := make([]string, 0)
		for _, p := range c.Parents {
			parents = append(parents, p.GetSHA())
		}
		commits = append(commits, &Commit{
			SHA:       c.GetSHA(),
			Message:   c.GetCommit().GetMessage(),
			Author:    c.GetCommit().GetAuthor().GetName(),
			Committer: c.GetCommit().GetCommitter().GetName(),
			Date:      c.GetCommit().GetAuthor().GetDate().Format("2006-01-02T15:04:05Z"),
			HTMLURL:   c.GetHTMLURL(),
			Parents:   parents,
		})
	}

	files := make([]*PRFile, 0, len(comparison.Files))
	for _, f := range comparison.Files {
		files = append(files, &PRFile{
			Filename:  f.GetFilename(),
			Status:    f.GetStatus(),
			Additions: f.GetAdditions(),
			Deletions: f.GetDeletions(),
			Changes:   f.GetChanges(),
			Patch:     f.GetPatch(),
		})
	}

	return &CompareResult{
		Status:       comparison.GetStatus(),
		AheadBy:      comparison.GetAheadBy(),
		BehindBy:     comparison.GetBehindBy(),
		TotalCommits: comparison.GetTotalCommits(),
		Commits:      commits,
		Files:        files,
	}, nil
}

// CreateCommit creates a new commit with file changes
func (g *GitHubClient) CreateCommit(ctx context.Context, repo, branch, message string, files map[string]string) (*Commit, error) {
	owner, repoName, err := parseRepo(repo)
	if err != nil {
		return nil, err
	}

	// Get the current branch
	branchRef, _, err := g.client.Repositories.GetBranch(ctx, owner, repoName, branch, 0)
	if err != nil {
		return nil, fmt.Errorf("failed to get branch: %w", err)
	}

	// Get the current tree
	baseTree := branchRef.GetCommit().GetCommit().GetTree().GetSHA()

	// Create tree entries for new files
	entries := make([]*github.TreeEntry, 0, len(files))
	for path, content := range files {
		entries = append(entries, &github.TreeEntry{
			Path:    github.String(path),
			Mode:    github.String("100644"),
			Type:    github.String("blob"),
			Content: github.String(content),
		})
	}

	// Create the new tree
	tree, _, err := g.client.Git.CreateTree(ctx, owner, repoName, baseTree, entries)
	if err != nil {
		return nil, fmt.Errorf("failed to create tree: %w", err)
	}

	// Create the commit
	parentSHA := branchRef.GetCommit().GetSHA()
	commit := &github.Commit{
		Message: github.String(message),
		Tree:    tree,
		Parents: []*github.Commit{{SHA: github.String(parentSHA)}},
	}

	newCommit, _, err := g.client.Git.CreateCommit(ctx, owner, repoName, commit, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create commit: %w", err)
	}

	// Update the branch reference
	ref := &github.Reference{
		Ref: github.String("refs/heads/" + branch),
		Object: &github.GitObject{
			SHA: newCommit.SHA,
		},
	}

	_, _, err = g.client.Git.UpdateRef(ctx, owner, repoName, ref, false)
	if err != nil {
		return nil, fmt.Errorf("failed to update branch: %w", err)
	}

	return &Commit{
		SHA:     newCommit.GetSHA(),
		Message: newCommit.GetMessage(),
		Author:  newCommit.GetAuthor().GetName(),
		HTMLURL: newCommit.GetHTMLURL(),
	}, nil
}

// RegisterBranchTools registers all branch-related tools
func RegisterBranchTools(server *MCPServer, gh *GitHubClient) {
	// list_branches - List branches
	server.RegisterTool(
		Tool{
			Name:        "list_branches",
			Description: "List branches in a GitHub repository",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"repo": {
						Type:        "string",
						Description: "Repository in format 'owner/repo'",
					},
					"limit": {
						Type:        "integer",
						Description: "Maximum number of branches to return",
						Default:     100,
					},
				},
				Required: []string{"repo"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			repo := GetString(args, "repo")
			limit := GetInt(args, "limit")

			if repo == "" {
				return nil, fmt.Errorf("repo is required")
			}
			if limit == 0 {
				limit = 100
			}

			branches, err := gh.ListBranches(ctx, repo, limit)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(branches), nil
		},
	)

	// get_branch - Get a specific branch
	server.RegisterTool(
		Tool{
			Name:        "get_branch",
			Description: "Get details of a specific branch",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"repo": {
						Type:        "string",
						Description: "Repository in format 'owner/repo'",
					},
					"branch": {
						Type:        "string",
						Description: "Branch name",
					},
				},
				Required: []string{"repo", "branch"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			repo := GetString(args, "repo")
			branch := GetString(args, "branch")

			if repo == "" {
				return nil, fmt.Errorf("repo is required")
			}
			if branch == "" {
				return nil, fmt.Errorf("branch is required")
			}

			b, err := gh.GetBranch(ctx, repo, branch)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(b), nil
		},
	)

	// create_branch - Create a new branch
	server.RegisterTool(
		Tool{
			Name:        "create_branch",
			Description: "Create a new branch in a repository",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"repo": {
						Type:        "string",
						Description: "Repository in format 'owner/repo'",
					},
					"name": {
						Type:        "string",
						Description: "Name for the new branch",
					},
					"from_ref": {
						Type:        "string",
						Description: "Source branch or commit SHA to create from. Defaults to default branch",
					},
				},
				Required: []string{"repo", "name"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			repo := GetString(args, "repo")
			name := GetString(args, "name")
			fromRef := GetString(args, "from_ref")

			if repo == "" {
				return nil, fmt.Errorf("repo is required")
			}
			if name == "" {
				return nil, fmt.Errorf("name is required")
			}

			branch, err := gh.CreateBranch(ctx, repo, name, fromRef)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(branch), nil
		},
	)

	// delete_branch - Delete a branch
	server.RegisterTool(
		Tool{
			Name:        "delete_branch",
			Description: "Delete a branch from a repository",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"repo": {
						Type:        "string",
						Description: "Repository in format 'owner/repo'",
					},
					"branch": {
						Type:        "string",
						Description: "Branch name to delete",
					},
				},
				Required: []string{"repo", "branch"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			repo := GetString(args, "repo")
			branch := GetString(args, "branch")

			if repo == "" {
				return nil, fmt.Errorf("repo is required")
			}
			if branch == "" {
				return nil, fmt.Errorf("branch is required")
			}

			err := gh.DeleteBranch(ctx, repo, branch)
			if err != nil {
				return ErrorResult(err), nil
			}

			return TextResult(fmt.Sprintf("Branch '%s' deleted successfully", branch)), nil
		},
	)

	// get_commit - Get a specific commit
	server.RegisterTool(
		Tool{
			Name:        "get_commit",
			Description: "Get details of a specific commit",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"repo": {
						Type:        "string",
						Description: "Repository in format 'owner/repo'",
					},
					"sha": {
						Type:        "string",
						Description: "Commit SHA",
					},
				},
				Required: []string{"repo", "sha"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			repo := GetString(args, "repo")
			sha := GetString(args, "sha")

			if repo == "" {
				return nil, fmt.Errorf("repo is required")
			}
			if sha == "" {
				return nil, fmt.Errorf("sha is required")
			}

			commit, err := gh.GetCommit(ctx, repo, sha)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(commit), nil
		},
	)

	// compare_commits - Compare two commits
	server.RegisterTool(
		Tool{
			Name:        "compare_commits",
			Description: "Compare two commits or branches to see the diff",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"repo": {
						Type:        "string",
						Description: "Repository in format 'owner/repo'",
					},
					"base": {
						Type:        "string",
						Description: "Base branch or commit SHA",
					},
					"head": {
						Type:        "string",
						Description: "Head branch or commit SHA",
					},
				},
				Required: []string{"repo", "base", "head"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			repo := GetString(args, "repo")
			base := GetString(args, "base")
			head := GetString(args, "head")

			if repo == "" {
				return nil, fmt.Errorf("repo is required")
			}
			if base == "" {
				return nil, fmt.Errorf("base is required")
			}
			if head == "" {
				return nil, fmt.Errorf("head is required")
			}

			comparison, err := gh.CompareCommits(ctx, repo, base, head)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(comparison), nil
		},
	)

	// create_commit - Create a commit with file changes
	server.RegisterTool(
		Tool{
			Name:        "create_commit",
			Description: "Create a new commit with file changes on a branch",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"repo": {
						Type:        "string",
						Description: "Repository in format 'owner/repo'",
					},
					"branch": {
						Type:        "string",
						Description: "Branch to commit to",
					},
					"message": {
						Type:        "string",
						Description: "Commit message",
					},
					"files": {
						Type:        "object",
						Description: "Map of file paths to their new contents",
					},
				},
				Required: []string{"repo", "branch", "message", "files"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			repo := GetString(args, "repo")
			branch := GetString(args, "branch")
			message := GetString(args, "message")

			if repo == "" {
				return nil, fmt.Errorf("repo is required")
			}
			if branch == "" {
				return nil, fmt.Errorf("branch is required")
			}
			if message == "" {
				return nil, fmt.Errorf("message is required")
			}

			// Parse files map
			filesArg, ok := args["files"]
			if !ok {
				return nil, fmt.Errorf("files is required")
			}

			filesMap, ok := filesArg.(map[string]interface{})
			if !ok {
				return nil, fmt.Errorf("files must be an object")
			}

			files := make(map[string]string)
			for path, content := range filesMap {
				if contentStr, ok := content.(string); ok {
					files[path] = contentStr
				} else {
					return nil, fmt.Errorf("file content must be a string")
				}
			}

			if len(files) == 0 {
				return nil, fmt.Errorf("at least one file is required")
			}

			commit, err := gh.CreateCommit(ctx, repo, branch, message, files)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(commit), nil
		},
	)
}
