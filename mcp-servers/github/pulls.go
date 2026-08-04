package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/go-github/v57/github"
)

// PullRequest represents a simplified GitHub pull request
type PullRequest struct {
	Number    int      `json:"number"`
	Title     string   `json:"title"`
	Body      string   `json:"body"`
	State     string   `json:"state"`
	Head      string   `json:"head"`
	Base      string   `json:"base"`
	Labels    []string `json:"labels"`
	Assignees []string `json:"assignees"`
	User      string   `json:"user"`
	Draft     bool     `json:"draft"`
	Mergeable *bool    `json:"mergeable,omitempty"`
	Merged    bool     `json:"merged"`
	CreatedAt string   `json:"created_at"`
	UpdatedAt string   `json:"updated_at"`
	HTMLURL   string   `json:"html_url"`
	DiffURL   string   `json:"diff_url"`
}

// PRReview represents a pull request review
type PRReview struct {
	ID          int64  `json:"id"`
	User        string `json:"user"`
	Body        string `json:"body"`
	State       string `json:"state"`
	SubmittedAt string `json:"submitted_at"`
	HTMLURL     string `json:"html_url"`
}

// PRFile represents a file changed in a pull request
type PRFile struct {
	Filename    string `json:"filename"`
	Status      string `json:"status"`
	Additions   int    `json:"additions"`
	Deletions   int    `json:"deletions"`
	Changes     int    `json:"changes"`
	Patch       string `json:"patch,omitempty"`
	ContentsURL string `json:"contents_url"`
}

// toPullRequest converts a GitHub PR to our simplified format
func toPullRequest(pr *github.PullRequest) *PullRequest {
	labels := make([]string, 0)
	for _, l := range pr.Labels {
		labels = append(labels, l.GetName())
	}

	assignees := make([]string, 0)
	for _, a := range pr.Assignees {
		assignees = append(assignees, a.GetLogin())
	}

	return &PullRequest{
		Number:    pr.GetNumber(),
		Title:     pr.GetTitle(),
		Body:      pr.GetBody(),
		State:     pr.GetState(),
		Head:      pr.GetHead().GetRef(),
		Base:      pr.GetBase().GetRef(),
		Labels:    labels,
		Assignees: assignees,
		User:      pr.GetUser().GetLogin(),
		Draft:     pr.GetDraft(),
		Mergeable: pr.Mergeable,
		Merged:    pr.GetMerged(),
		CreatedAt: pr.GetCreatedAt().Format("2006-01-02T15:04:05Z"),
		UpdatedAt: pr.GetUpdatedAt().Format("2006-01-02T15:04:05Z"),
		HTMLURL:   pr.GetHTMLURL(),
		DiffURL:   pr.GetDiffURL(),
	}
}

// GetPullRequest gets a single pull request
func (g *GitHubClient) GetPullRequest(ctx context.Context, repo string, number int) (*PullRequest, error) {
	owner, repoName, err := parseRepo(repo)
	if err != nil {
		return nil, err
	}

	pr, _, err := g.client.PullRequests.Get(ctx, owner, repoName, number)
	if err != nil {
		return nil, fmt.Errorf("failed to get pull request: %w", err)
	}

	return toPullRequest(pr), nil
}

// ListPullRequests lists pull requests in a repo
func (g *GitHubClient) ListPullRequests(ctx context.Context, repo, state, base string, limit int) ([]*PullRequest, error) {
	owner, repoName, err := parseRepo(repo)
	if err != nil {
		return nil, err
	}

	opts := &github.PullRequestListOptions{
		State:       state,
		Base:        base,
		ListOptions: github.ListOptions{PerPage: limit},
	}

	prs, _, err := g.client.PullRequests.List(ctx, owner, repoName, opts)
	if err != nil {
		return nil, fmt.Errorf("failed to list pull requests: %w", err)
	}

	result := make([]*PullRequest, 0, len(prs))
	for _, pr := range prs {
		result = append(result, toPullRequest(pr))
	}

	return result, nil
}

// CreatePullRequest creates a new pull request
func (g *GitHubClient) CreatePullRequest(ctx context.Context, repo, title, body, head, base string, draft bool) (*PullRequest, error) {
	owner, repoName, err := parseRepo(repo)
	if err != nil {
		return nil, err
	}

	prReq := &github.NewPullRequest{
		Title: &title,
		Body:  &body,
		Head:  &head,
		Base:  &base,
		Draft: &draft,
	}

	pr, _, err := g.client.PullRequests.Create(ctx, owner, repoName, prReq)
	if err != nil {
		return nil, fmt.Errorf("failed to create pull request: %w", err)
	}

	return toPullRequest(pr), nil
}

