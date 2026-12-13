package news

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

type Story struct {
	Title     string    `json:"title"`
	URL       string    `json:"url"`
	Source    string    `json:"source"`
	Score     int       `json:"score,omitempty"`
	Published time.Time `json:"published"`
}

// rssItem is used for XML parsing
type rssItem struct {
	Title   string `xml:"title"`
	Link    string `xml:"link"`
	PubDate string `xml:"pubDate"`
}

type rssFeed struct {
	Items []rssItem `xml:"channel>item"`
}

type Client struct {
	feeds  []string
	http   *http.Client
}

// New creates a news client. Feeds are read from NEWS_FEEDS env var
// (comma-separated RSS URLs). Defaults to HackerNews top stories.
func New() *Client {
	feeds := []string{"https://news.ycombinator.com/rss"}
	if env := os.Getenv("NEWS_FEEDS"); env != "" {
		custom := strings.Split(env, ",")
		for i := range custom {
			custom[i] = strings.TrimSpace(custom[i])
		}
		feeds = custom
	}
	return &Client{
		feeds: feeds,
		http:  &http.Client{Timeout: 10 * time.Second},
	}
}

// TopStories fetches the top N headlines across all configured feeds.
func (c *Client) TopStories(ctx context.Context, n int) ([]Story, error) {
	var all []Story
	for _, feed := range c.feeds {
		stories, err := c.fetchRSS(ctx, feed, n)
		if err != nil {
			continue
		}
		all = append(all, stories...)
		if len(all) >= n {
			break
		}
	}
	if len(all) == 0 {
		return nil, fmt.Errorf("no stories fetched")
	}
	if len(all) > n {
		all = all[:n]
	}
	return all, nil
}

func (c *Client) fetchRSS(ctx context.Context, feedURL string, max int) ([]Story, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feedURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Friday-Voice-Assistant/1.0")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var feed rssFeed
	if err := xml.NewDecoder(resp.Body).Decode(&feed); err != nil {
		return nil, fmt.Errorf("rss decode: %w", err)
	}

	source := sourceName(feedURL)
	stories := make([]Story, 0, len(feed.Items))
	for i, item := range feed.Items {
		if i >= max {
			break
		}
		title := strings.TrimSpace(item.Title)
		link  := strings.TrimSpace(item.Link)
		if title == "" {
			continue
		}
		pub, _ := time.Parse(time.RFC1123, item.PubDate)
		if pub.IsZero() {
			pub, _ = time.Parse(time.RFC1123Z, item.PubDate)
		}
		stories = append(stories, Story{
			Title:     title,
			URL:       link,
			Source:    source,
			Published: pub,
		})
	}
	return stories, nil
}

func sourceName(feedURL string) string {
	switch {
	case strings.Contains(feedURL, "ycombinator"):
		return "HackerNews"
	case strings.Contains(feedURL, "bbc"):
		return "BBC"
	case strings.Contains(feedURL, "techcrunch"):
		return "TechCrunch"
	case strings.Contains(feedURL, "theverge"):
		return "The Verge"
	default:
		// Use domain as source name
		u := feedURL
		if idx := strings.Index(u, "://"); idx != -1 {
			u = u[idx+3:]
		}
		if idx := strings.Index(u, "/"); idx != -1 {
			u = u[:idx]
		}
		return strings.TrimPrefix(u, "www.")
	}
}
