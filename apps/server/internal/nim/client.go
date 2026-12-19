package nim

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	DefaultBaseURL  = "https://integrate.api.nvidia.com/v1"
	healthBaseURL   = "https://health.api.nvidia.com/v1" // BioNeMo / drug-discovery models
	aiBaseURL       = "https://ai.api.nvidia.com/v1"     // genai (image) and cv models
	nvcfStatusURL   = "https://api.nvcf.nvidia.com/v2/nvcf/pexec/status/"
	maxPollDuration = 10 * time.Minute
)

// Client calls NVIDIA's hosted NIM REST APIs with a build.nvidia.com key
// (nvapi-...). Every call — including failures — is archived.
type Client struct {
	apiKey  string
	baseURL string
	http    *http.Client
	archive *Archive
}

func NewClient(apiKey, baseURL string, archive *Archive) *Client {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &Client{
		apiKey:  apiKey,
		baseURL: strings.TrimSuffix(baseURL, "/"),
		http: &http.Client{
			Timeout:   5 * time.Minute,
			Transport: &retryTransport{base: http.DefaultTransport, retries: 3},
		},
		archive: archive,
	}
}

func (c *Client) Configured() bool { return c != nil && c.apiKey != "" }

// Result is the raw outcome of a NIM call.
type Result struct {
	Status      int             `json:"status"`
	ContentType string          `json:"content_type"`
	Body        json.RawMessage `json:"body,omitempty"`  // set for JSON responses
	Media       []byte          `json:"media,omitempty"` // set for binary responses (base64 in JSON)
}

// Invoke POSTs payload to any NIM endpoint. endpoint may be:
//   - a full https URL on an nvidia.com host,
//   - "biology/<org>/<model>/..."  → health.api.nvidia.com (MolMIM, DiffDock, ESMFold, GenMol, ...),
//   - "genai/..." or "cv/..."      → ai.api.nvidia.com,
//   - anything else                → the OpenAI-compatible base URL (e.g. "chat/completions").
func (c *Client) Invoke(ctx context.Context, endpoint string, payload json.RawMessage) (*Result, error) {
	u, err := c.resolve(endpoint)
	if err != nil {
		return nil, err
	}
	return c.do(ctx, http.MethodPost, u, payload)
}

// Chat sends a raw OpenAI-style chat completion body.
func (c *Client) Chat(ctx context.Context, body json.RawMessage) (*Result, error) {
	return c.do(ctx, http.MethodPost, c.baseURL+"/chat/completions", body)
}

// Embed returns one vector per input. inputType is "query" or "passage" for
// NVIDIA's retrieval embedders (e.g. nvidia/nv-embedqa-e5-v5); pass "" for
// models that don't take it.
func (c *Client) Embed(ctx context.Context, model string, inputs []string, inputType string) ([][]float32, error) {
	req := map[string]any{"model": model, "input": inputs, "encoding_format": "float"}
	if inputType != "" {
		req["input_type"] = inputType
		req["truncate"] = "END"
	}
	body, _ := json.Marshal(req)
	res, err := c.do(ctx, http.MethodPost, c.baseURL+"/embeddings", body)
	if err != nil {
		return nil, err
	}
	var out struct {
		Data []struct {
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(res.Body, &out); err != nil {
		return nil, fmt.Errorf("decode embeddings: %w", err)
	}
	vecs := make([][]float32, len(out.Data))
	for i, d := range out.Data {
		vecs[i] = d.Embedding
	}
	return vecs, nil
}

// Models lists the model IDs available on the OpenAI-compatible endpoint.
func (c *Client) Models(ctx context.Context) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("nim models: status %d: %s", resp.StatusCode, b)
	}
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	ids := make([]string, len(out.Data))
	for i, m := range out.Data {
		ids[i] = m.ID
	}
	return ids, nil
}