// UpdatePullRequest updates an existing pull request
func (g *GitHubClient) UpdatePullRequest(ctx context.Context, repo string, number int, title, body, state, base *string) (*PullRequest, error) {
	owner, repoName, err := parseRepo(repo)
	if err != nil {
		return nil, err
	}

	prReq := &github.PullRequest{}
	if title != nil {
		prReq.Title = title
	}
	if body != nil {
		prReq.Body = body
	}
	if state != nil {
		prReq.State = state
	}
	if base != nil {
		prReq.Base = &github.PullRequestBranch{Ref: base}
	}

	pr, _, err := g.client.PullRequests.Edit(ctx, owner, repoName, number, prReq)
	if err != nil {
		return nil, fmt.Errorf("failed to update pull request: %w", err)
	}

	return toPullRequest(pr), nil
}

// GetPullRequestFiles gets the files changed in a pull request
func (g *GitHubClient) GetPullRequestFiles(ctx context.Context, repo string, number int) ([]*PRFile, error) {
	owner, repoName, err := parseRepo(repo)
	if err != nil {
		return nil, err
	}

	files, _, err := g.client.PullRequests.ListFiles(ctx, owner, repoName, number, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to get pull request files: %w", err)
	}

	result := make([]*PRFile, 0, len(files))
	for _, f := range files {
		result = append(result, &PRFile{
			Filename:    f.GetFilename(),
			Status:      f.GetStatus(),
			Additions:   f.GetAdditions(),
			Deletions:   f.GetDeletions(),
			Changes:     f.GetChanges(),
			Patch:       f.GetPatch(),
			ContentsURL: f.GetContentsURL(),
		})
	}

	return result, nil
}

// GetPullRequestDiff gets the diff of a pull request
func (g *GitHubClient) GetPullRequestDiff(ctx context.Context, repo string, number int) (string, error) {
	owner, repoName, err := parseRepo(repo)
	if err != nil {
		return "", err
	}

	diff, _, err := g.client.PullRequests.GetRaw(ctx, owner, repoName, number, github.RawOptions{Type: github.Diff})
	if err != nil {
		return "", fmt.Errorf("failed to get pull request diff: %w", err)
	}

	return diff, nil
}

// MergePullRequest merges a pull request
func (g *GitHubClient) MergePullRequest(ctx context.Context, repo string, number int, commitMessage, mergeMethod string) error {
	owner, repoName, err := parseRepo(repo)
	if err != nil {
		return err
	}

	opts := &github.PullRequestOptions{
		MergeMethod: mergeMethod,
	}

	_, _, err = g.client.PullRequests.Merge(ctx, owner, repoName, number, commitMessage, opts)
	if err != nil {
		return fmt.Errorf("failed to merge pull request: %w", err)
	}

	return nil
}

// ListPullRequestReviews lists reviews on a pull request
func (g *GitHubClient) ListPullRequestReviews(ctx context.Context, repo string, number int) ([]*PRReview, error) {
	owner, repoName, err := parseRepo(repo)
	if err != nil {
		return nil, err
	}

	reviews, _, err := g.client.PullRequests.ListReviews(ctx, owner, repoName, number, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to list reviews: %w", err)
	}

	result := make([]*PRReview, 0, len(reviews))
	for _, r := range reviews {
		result = append(result, &PRReview{
			ID:          r.GetID(),
			User:        r.GetUser().GetLogin(),
			Body:        r.GetBody(),
			State:       r.GetState(),
			SubmittedAt: r.GetSubmittedAt().Format("2006-01-02T15:04:05Z"),
			HTMLURL:     r.GetHTMLURL(),
		})
	}

	return result, nil
}

