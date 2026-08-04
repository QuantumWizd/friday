package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/google/go-github/v57/github"
	"golang.org/x/oauth2"
)

// GitHubClient wraps the GitHub API client
type GitHubClient struct {
	client *github.Client
}

// NewGitHubClient creates a new GitHub client from environment
func NewGitHubClient() (*GitHubClient, error) {
	token := os.Getenv("GITHUB_TOKEN")
	if token == "" {
		return nil, fmt.Errorf("GITHUB_TOKEN environment variable is required")
	}

	ts := oauth2.StaticTokenSource(&oauth2.Token{AccessToken: token})
	tc := oauth2.NewClient(context.Background(), ts)

	client := github.NewClient(tc)

	return &GitHubClient{client: client}, nil
}

// NewGitHubClientWithToken creates a client with a specific token
func NewGitHubClientWithToken(token string) *GitHubClient {
	ts := oauth2.StaticTokenSource(&oauth2.Token{AccessToken: token})
	tc := oauth2.NewClient(context.Background(), ts)
	return &GitHubClient{client: github.NewClient(tc)}
}

// NewGitHubClientWithHTTP creates a client with a custom HTTP client (for testing)
func NewGitHubClientWithHTTP(httpClient *http.Client) *GitHubClient {
	return &GitHubClient{client: github.NewClient(httpClient)}
}

// parseRepo splits "owner/repo" into owner and repo
func parseRepo(fullRepo string) (string, string, error) {
	parts := strings.SplitN(fullRepo, "/", 2)
	if len(parts) != 2 {
		return "", "", fmt.Errorf("invalid repo format, expected 'owner/repo', got '%s'", fullRepo)
	}
	return parts[0], parts[1], nil
}

// Issue represents a simplified GitHub issue
type Issue struct {
	Number    int      `json:"number"`
	Title     string   `json:"title"`
	Body      string   `json:"body"`
	State     string   `json:"state"`
	Labels    []string `json:"labels"`
	Assignees []string `json:"assignees"`
	User      string   `json:"user"`
	CreatedAt string   `json:"created_at"`
	UpdatedAt string   `json:"updated_at"`
	HTMLURL   string   `json:"html_url"`
}

// IssueComment represents a simplified issue comment
type IssueComment struct {
	ID        int64  `json:"id"`
	Body      string `json:"body"`
	User      string `json:"user"`
	CreatedAt string `json:"created_at"`
	HTMLURL   string `json:"html_url"`
}

// toIssue converts a GitHub issue to our simplified format
func toIssue(i *github.Issue) *Issue {
	labels := make([]string, 0)
	for _, l := range i.Labels {
		labels = append(labels, l.GetName())
	}

	assignees := make([]string, 0)
	for _, a := range i.Assignees {
		assignees = append(assignees, a.GetLogin())
	}

	return &Issue{
		Number:    i.GetNumber(),
		Title:     i.GetTitle(),
		Body:      i.GetBody(),
		State:     i.GetState(),
		Labels:    labels,
		Assignees: assignees,
		User:      i.GetUser().GetLogin(),
		CreatedAt: i.GetCreatedAt().Format("2006-01-02T15:04:05Z"),
		UpdatedAt: i.GetUpdatedAt().Format("2006-01-02T15:04:05Z"),
		HTMLURL:   i.GetHTMLURL(),
	}
}

// toComment converts a GitHub comment to our simplified format
func toComment(c *github.IssueComment) *IssueComment {
	return &IssueComment{
		ID:        c.GetID(),
		Body:      c.GetBody(),
		User:      c.GetUser().GetLogin(),
		CreatedAt: c.GetCreatedAt().Format("2006-01-02T15:04:05Z"),
		HTMLURL:   c.GetHTMLURL(),
	}
}

// GetIssue gets a single issue
func (g *GitHubClient) GetIssue(ctx context.Context, repo string, number int) (*Issue, error) {
	owner, repoName, err := parseRepo(repo)
	if err != nil {
		return nil, err
	}

	issue, _, err := g.client.Issues.Get(ctx, owner, repoName, number)
	if err != nil {
		return nil, fmt.Errorf("failed to get issue: %w", err)
	}

	return toIssue(issue), nil
}

