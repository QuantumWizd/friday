package stocks

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// IntradayCandles returns today's candles for a symbol at the given interval in
// minutes (1, 3, 5, 15, 30), oldest first. Empty outside market days.
func (s *Service) IntradayCandles(ctx context.Context, symbol string, minutes int) ([]Candle, error) {
	in, err := s.resolve(symbol)
	if err != nil {
		return nil, err
	}
	return s.Upstox.fetch(ctx, fmt.Sprintf("/v3/historical-candle/intraday/%s/minutes/%d", url.PathEscape(in.Key), minutes))
}

// Complete is a plain chat completion (JSON mode) returning the raw content.
// Used by the intraday trader, which has its own prompt and output format.
func (a *Analyst) Complete(ctx context.Context, system, user string) (string, error) {
	if !a.Configured() {
		return "", fmt.Errorf("GROQ_API_KEY is not set")
	}
	body, _ := json.Marshal(map[string]any{
		"model": a.model,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": user},
		},
		"temperature":     0.1,
		"response_format": map[string]string{"type": "json_object"},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.groq.com/openai/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+a.apiKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("groq: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode != 200 {
		msg := string(raw)
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return "", fmt.Errorf("groq HTTP %d: %s", resp.StatusCode, msg)
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Choices) == 0 {
		return "", fmt.Errorf("groq: unexpected response")
	}
	c := strings.TrimSpace(out.Choices[0].Message.Content)
	if i := strings.Index(c, "{"); i > 0 {
		c = c[i:]
	}
	if j := strings.LastIndex(c, "}"); j >= 0 && j < len(c)-1 {
		c = c[:j+1]
	}
	return c, nil
}