// RegisterPullRequestTools registers all pull request tools
func RegisterPullRequestTools(server *MCPServer, gh *GitHubClient) {
	// get_pull_request - Get a single pull request
	server.RegisterTool(
		Tool{
			Name:        "get_pull_request",
			Description: "Get details of a GitHub pull request",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"repo": {
						Type:        "string",
						Description: "Repository in format 'owner/repo'",
					},
					"number": {
						Type:        "integer",
						Description: "Pull request number",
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

			pr, err := gh.GetPullRequest(ctx, repo, number)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(pr), nil
		},
	)

	// list_pull_requests - List pull requests
	server.RegisterTool(
		Tool{
			Name:        "list_pull_requests",
			Description: "List pull requests in a GitHub repository",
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
					"base": {
						Type:        "string",
						Description: "Filter by base branch",
					},
					"limit": {
						Type:        "integer",
						Description: "Maximum number of results",
						Default:     30,
					},
				},
				Required: []string{"repo"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			repo := GetString(args, "repo")
			state := GetString(args, "state")
			base := GetString(args, "base")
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

			prs, err := gh.ListPullRequests(ctx, repo, state, base, limit)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(prs), nil
		},
	)

	// create_pull_request - Create a new pull request
	server.RegisterTool(
		Tool{
			Name:        "create_pull_request",
			Description: "Create a new GitHub pull request",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"repo": {
						Type:        "string",
						Description: "Repository in format 'owner/repo'",
					},
					"title": {
						Type:        "string",
						Description: "Pull request title",
					},
					"body": {
						Type:        "string",
						Description: "Pull request body (markdown supported)",
					},
					"head": {
						Type:        "string",
						Description: "The name of the branch where your changes are implemented",
					},
					"base": {
						Type:        "string",
						Description: "The name of the branch you want the changes pulled into",
					},
					"draft": {
						Type:        "boolean",
						Description: "Create as draft pull request",
						Default:     false,
					},
				},
				Required: []string{"repo", "title", "head", "base"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			repo := GetString(args, "repo")
			title := GetString(args, "title")
			body := GetString(args, "body")
			head := GetString(args, "head")
			base := GetString(args, "base")
			draft := GetBool(args, "draft")

			if repo == "" {
				return nil, fmt.Errorf("repo is required")
			}
			if title == "" {
				return nil, fmt.Errorf("title is required")
			}
			if head == "" {
				return nil, fmt.Errorf("head is required")
			}
			if base == "" {
				return nil, fmt.Errorf("base is required")
			}

			pr, err := gh.CreatePullRequest(ctx, repo, title, body, head, base, draft)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(pr), nil
		},
	)

	// get_pull_request_files - Get files changed in a PR
	server.RegisterTool(
		Tool{
			Name:        "get_pull_request_files",
			Description: "Get the list of files changed in a pull request",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"repo": {
						Type:        "string",
						Description: "Repository in format 'owner/repo'",
					},
					"number": {
						Type:        "integer",
						Description: "Pull request number",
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

			files, err := gh.GetPullRequestFiles(ctx, repo, number)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(files), nil
		},
	)

	// get_pull_request_diff - Get the diff of a PR
	server.RegisterTool(
		Tool{
			Name:        "get_pull_request_diff",
			Description: "Get the unified diff of a pull request",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"repo": {
						Type:        "string",
						Description: "Repository in format 'owner/repo'",
					},
					"number": {
						Type:        "integer",
						Description: "Pull request number",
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

			diff, err := gh.GetPullRequestDiff(ctx, repo, number)
			if err != nil {
				return ErrorResult(err), nil
			}

			return TextResult(diff), nil
		},
	)

	// merge_pull_request - Merge a PR
	server.RegisterTool(
		Tool{
			Name:        "merge_pull_request",
			Description: "Merge a pull request",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"repo": {
						Type:        "string",
						Description: "Repository in format 'owner/repo'",
					},
					"number": {
						Type:        "integer",
						Description: "Pull request number",
					},
					"commit_message": {
						Type:        "string",
						Description: "Custom commit message for the merge",
					},
					"merge_method": {
						Type:        "string",
						Description: "Merge method to use",
						Enum:        []string{"merge", "squash", "rebase"},
						Default:     "merge",
					},
				},
				Required: []string{"repo", "number"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			repo := GetString(args, "repo")
			number := GetInt(args, "number")
			commitMessage := GetString(args, "commit_message")
			mergeMethod := GetString(args, "merge_method")

			if repo == "" {
				return nil, fmt.Errorf("repo is required")
			}
			if number == 0 {
				return nil, fmt.Errorf("number is required")
			}
			if mergeMethod == "" {
				mergeMethod = "merge"
			}

			// Validate merge method
			validMethods := map[string]bool{"merge": true, "squash": true, "rebase": true}
			if !validMethods[strings.ToLower(mergeMethod)] {
				return nil, fmt.Errorf("invalid merge method: %s", mergeMethod)
			}

			err := gh.MergePullRequest(ctx, repo, number, commitMessage, mergeMethod)
			if err != nil {
				return ErrorResult(err), nil
			}

			return TextResult(fmt.Sprintf("Pull request #%d merged successfully", number)), nil
		},
	)

	// list_pull_request_reviews - List reviews on a PR
	server.RegisterTool(
		Tool{
			Name:        "list_pull_request_reviews",
			Description: "List reviews on a pull request",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"repo": {
						Type:        "string",
						Description: "Repository in format 'owner/repo'",
					},
					"number": {
						Type:        "integer",
						Description: "Pull request number",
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

			reviews, err := gh.ListPullRequestReviews(ctx, repo, number)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(reviews), nil
		},
	)
}
