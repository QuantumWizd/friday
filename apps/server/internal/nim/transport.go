package nim

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// retryTransport retries requests the free tier rejects with 429 (the ~40
// requests/minute account limit) or a transient 502/503/504, honouring
// Retry-After when present.
type retryTransport struct {
	base    http.RoundTripper
	retries int
}

func (t *retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	for attempt := 0; ; attempt++ {
		resp, err := t.base.RoundTrip(req)
		if err != nil || attempt >= t.retries || !retryable(resp.StatusCode) || (req.Body != nil && req.GetBody == nil) {
			return resp, err
		}
		wait := backoff(resp, attempt)
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()

		select {
		case <-req.Context().Done():
			return nil, req.Context().Err()
		case <-time.After(wait):
		}
		if req.GetBody != nil {
			body, err := req.GetBody()
			if err != nil {
				return nil, err
			}
			req = req.Clone(req.Context())
			req.Body = body
		}
	}
}

func retryable(status int) bool {
	return status == http.StatusTooManyRequests || status == http.StatusBadGateway ||
		status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout
}

func backoff(resp *http.Response, attempt int) time.Duration {
	if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 && s <= 60 {
		return time.Duration(s) * time.Second
	}
	return time.Duration(2<<attempt) * time.Second // 2s, 4s, 8s
}

// recordingTransport archives every request/response that passes through it.
// The response body is tee'd as the caller reads it (so streaming responses
// keep streaming) and archived once the caller closes it.
type recordingTransport struct {
	base    http.RoundTripper
	archive *Archive
}

func (t *recordingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var reqBody []byte
	if req.Body != nil && req.GetBody != nil {
		if rc, err := req.GetBody(); err == nil {
			reqBody, _ = io.ReadAll(rc)
			rc.Close()
		}
	}

	start := time.Now()
	resp, err := t.base.RoundTrip(req)
	call := Call{
		Kind:     kindForPath(req.URL.Path),
		Model:    modelFrom(reqBody, req.URL.Path),
		Endpoint: req.URL.String(),
		Request:  reqBody,
	}
	if err != nil {
		call.Latency = time.Since(start)
		call.Err = err
		t.archive.Record(req.Context(), call)
		return resp, err
	}
	call.Status = resp.StatusCode
	resp.Body = &teeBody{
		rc:          resp.Body,
		contentType: resp.Header.Get("Content-Type"),
		onClose: func(body []byte, contentType string) {
			call.Latency = time.Since(start)
			if isTextual(contentType) {
				call.Response = body
			} else {
				call.Media, call.MediaType = body, contentType
			}
			t.archive.Record(req.Context(), call)
		},
	}
	return resp, nil
}

type teeBody struct {
	rc          io.ReadCloser
	buf         bytes.Buffer
	contentType string
	onClose     func([]byte, string)
	once        sync.Once
}

func (b *teeBody) Read(p []byte) (int, error) {
	n, err := b.rc.Read(p)
	if n > 0 && b.buf.Len() < maxMediaBytes {
		b.buf.Write(p[:n])
	}
	return n, err
}

func (b *teeBody) Close() error {
	err := b.rc.Close()
	b.once.Do(func() { b.onClose(b.buf.Bytes(), b.contentType) })
	return err
}

func isTextual(contentType string) bool {
	ct := strings.ToLower(contentType)
	return ct == "" || strings.Contains(ct, "json") || strings.HasPrefix(ct, "text/")
}

// kindForPath classifies a NIM endpoint for the nim_calls.kind column.
func kindForPath(path string) string {
	switch {
	case strings.HasSuffix(path, "/chat/completions"), strings.HasSuffix(path, "/completions"):
		return "chat"
	case strings.HasSuffix(path, "/embeddings"):
		return "embedding"
	case strings.Contains(path, "/ranking"), strings.Contains(path, "/reranking"):
		return "rerank"
	case strings.Contains(path, "/biology/"):
		return "biology"
	case strings.Contains(path, "/genai/"), strings.Contains(path, "/images/"):
		return "image"
	default:
		return "other"
	}
}

// modelFrom pulls the model name from an OpenAI-style request body, falling
// back to the "<org>/<model>" segment of path-addressed endpoints such as
// /v1/biology/nvidia/molmim/generate.
func modelFrom(body []byte, path string) string {
	var m struct {
		Model string `json:"model"`
	}
	if json.Unmarshal(body, &m) == nil && m.Model != "" {
		return m.Model
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	for i, p := range parts {
		if (p == "biology" || p == "genai" || p == "cv") && i+2 < len(parts) {
			return parts[i+1] + "/" + parts[i+2]
		}
	}
	return ""
}

// NewHTTPClient returns an http.Client that retries rate-limited calls and
// archives every request/response. Hand it to any OpenAI-compatible client
// pointed at integrate.api.nvidia.com and all of its traffic gets saved.
func NewHTTPClient(archive *Archive, timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &recordingTransport{
			base:    &retryTransport{base: http.DefaultTransport, retries: 3},
			archive: archive,
		},
	}
}
