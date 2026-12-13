package nim

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestPCMToWAVRoundTrip(t *testing.T) {
	pcm := []byte{1, 2, 3, 4, 5, 6}
	rate, got, err := parseWAV(pcmToWAV(pcm, 22050))
	if err != nil {
		t.Fatal(err)
	}
	if rate != 22050 || !bytes.Equal(got, pcm) {
		t.Fatalf("got rate=%d pcm=%v", rate, got)
	}
}

func TestParseWAVRejectsGarbage(t *testing.T) {
	if _, _, err := parseWAV([]byte("not a wav file at all")); err == nil {
		t.Fatal("expected error")
	}
}

func TestResolve(t *testing.T) {
	c := NewClient("k", "", nil)
	cases := map[string]string{
		"biology/nvidia/molmim/generate":     "https://health.api.nvidia.com/v1/biology/nvidia/molmim/generate",
		"/v1/biology/mit/diffdock":           "https://health.api.nvidia.com/v1/biology/mit/diffdock",
		"genai/stabilityai/sdxl":             "https://ai.api.nvidia.com/v1/genai/stabilityai/sdxl",
		"chat/completions":                   "https://integrate.api.nvidia.com/v1/chat/completions",
		"https://health.api.nvidia.com/v1/x": "https://health.api.nvidia.com/v1/x",
	}
	for in, want := range cases {
		got, err := c.resolve(in)
		if err != nil || got != want {
			t.Errorf("resolve(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"https://evil.com/x", "https://nvidia.com.evil.com/x", "http://integrate.api.nvidia.com/v1/x"} {
		if _, err := c.resolve(bad); err == nil {
			t.Errorf("resolve(%q) should be refused", bad)
		}
	}
}

func TestModelFrom(t *testing.T) {
	if m := modelFrom([]byte(`{"model":"meta/llama-3.3-70b-instruct"}`), "/v1/chat/completions"); m != "meta/llama-3.3-70b-instruct" {
		t.Errorf("got %q", m)
	}
	if m := modelFrom([]byte(`{"smi":"CCO"}`), "/v1/biology/nvidia/molmim/generate"); m != "nvidia/molmim" {
		t.Errorf("got %q", m)
	}
}

func TestRetryTransportRetries429(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"a":1}` {
			t.Errorf("retry lost request body: %q", body)
		}
		if hits.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	client := &http.Client{Transport: &retryTransport{base: http.DefaultTransport, retries: 2}}
	resp, err := client.Post(srv.URL, "application/json", strings.NewReader(`{"a":1}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || hits.Load() != 2 {
		t.Fatalf("status=%d hits=%d", resp.StatusCode, hits.Load())
	}
}

func TestTeeBodyReportsFullBodyOnce(t *testing.T) {
	var calls int
	var got []byte
	b := &teeBody{
		rc:          io.NopCloser(strings.NewReader(`{"choices":[]}`)),
		contentType: "application/json",
		onClose:     func(body []byte, _ string) { calls++; got = append([]byte(nil), body...) },
	}
	io.ReadAll(b)
	b.Close()
	b.Close()
	if calls != 1 || !json.Valid(got) {
		t.Fatalf("calls=%d body=%q", calls, got)
	}
}

func TestAsJSON(t *testing.T) {
	if got := string(asJSON([]byte(`{"a":"x\u0000y"}`))); got != `{"a":"xy"}` {
		t.Errorf("NUL not stripped: %s", got)
	}
	if got := string(asJSON([]byte("plain text"))); got != `"plain text"` {
		t.Errorf("text not wrapped: %s", got)
	}
	if asJSON(nil) != nil {
		t.Error("empty should be NULL")
	}
}
