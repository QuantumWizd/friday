package tools

import (
	"net/url"
	"testing"

	"github.com/raghulr/voice-research-assistant/internal/config"
)

func TestHTTPFetcher_validateURL(t *testing.T) {
	cfg := &config.SecurityConfig{
		MaxFetchSizeMB: 2,
		MaxFetchCount:  5,
		AllowedDomains: []string{"example.com"},
	}
	fetcher := NewHTTPFetcher(cfg)

	tests := []struct {
		name    string
		url     string
		wantErr bool
	}{
		{
			name:    "valid http url",
			url:     "http://example.com/page",
			wantErr: false,
		},
		{
			name:    "valid https url",
			url:     "https://example.com/page",
			wantErr: false,
		},
		{
			name:    "invalid scheme",
			url:     "ftp://example.com/file",
			wantErr: true,
		},
		{
			name:    "private IP - loopback",
			url:     "http://127.0.0.1/test",
			wantErr: true,
		},
		{
			name:    "private IP - 10.x",
			url:     "http://10.0.0.1/test",
			wantErr: true,
		},
		{
			name:    "private IP - 192.168",
			url:     "http://192.168.1.1/test",
			wantErr: true,
		},
		{
			name:    "domain not in allowlist",
			url:     "https://notallowed.com/page",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := fetcher.validateURL(mustParseURL(t, tt.url))
			if (err != nil) != tt.wantErr {
				t.Errorf("validateURL() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestHTTPFetcher_isPrivateIP(t *testing.T) {
	cfg := &config.SecurityConfig{
		MaxFetchSizeMB: 2,
		MaxFetchCount:  5,
	}
	fetcher := NewHTTPFetcher(cfg)

	tests := []struct {
		name string
		host string
		want bool
	}{
		{"localhost", "127.0.0.1", true},
		{"private 10.x", "10.0.0.1", true},
		{"private 192.168", "192.168.1.1", true},
		{"private 172.16", "172.16.0.1", true},
		{"public IP", "8.8.8.8", false},
		{"localhost hostname", "localhost", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := fetcher.isPrivateIP(tt.host); got != tt.want {
				t.Errorf("isPrivateIP() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSanitizeHTML(t *testing.T) {
	tests := []struct {
		name        string
		html        string
		wantTitle   string
		wantContent bool
	}{
		{
			name:        "basic html",
			html:        "<html><head><title>Test Page</title></head><body>Hello World</body></html>",
			wantTitle:   "Test Page",
			wantContent: true,
		},
		{
			name:        "html with script",
			html:        "<html><body><script>alert('xss')</script>Content</body></html>",
			wantTitle:   "",
			wantContent: true,
		},
		{
			name:        "html with style",
			html:        "<html><body><style>body{color:red}</style>Content</body></html>",
			wantTitle:   "",
			wantContent: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			title, content := sanitizeHTML(tt.html)
			if title != tt.wantTitle {
				t.Errorf("sanitizeHTML() title = %v, want %v", title, tt.wantTitle)
			}
			if (len(content) > 0) != tt.wantContent {
				t.Errorf("sanitizeHTML() content present = %v, want %v", len(content) > 0, tt.wantContent)
			}
		})
	}
}

func mustParseURL(t *testing.T, urlStr string) *url.URL {
	u, err := url.Parse(urlStr)
	if err != nil {
		t.Fatalf("failed to parse URL %s: %v", urlStr, err)
	}
	return u
}
