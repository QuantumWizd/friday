package middleware

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func newTestAuth(t *testing.T) (*Auth, http.Handler) {
	t.Setenv("FRIDAY_PASSWORD", "hunter2")
	a := NewAuth()
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	mux := http.NewServeMux()
	mux.HandleFunc("/login", a.Login)
	mux.Handle("/", CapturePeerAddr(a.Middleware(LocalOrAuth(ok))))
	return a, mux
}

func TestAuthGate(t *testing.T) {
	a, h := newTestAuth(t)

	// no cookie: API call -> 401, page -> redirect to /login
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/x", nil))
	if rec.Code != 401 {
		t.Fatalf("api without session: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/stocks", nil)
	req.Header.Set("Accept", "text/html")
	h.ServeHTTP(rec, req)
	if rec.Code != 302 || !strings.HasPrefix(rec.Header().Get("Location"), "/login?next=") {
		t.Fatalf("page without session: %d %s", rec.Code, rec.Header().Get("Location"))
	}

	// wrong password
	form := url.Values{"password": {"nope"}}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	h.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatalf("wrong password: %d", rec.Code)
	}

	// right password sets a cookie that works; public (non-loopback) peer
	form = url.Values{"password": {"hunter2"}, "next": {"//evil.com"}}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	h.ServeHTTP(rec, req)
	if rec.Code != 303 || rec.Header().Get("Location") != "/" {
		t.Fatalf("login: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	cookie := rec.Result().Cookies()[0]
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookie flags: %+v", cookie)
	}

	call := func(local bool) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/v1/stocks/account/status", nil)
		req.RemoteAddr = "203.0.113.9:1234"
		req.Host = "app.example.com"
		req.AddCookie(cookie)
		if local {
			req.Header.Set("X-Friday-Local", "1")
		}
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if c := call(true); c != 200 {
		t.Fatalf("authed with header: %d", c)
	}
	if c := call(false); c != 403 {
		t.Fatalf("authed without X-Friday-Local must be refused (CSRF): %d", c)
	}

	// tampered / expired tokens
	if a.valid(cookie.Value + "x") {
		t.Fatal("tampered token accepted")
	}
	if a.valid(a.sign(time.Now().Add(-time.Minute).Unix())) {
		t.Fatal("expired token accepted")
	}
}

func TestAuthDisabledWithoutPassword(t *testing.T) {
	t.Setenv("FRIDAY_PASSWORD", "")
	a := NewAuth()
	called := false
	h := a.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	if !called {
		t.Fatal("gate should be a no-op without FRIDAY_PASSWORD")
	}
}
