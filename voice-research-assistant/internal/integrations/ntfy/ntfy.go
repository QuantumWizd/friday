// Package ntfy sends push notifications via ntfy.sh — used to reach the user
// outside the browser (e.g. "your BRD is ready") when nothing guarantees the
// voice UI tab is even open. No account or API key needed: the topic name is
// the shared secret, and the user subscribes to it once in the ntfy app.
package ntfy

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type Client struct {
	Topic string
	http  *http.Client
}

func New(topic string) *Client {
	return &Client{
		Topic: topic,
		http:  &http.Client{Timeout: 10 * time.Second},
	}
}

func (c *Client) IsConfigured() bool {
	return c != nil && c.Topic != ""
}

// Notify posts a push notification to the configured ntfy.sh topic.
func (c *Client) Notify(ctx context.Context, title, message string) error {
	if !c.IsConfigured() {
		return nil
	}
	url := "https://ntfy.sh/" + c.Topic
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(message))
	if err != nil {
		return fmt.Errorf("ntfy: build request: %w", err)
	}
	req.Header.Set("Title", title)
	req.Header.Set("Tags", "white_check_mark")

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("ntfy: send: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("ntfy: unexpected status %d", resp.StatusCode)
	}
	return nil
}
