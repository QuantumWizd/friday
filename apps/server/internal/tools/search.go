package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// FallbackSearch tries multiple search providers in order: Google -> DuckDuckGo -> SearXNG
type FallbackSearch struct {
	google    *GoogleCustomSearch
	duckduck  *DuckDuckGoSearch
	searxng   *SearXNGSearch
}

func NewPlaceholderSearch() *FallbackSearch {
	return &FallbackSearch{
		google:   NewGoogleCustomSearch(),
		duckduck: NewDuckDuckGoSearch(),
		searxng:  NewSearXNGSearch(),
	}
}

func (s *FallbackSearch) Search(ctx context.Context, query string, maxResults int) ([]SearchResult, error) {
	var lastErr error

	// Try Google first (if configured)
	if s.google.apiKey != "" && s.google.searchID != "" {
		results, err := s.google.Search(ctx, query, maxResults)
		if err == nil && len(results) > 0 {
			return results, nil
		}
		lastErr = fmt.Errorf("google: %w", err)
	}

	// Fallback to DuckDuckGo
	results, err := s.duckduck.Search(ctx, query, maxResults)
	if err == nil && len(results) > 0 {
		return results, nil
	}
	if lastErr != nil {
		lastErr = fmt.Errorf("%v; duckduckgo: %w", lastErr, err)
	} else {
		lastErr = fmt.Errorf("duckduckgo: %w", err)
	}

	// Fallback to SearXNG
	results, err = s.searxng.Search(ctx, query, maxResults)
	if err == nil && len(results) > 0 {
		return results, nil
	}
	lastErr = fmt.Errorf("%v; searxng: %w", lastErr, err)

	return nil, fmt.Errorf("all search providers failed: %w", lastErr)
}

// SetGoogleCredentials sets the Google API credentials
func (s *FallbackSearch) SetGoogleCredentials(apiKey, searchID string) {
	s.google.SetCredentials(apiKey, searchID)
}

// DuckDuckGoSearch implements real web search using DuckDuckGo HTML
type DuckDuckGoSearch struct {
	client *http.Client
}

func NewDuckDuckGoSearch() *DuckDuckGoSearch {
	return &DuckDuckGoSearch{
		client: &http.Client{
			Timeout: 10000000000, // 10 seconds
		},
	}
}

func (s *DuckDuckGoSearch) Search(ctx context.Context, query string, maxResults int) ([]SearchResult, error) {
	// Build DuckDuckGo search URL
	searchURL := fmt.Sprintf("https://html.duckduckgo.com/html/?q=%s", url.QueryEscape(query))

	req, err := http.NewRequestWithContext(ctx, "GET", searchURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	// Set user agent to avoid being blocked
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36")

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to execute search: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	// Parse HTML to extract search results
	results := parseHTML(string(body), maxResults)

	if len(results) == 0 {
		return nil, fmt.Errorf("no search results found")
	}

	return results, nil
}

func parseHTML(html string, maxResults int) []SearchResult {
	var results []SearchResult

	// Try multiple patterns to match DuckDuckGo's HTML structure
	// Pattern 1: uddg parameter (DuckDuckGo redirect)
	linkRegex := regexp.MustCompile(`uddg=(https?://[^&"]+)`)

	linkMatches := linkRegex.FindAllStringSubmatch(html, -1)

	seen := make(map[string]bool)
	for _, match := range linkMatches {
		if len(results) >= maxResults {
			break
		}

		if len(match) < 2 {
			continue
		}

		resultURL, err := url.QueryUnescape(match[1])
		if err != nil {
			continue
		}

		resultURL = strings.TrimSpace(resultURL)

		// Skip invalid URLs and duplicates
		if !strings.HasPrefix(resultURL, "http") {
			continue
		}
		if strings.Contains(resultURL, "duckduckgo.com") {
			continue
		}
		if seen[resultURL] {
			continue
		}

		seen[resultURL] = true

		// Extract domain for title
		parsedURL, _ := url.Parse(resultURL)
		title := resultURL
		if parsedURL != nil {
			title = parsedURL.Host
		}

		results = append(results, SearchResult{
			URL:     resultURL,
			Title:   title,
			Snippet: "Search result from DuckDuckGo",
		})
	}

	return results
}

func cleanHTML(s string) string {
	// Remove HTML tags
	s = regexp.MustCompile(`<[^>]*>`).ReplaceAllString(s, "")
	// Decode HTML entities
	s = strings.ReplaceAll(s, "&amp;", "&")
	s = strings.ReplaceAll(s, "&lt;", "<")
	s = strings.ReplaceAll(s, "&gt;", ">")
	s = strings.ReplaceAll(s, "&quot;", "\"")
	s = strings.ReplaceAll(s, "&#39;", "'")
	s = strings.ReplaceAll(s, "&nbsp;", " ")
	// Trim whitespace
	return strings.TrimSpace(s)
}

// SearXNGSearch implements free web search using SearXNG public instances
// No API key required - completely free!
type SearXNGSearch struct {
	instances []string
	client    *http.Client
}

func NewSearXNGSearch() *SearXNGSearch {
	return &SearXNGSearch{
		// List of public SearXNG instances (will try in order if one fails)
		instances: []string{
			"https://search.sapti.me",
			"https://searx.tiekoetter.com",
			"https://search.bus-hit.me",
			"https://searx.be",
		},
		client: &http.Client{
			Timeout: 15000000000, // 15 seconds
		},
	}
}

type searxngResponse struct {
	Results []struct {
		Title   string `json:"title"`
		URL     string `json:"url"`
		Content string `json:"content"`
	} `json:"results"`
}

func (s *SearXNGSearch) Search(ctx context.Context, query string, maxResults int) ([]SearchResult, error) {
	var lastErr error

	// Try each instance until one works
	for _, instance := range s.instances {
		searchURL := fmt.Sprintf("%s/search?q=%s&format=json", instance, url.QueryEscape(query))

		req, err := http.NewRequestWithContext(ctx, "GET", searchURL, nil)
		if err != nil {
			lastErr = err
			continue
		}

		// Set headers
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36")

		resp, err := s.client.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("instance %s failed: %w", instance, err)
			continue
		}
		defer resp.Body.Close()

		if resp.StatusCode != 200 {
			body, _ := io.ReadAll(resp.Body)
			lastErr = fmt.Errorf("instance %s returned %d: %s", instance, resp.StatusCode, string(body))
			continue
		}

		var searchResp searxngResponse
		if err := json.NewDecoder(resp.Body).Decode(&searchResp); err != nil {
			lastErr = fmt.Errorf("instance %s decode error: %w", instance, err)
			continue
		}

		var results []SearchResult
		for i, item := range searchResp.Results {
			if i >= maxResults {
				break
			}

			// Skip invalid results
			if item.URL == "" || !strings.HasPrefix(item.URL, "http") {
				continue
			}

			results = append(results, SearchResult{
				URL:     item.URL,
				Title:   item.Title,
				Snippet: item.Content,
			})
		}

		if len(results) > 0 {
			// Success! Return results
			return results, nil
		}

		lastErr = fmt.Errorf("instance %s returned no results", instance)
	}

	// All instances failed
	if lastErr != nil {
		return nil, fmt.Errorf("all search instances failed, last error: %w", lastErr)
	}
	return nil, fmt.Errorf("no search results found")
}