// ListIssues lists issues in a repo
func (g *GitHubClient) ListIssues(ctx context.Context, repo string, state string, labels []string, limit int) ([]*Issue, error) {
	owner, repoName, err := parseRepo(repo)
	if err != nil {
		return nil, err
	}

	opts := &github.IssueListByRepoOptions{
		State:       state,
		Labels:      labels,
		ListOptions: github.ListOptions{PerPage: limit},
	}

	issues, _, err := g.client.Issues.ListByRepo(ctx, owner, repoName, opts)
	if err != nil {
		return nil, fmt.Errorf("failed to list issues: %w", err)
	}

	result := make([]*Issue, 0, len(issues))
	for _, i := range issues {
		// Skip pull requests (they appear in issues API)
		if i.PullRequestLinks != nil {
			continue
		}
		result = append(result, toIssue(i))
	}

	return result, nil
}

// CreateIssue creates a new issue
func (g *GitHubClient) CreateIssue(ctx context.Context, repo, title, body string, labels, assignees []string) (*Issue, error) {
	owner, repoName, err := parseRepo(repo)
	if err != nil {
		return nil, err
	}

	issueReq := &github.IssueRequest{
		Title:     &title,
		Body:      &body,
		Labels:    &labels,
		Assignees: &assignees,
	}

	issue, _, err := g.client.Issues.Create(ctx, owner, repoName, issueReq)
	if err != nil {
		return nil, fmt.Errorf("failed to create issue: %w", err)
	}

	return toIssue(issue), nil
}

// UpdateIssue updates an existing issue
func (g *GitHubClient) UpdateIssue(ctx context.Context, repo string, number int, title, body, state *string, labels, assignees []string) (*Issue, error) {
	owner, repoName, err := parseRepo(repo)
	if err != nil {
		return nil, err
	}

	issueReq := &github.IssueRequest{}
	if title != nil {
		issueReq.Title = title
	}
	if body != nil {
		issueReq.Body = body
	}
	if state != nil {
		issueReq.State = state
	}
	if labels != nil {
		issueReq.Labels = &labels
	}
	if assignees != nil {
		issueReq.Assignees = &assignees
	}

	issue, _, err := g.client.Issues.Edit(ctx, owner, repoName, number, issueReq)
	if err != nil {
		return nil, fmt.Errorf("failed to update issue: %w", err)
	}

	return toIssue(issue), nil
}

// AddIssueComment adds a comment to an issue
func (g *GitHubClient) AddIssueComment(ctx context.Context, repo string, number int, body string) (*IssueComment, error) {
	owner, repoName, err := parseRepo(repo)
	if err != nil {
		return nil, err
	}

	comment := &github.IssueComment{Body: &body}
	result, _, err := g.client.Issues.CreateComment(ctx, owner, repoName, number, comment)
	if err != nil {
		return nil, fmt.Errorf("failed to add comment: %w", err)
	}

	return toComment(result), nil
}

// ListIssueComments lists comments on an issue
func (g *GitHubClient) ListIssueComments(ctx context.Context, repo string, number int) ([]*IssueComment, error) {
	owner, repoName, err := parseRepo(repo)
	if err != nil {
		return nil, err
	}

	comments, _, err := g.client.Issues.ListComments(ctx, owner, repoName, number, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to list comments: %w", err)
	}

	result := make([]*IssueComment, 0, len(comments))
	for _, c := range comments {
		result = append(result, toComment(c))
	}

	return result, nil
}

// SearchIssues searches for issues
func (g *GitHubClient) SearchIssues(ctx context.Context, query string, limit int) ([]*Issue, error) {
	opts := &github.SearchOptions{
		ListOptions: github.ListOptions{PerPage: limit},
	}

	result, _, err := g.client.Search.Issues(ctx, query, opts)
	if err != nil {
		return nil, fmt.Errorf("failed to search issues: %w", err)
	}

	issues := make([]*Issue, 0, len(result.Issues))
	for _, i := range result.Issues {
		issues = append(issues, toIssue(i))
	}

	return issues, nil
}
