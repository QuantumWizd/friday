package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

type Client struct {
	Token    string
	Username string
	http     *http.Client
}

type PullRequest struct {
	Title       string `json:"title"`
	Repo        string `json:"repo"`
	URL         string `json:"url"`
	ReviewState string `json:"review_state"`
	Number      int    `json:"number"`
}

type Issue struct {
	Title  string   `json:"title"`
	Repo   string   `json:"repo"`
	URL    string   `json:"url"`
	Number int      `json:"number"`
	Labels []string `json:"labels"`
}

type Event struct {
	Type   string `json:"type"`
	Repo   string `json:"repo"`
	Action string `json:"action"`
}

type StarredRepo struct {
	Name     string `json:"name"`
	FullName string `json:"full_name"`
	Language string `json:"language"`
	URL      string `json:"html_url"`
	Stars    int    `json:"stargazers_count"`
}

func New(token, username string) *Client {
	return &Client{
		Token:    token,
		Username: username,
		http:     &http.Client{Timeout: 15 * time.Second},
	}
}

func (c *Client) ListMyPRs(ctx context.Context) ([]PullRequest, error) {
	var raw []struct {
		Title      string `json:"title"`
		Number     int    `json:"number"`
		HTMLURL    string `json:"html_url"`
		Repository struct {
			FullName string `json:"full_name"`
		} `json:"base"`
	}
	// Search for PRs authored by the user
	url := fmt.Sprintf("https://api.github.com/search/issues?q=type:pr+author:%s+state:open&per_page=10", c.Username)
	if err := c.get(ctx, url, &struct {
		Items *[]struct {
			Title      string `json:"title"`
			Number     int    `json:"number"`
			HTMLURL    string `json:"html_url"`
			Repository struct {
				FullName string `json:"full_name"`
			} `json:"repository"`
		} `json:"items"`
	}{Items: nil}); err != nil {
		// Fallback: return empty rather than error if search fails
		return nil, err
	}
	_ = raw
	// Simplified: pull directly from search
	type searchItem struct {
		Title      string `json:"title"`
		Number     int    `json:"number"`
		HTMLURL    string `json:"html_url"`
		Repository struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
	}
	var result struct {
		Items []searchItem `json:"items"`
	}
	searchURL := fmt.Sprintf("https://api.github.com/search/issues?q=type:pr+author:%s+state:open&per_page=10", c.Username)
	if err := c.get(ctx, searchURL, &result); err != nil {
		return nil, err
	}
	prs := make([]PullRequest, 0, len(result.Items))
	for _, item := range result.Items {
		prs = append(prs, PullRequest{
			Title:  item.Title,
			Number: item.Number,
			URL:    item.HTMLURL,
			Repo:   item.Repository.FullName,
		})
	}
	return prs, nil
}

func (c *Client) ListMyIssues(ctx context.Context) ([]Issue, error) {
	var raw []struct {
		Title      string `json:"title"`
		Number     int    `json:"number"`
		HTMLURL    string `json:"html_url"`
		Labels     []struct{ Name string `json:"name"` } `json:"labels"`
		Repository *struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
	}
	if err := c.get(ctx, "https://api.github.com/issues?filter=assigned&state=open&per_page=10", &raw); err != nil {
		return nil, err
	}
	issues := make([]Issue, 0, len(raw))
	for _, r := range raw {
		labels := make([]string, 0, len(r.Labels))
		for _, l := range r.Labels {
			labels = append(labels, l.Name)
		}
		repo := ""
		if r.Repository != nil {
			repo = r.Repository.FullName
		}
		issues = append(issues, Issue{
			Title:  r.Title,
			Number: r.Number,
			URL:    r.HTMLURL,
			Labels: labels,
			Repo:   repo,
		})
	}
	return issues, nil
}

func (c *Client) RecentActivity(ctx context.Context) ([]Event, error) {
	if c.Username == "" {
		return nil, nil
	}
	var raw []struct {
		Type string `json:"type"`
		Repo struct {
			Name string `json:"name"`
		} `json:"repo"`
		Payload json.RawMessage `json:"payload"`
	}
	url := fmt.Sprintf("https://api.github.com/users/%s/events?per_page=15", c.Username)
	if err := c.get(ctx, url, &raw); err != nil {
		return nil, err
	}
	events := make([]Event, 0, len(raw))
	for _, r := range raw {
		events = append(events, Event{
			Type: r.Type,
			Repo: r.Repo.Name,
		})
	}
	return events, nil
}

func (c *Client) ListStarred(ctx context.Context) ([]StarredRepo, error) {
	var repos []StarredRepo
	url := fmt.Sprintf("https://api.github.com/users/%s/starred?per_page=10&sort=created", c.Username)
	if err := c.get(ctx, url, &repos); err != nil {
		return nil, err
	}
	return repos, nil
}

func (c *Client) TotalStars(ctx context.Context) (int, error) {
	var repos []struct {
		Stars int `json:"stargazers_count"`
	}
	url := fmt.Sprintf("https://api.github.com/users/%s/repos?per_page=100&type=owner", c.Username)
	if err := c.get(ctx, url, &repos); err != nil {
		return 0, err
	}
	total := 0
	for _, r := range repos {
		total += r.Stars
	}
	return total, nil
}

func (c *Client) get(ctx context.Context, url string, out interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github.v3+json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	req.Header.Set("User-Agent", "Friday-Voice-Assistant/1.0")

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("github API %s: status %d", url, resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