// GoogleCustomSearch implements web search using Google Custom Search API
// Free tier: 100 queries/day (perfect for your needs!)
// Get API key at: https://developers.google.com/custom-search/v1/overview
type GoogleCustomSearch struct {
	apiKey   string
	searchID string
	client   *http.Client
}

func NewGoogleCustomSearch() *GoogleCustomSearch {
	// These will be loaded from environment variables
	return &GoogleCustomSearch{
		apiKey:   "", // Will be set from env in main.go
		searchID: "", // Will be set from env in main.go
		client: &http.Client{
			Timeout: 10000000000, // 10 seconds
		},
	}
}

type googleSearchResponse struct {
	Items []struct {
		Title   string `json:"title"`
		Link    string `json:"link"`
		Snippet string `json:"snippet"`
	} `json:"items"`
}

func (s *GoogleCustomSearch) Search(ctx context.Context, query string, maxResults int) ([]SearchResult, error) {
	if s.apiKey == "" || s.searchID == "" {
		return nil, fmt.Errorf("Google Custom Search not configured. Please set GOOGLE_API_KEY and GOOGLE_SEARCH_ID in your .env file.\n\nTo get free API credentials (100 queries/day):\n1. Go to https://developers.google.com/custom-search/v1/overview\n2. Click 'Get a Key' to create an API key\n3. Go to https://programmablesearchengine.google.com/controlpanel/create\n4. Create a search engine and copy the Search Engine ID")
	}

	// Build Google Custom Search API URL
	searchURL := fmt.Sprintf("https://www.googleapis.com/customsearch/v1?key=%s&cx=%s&q=%s&num=%d",
		s.apiKey, s.searchID, url.QueryEscape(query), maxResults)

	req, err := http.NewRequestWithContext(ctx, "GET", searchURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to execute search: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("unexpected status code: %d, body: %s", resp.StatusCode, string(body))
	}

	var searchResp googleSearchResponse
	if err := json.NewDecoder(resp.Body).Decode(&searchResp); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	var results []SearchResult
	for _, item := range searchResp.Items {
		results = append(results, SearchResult{
			URL:     item.Link,
			Title:   item.Title,
			Snippet: item.Snippet,
		})
	}

	if len(results) == 0 {
		return nil, fmt.Errorf("no search results found")
	}

	return results, nil
}

// SetCredentials allows setting API credentials after initialization
func (s *GoogleCustomSearch) SetCredentials(apiKey, searchID string) {
	s.apiKey = apiKey
	s.searchID = searchID
}
