package stocks

import (
	"context"
	"encoding/xml"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Headline is one news item about a stock.
type Headline struct {
	Title     string    `json:"title"`
	URL       string    `json:"url"`
	Source    string    `json:"source"`
	Published time.Time `json:"published"`
}

// NewsFetcher pulls recent stock headlines from Google News' free RSS search
// (Indian edition) — no API key needed.
type NewsFetcher struct {
	http *http.Client
}

func NewNewsFetcher() *NewsFetcher {
	return &NewsFetcher{http: &http.Client{Timeout: 12 * time.Second}}
}

var tagRe = regexp.MustCompile(`<[^>]+>`)

// Fetch returns up to n headlines from the last `days` days about the company.
func (f *NewsFetcher) Fetch(ctx context.Context, symbol, name string, days, n int) ([]Headline, error) {
	q := fmt.Sprintf(`"%s" OR "%s share" stock when:%dd`, name, symbol, days)
	if name == "" || strings.EqualFold(name, symbol) {
		q = fmt.Sprintf(`"%s share" OR "%s stock" when:%dd`, symbol, symbol, days)
	}
	u := "https://news.google.com/rss/search?hl=en-IN&gl=IN&ceid=IN:en&q=" + url.QueryEscape(q)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Friday Stock Analyzer)")
	resp, err := f.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("news: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("news: HTTP %d", resp.StatusCode)
	}
	var feed struct {
		Items []struct {
			Title   string `xml:"title"`
			Link    string `xml:"link"`
			PubDate string `xml:"pubDate"`
			Source  string `xml:"source"`
		} `xml:"channel>item"`
	}
	if err := xml.NewDecoder(resp.Body).Decode(&feed); err != nil {
		return nil, fmt.Errorf("news decode: %w", err)
	}
	seen := map[string]bool{}
	out := make([]Headline, 0, n)
	for _, it := range feed.Items {
		title := strings.TrimSpace(html.UnescapeString(tagRe.ReplaceAllString(it.Title, "")))
		src := strings.TrimSpace(it.Source)
		// Google appends " - Source" to titles.
		if src != "" {
			title = strings.TrimSuffix(title, " - "+src)
		}
		key := strings.ToLower(title)
		if title == "" || seen[key] {
			continue
		}
		seen[key] = true
		pub, _ := time.Parse(time.RFC1123, it.PubDate)
		if pub.IsZero() {
			pub, _ = time.Parse(time.RFC1123Z, it.PubDate)
		}
		out = append(out, Headline{Title: title, URL: strings.TrimSpace(it.Link), Source: src, Published: pub})
		if len(out) >= n {
			break
		}
	}
	return out, nil
}