func (c *Client) resolve(endpoint string) (string, error) {
	if strings.HasPrefix(endpoint, "https://") {
		u, err := url.Parse(endpoint)
		if err != nil {
			return "", err
		}
		// Never send the API key anywhere but NVIDIA.
		if !strings.HasSuffix(u.Hostname(), ".nvidia.com") {
			return "", fmt.Errorf("nim: refusing to call non-NVIDIA host %q", u.Hostname())
		}
		return endpoint, nil
	}
	if strings.Contains(endpoint, "://") {
		return "", fmt.Errorf("nim: endpoint must be https")
	}
	p := strings.TrimPrefix(strings.TrimPrefix(endpoint, "/"), "v1/")
	switch {
	case strings.HasPrefix(p, "biology/"):
		return healthBaseURL + "/" + p, nil
	case strings.HasPrefix(p, "genai/"), strings.HasPrefix(p, "cv/"):
		return aiBaseURL + "/" + p, nil
	default:
		return c.baseURL + "/" + p, nil
	}
}

// do performs the request, follows NVCF's async protocol (202 + NVCF-REQID →
// poll the status endpoint) and archives the final outcome as one call.
func (c *Client) do(ctx context.Context, method, endpoint string, payload []byte) (*Result, error) {
	if !c.Configured() {
		return nil, fmt.Errorf("nim: NVIDIA_API_KEY not set")
	}
	u, _ := url.Parse(endpoint)
	call := Call{
		Kind:     kindForPath(u.Path),
		Model:    modelFrom(payload, u.Path),
		Endpoint: endpoint,
		Request:  payload,
	}
	start := time.Now()
	res, err := c.doWithPolling(ctx, method, endpoint, payload)
	call.Latency = time.Since(start)
	call.Err = err
	if res != nil {
		call.Status = res.Status
		call.Response = res.Body
		call.Media, call.MediaType = res.Media, res.ContentType
	}
	c.archive.Record(ctx, call)
	return res, err
}

func (c *Client) doWithPolling(ctx context.Context, method, endpoint string, payload []byte) (*Result, error) {
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("NVCF-POLL-SECONDS", "5")
	resp, err := c.send(req)
	if err != nil {
		return nil, err
	}

	deadline := time.Now().Add(maxPollDuration)
	for resp.StatusCode == http.StatusAccepted {
		reqID := resp.Header.Get("NVCF-REQID")
		resp.Body.Close()
		if reqID == "" {
			return nil, fmt.Errorf("nim: 202 Accepted without NVCF-REQID")
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("nim: request %s still pending after %s", reqID, maxPollDuration)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
		poll, err := http.NewRequestWithContext(ctx, http.MethodGet, nvcfStatusURL+reqID, nil)
		if err != nil {
			return nil, err
		}
		poll.Header.Set("NVCF-POLL-SECONDS", "5")
		if resp, err = c.send(poll); err != nil {
			return nil, err
		}
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxMediaBytes))
	if err != nil {
		return nil, fmt.Errorf("nim: read response: %w", err)
	}
	res := &Result{Status: resp.StatusCode, ContentType: resp.Header.Get("Content-Type")}
	if isTextual(res.ContentType) && json.Valid(data) {
		res.Body = data
	} else if isTextual(res.ContentType) {
		res.Body, _ = json.Marshal(string(data))
	} else {
		res.Media = data // e.g. application/zip from some biology/image models
	}
	if resp.StatusCode >= 400 {
		return res, fmt.Errorf("nim: %s returned status %d: %s", endpoint, resp.StatusCode, truncate(string(data), 500))
	}
	return res, nil
}

func (c *Client) send(req *http.Request) (*http.Response, error) {
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	return c.http.Do(req)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// Complete runs one system+user chat completion on model and returns the text.
func (c *Client) Complete(ctx context.Context, model, system, user string) (string, error) {
	body, _ := json.Marshal(map[string]any{
		"model":       model,
		"temperature": 0.1,
		"max_tokens":  2048,
		// Nemotron is a reasoning model: without this it spends the budget
		// thinking, returns empty content and times out on long prompts.
		"chat_template_kwargs": map[string]any{"enable_thinking": false},
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": user},
		},
	})
	res, err := c.Chat(ctx, body)
	if err != nil {
		return "", err
	}
	if res.Status < 200 || res.Status >= 300 {
		return "", fmt.Errorf("nim chat: status %d", res.Status)
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(res.Body, &out); err != nil || len(out.Choices) == 0 {
		return "", fmt.Errorf("nim chat: unreadable reply")
	}
	return out.Choices[0].Message.Content, nil
}
