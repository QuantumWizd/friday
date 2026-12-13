package openproject

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	neturl "net/url"
	"strings"
	"time"
)

type Client struct {
	BaseURL string
	APIKey  string
	http    *http.Client
}

type WorkPackage struct {
	ID          int    `json:"id"`
	Subject     string `json:"subject"`
	Status      string `json:"status"`
	Priority    string `json:"priority"`
	DueDate     string `json:"due_date"`
	Sprint      string `json:"sprint"`
	IsAssigned  bool   `json:"is_mine"`
	IsDueToday  bool   `json:"is_due_today"`
}

func New(baseURL, apiKey string) *Client {
	baseURL = strings.TrimRight(baseURL, "/")
	return &Client{
		BaseURL: baseURL,
		APIKey:  apiKey,
		http:    &http.Client{Timeout: 15 * time.Second},
	}
}

func (c *Client) IsConfigured() bool {
	return c.BaseURL != "" && c.APIKey != ""
}

// ListMyWorkPackages fetches open work packages assigned to the current user.
func (c *Client) ListMyWorkPackages(ctx context.Context) ([]WorkPackage, error) {
	if !c.IsConfigured() {
		return nil, nil
	}
	// Build URL with properly encoded filter parameters
	params := neturl.Values{}
	params.Set("filters", `[{"status":{"operator":"o"}}]`)
	params.Set("pageSize", "20")
	params.Set("sortBy", `[["updatedAt","desc"]]`)
	apiURL := strings.TrimRight(c.BaseURL, "/") + "/api/v3/work_packages?" + params.Encode()

	var raw struct {
		Embedded struct {
			Elements []struct {
				ID      int    `json:"id"`
				Subject string `json:"subject"`
				DueDate string `json:"dueDate"`
				Links   struct {
					Status   struct{ Title string `json:"title"` } `json:"status"`
					Priority struct{ Title string `json:"title"` } `json:"priority"`
				} `json:"_links"`
			} `json:"elements"`
		} `json:"_embedded"`
	}

	if err := c.get(ctx, apiURL, &raw); err != nil {
		return nil, err
	}

	today := time.Now().Format("2006-01-02")
	wps := make([]WorkPackage, 0, len(raw.Embedded.Elements))
	for _, e := range raw.Embedded.Elements {
		wp := WorkPackage{
			ID:         e.ID,
			Subject:    e.Subject,
			Priority:   strings.ToLower(e.Links.Priority.Title),
			DueDate:    e.DueDate,
			IsAssigned: true,
			IsDueToday: e.DueDate != "" && e.DueDate == today,
		}
		wps = append(wps, wp)
	}
	return wps, nil
}

// CreateWorkPackage creates a new work package in the specified project.
func (c *Client) CreateWorkPackage(ctx context.Context, projectID int, subject, description string) (*WorkPackage, error) {
	if !c.IsConfigured() {
		return nil, fmt.Errorf("openproject not configured")
	}
	body := map[string]interface{}{
		"subject":     subject,
		"description": map[string]string{"format": "plain", "raw": description},
		"_links": map[string]interface{}{
			"project": map[string]string{
				"href": fmt.Sprintf("/api/v3/projects/%d", projectID),
			},
		},
	}
	data, _ := json.Marshal(body)
	var result struct {
		ID      int    `json:"id"`
		Subject string `json:"subject"`
	}
	if err := c.post(ctx, c.BaseURL+"/api/v3/work_packages", data, &result); err != nil {
		return nil, err
	}
	return &WorkPackage{ID: result.ID, Subject: result.Subject}, nil
}

func (c *Client) get(ctx context.Context, url string, out interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	creds := base64.StdEncoding.EncodeToString([]byte("apikey:" + c.APIKey))
	req.Header.Set("Authorization", "Basic "+creds)
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("openproject GET %s: status %d", url, resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (c *Client) post(ctx context.Context, url string, body []byte, out interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	creds := base64.StdEncoding.EncodeToString([]byte("apikey:" + c.APIKey))
	req.Header.Set("Authorization", "Basic "+creds)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("openproject POST %s: status %d", url, resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
