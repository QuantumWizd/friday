package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	chimw "github.com/go-chi/chi/v5/middleware"
)

func TestLocalOnly(t *testing.T) {
	h := CapturePeerAddr(chimw.RealIP(LocalOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))))

	cases := []struct {
		name, peer, host, xff string
		header                bool
		want                  int
	}{
		{"local browser", "127.0.0.1:5000", "localhost:8081", "", true, 200},
		{"ipv6 loopback", "[::1]:5000", "[::1]:8081", "", true, 200},
		{"missing custom header (cross-site form)", "127.0.0.1:5000", "localhost:8081", "", false, 403},
		{"LAN device", "192.168.1.20:5000", "192.168.1.5:8081", "", true, 403},
		{"LAN device spoofing X-Forwarded-For", "192.168.1.20:5000", "localhost:8081", "127.0.0.1", true, 403},
		{"DNS rebinding host", "127.0.0.1:5000", "evil.example:8081", "", true, 403},
	}
	for _, c := range cases {
		req := httptest.NewRequest(http.MethodGet, "/v1/code/browse", nil)
		req.RemoteAddr, req.Host = c.peer, c.host
		if c.xff != "" {
			req.Header.Set("X-Forwarded-For", c.xff)
		}
		if c.header {
			req.Header.Set("X-Friday-Local", "1")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s: got %d, want %d", c.name, rec.Code, c.want)
		}
	}
}
