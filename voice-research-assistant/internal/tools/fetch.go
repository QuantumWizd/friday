package tools

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/raghulr/voice-research-assistant/internal/config"
)

type HTTPFetcher struct {
	client         *http.Client
	maxBytes       int64
	allowedDomains []string
}

func NewHTTPFetcher(cfg *config.SecurityConfig) *HTTPFetcher {
	return &HTTPFetcher{
		client: &http.Client{
			Timeout: cfg.HTTPTimeout,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 10 {
					return fmt.Errorf("too many redirects")
				}
				return nil
			},
		},
		maxBytes:       int64(cfg.MaxFetchSizeMB * 1024 * 1024),
		allowedDomains: cfg.AllowedDomains,
	}
}

func (f *HTTPFetcher) Fetch(ctx context.Context, urlStr string) (*FetchResult, error) {
	parsedURL, err := url.Parse(urlStr)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}

	if err := f.validateURL(parsedURL); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("User-Agent", "VoiceResearchAssistant/1.0")

	resp, err := f.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch URL: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	limitedReader := io.LimitReader(resp.Body, f.maxBytes)
	body, err := io.ReadAll(limitedReader)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}

	title, content := sanitizeHTML(string(body))

	return &FetchResult{
		URL:     urlStr,
		Title:   title,
		Content: content,
	}, nil
}

func (f *HTTPFetcher) validateURL(u *url.URL) error {
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("unsupported URL scheme: %s", u.Scheme)
	}

	host := u.Hostname()
	if f.isPrivateIP(host) {
		return fmt.Errorf("access to private IPs is forbidden (SSRF protection)")
	}

	if len(f.allowedDomains) > 0 {
		allowed := false
		for _, domain := range f.allowedDomains {
			if strings.HasSuffix(host, domain) {
				allowed = true
				break
			}
		}
		if !allowed {
			return fmt.Errorf("domain not in allowlist: %s", host)
		}
	}

	return nil
}

func (f *HTTPFetcher) isPrivateIP(host string) bool {
	ip := net.ParseIP(host)
	if ip == nil {
		ips, err := net.LookupIP(host)
		if err != nil || len(ips) == 0 {
			return false
		}
		ip = ips[0]
	}

	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return true
	}

	return false
}

func sanitizeHTML(html string) (title, content string) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		return "", ""
	}

	doc.Find("script, style, noscript, iframe").Remove()

	title = strings.TrimSpace(doc.Find("title").First().Text())

	var textBuilder strings.Builder
	doc.Find("body").Each(func(i int, s *goquery.Selection) {
		text := s.Text()
		text = strings.Join(strings.Fields(text), " ")
		textBuilder.WriteString(text)
	})

	content = textBuilder.String()
	if len(content) > 50000 {
		content = content[:50000]
	}

	return title, content
}
