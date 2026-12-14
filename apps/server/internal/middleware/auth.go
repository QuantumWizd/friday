package middleware

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"html"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const authedKey contextKey = "authed"

const (
	sessionCookie   = "friday_session"
	sessionLifetime = 30 * 24 * time.Hour
	maxFailsPerIP   = 5
	ipLockout       = 10 * time.Minute
	maxFailsGlobal  = 60 // per hour, across all IPs
)

// Auth is an optional single-user password gate for public deployments.
//
// It is off unless FRIDAY_PASSWORD is set, so local development and the
// docker-compose setup behave exactly as before. When on, every request
// except /login, /logout and /health needs a signed session cookie. A valid
// session also unlocks the portfolio and paper-trading endpoints that are
// otherwise localhost-only (see LocalOrAuth) — but never the coding agent,
// which runs shell commands and stays localhost-only.
type Auth struct {
	password string
	key      []byte

	mu          sync.Mutex
	fails       map[string]*failState
	globalFails []time.Time
}

type failState struct {
	n           int
	lockedUntil time.Time
}

// NewAuth reads FRIDAY_PASSWORD (and optional FRIDAY_SESSION_SECRET).
func NewAuth() *Auth {
	pw := os.Getenv("FRIDAY_PASSWORD")
	sum := sha256.Sum256([]byte("friday-session|" + pw + "|" + os.Getenv("FRIDAY_SESSION_SECRET")))
	return &Auth{password: pw, key: sum[:], fails: map[string]*failState{}}
}

func (a *Auth) Enabled() bool { return a != nil && a.password != "" }

// IsAuthed reports whether the request carried a valid session.
func IsAuthed(ctx context.Context) bool {
	v, _ := ctx.Value(authedKey).(bool)
	return v
}

func (a *Auth) sign(exp int64) string {
	s := strconv.FormatInt(exp, 10)
	m := hmac.New(sha256.New, a.key)
	m.Write([]byte(s))
	return s + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (a *Auth) valid(token string) bool {
	i := strings.IndexByte(token, '.')
	if i <= 0 {
		return false
	}
	exp, err := strconv.ParseInt(token[:i], 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	return hmac.Equal([]byte(token), []byte(a.sign(exp)))
}

func (a *Auth) authed(r *http.Request) bool {
	c, err := r.Cookie(sessionCookie)
	return err == nil && a.valid(c.Value)
}

// Middleware enforces the gate and tags authenticated requests.
func (a *Auth) Middleware(next http.Handler) http.Handler {
	if !a.Enabled() {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login", "/logout", "/health", "/webhooks/whatsapp":
			next.ServeHTTP(w, r)
			return
		}
		if a.authed(r) {
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), authedKey, true)))
			return
		}
		// Browser page loads go to the login page; API/XHR calls get a 401.
		if r.Method == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/html") {
			http.Redirect(w, r, "/login?next="+safeNext(r.URL.RequestURI()), http.StatusFound)
			return
		}
		http.Error(w, `{"error":"login required"}`, http.StatusUnauthorized)
	})
}

// safeNext keeps only same-site relative paths, so /login can't be used as an
// open redirect.
func safeNext(n string) string {
	if !strings.HasPrefix(n, "/") || strings.HasPrefix(n, "//") || strings.HasPrefix(n, "/\\") || strings.HasPrefix(n, "/login") {
		return "/"
	}
	return n
}

func (a *Auth) setCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	secure := r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode,
	})
}

// Logout clears the session.
func (a *Auth) Logout(w http.ResponseWriter, r *http.Request) {
	a.setCookie(w, r, "", -1)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// blocked reports whether this IP (or the whole server) is locked out.
func (a *Auth) blocked(ip string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	keep := a.globalFails[:0]
	for _, t := range a.globalFails {
		if now.Sub(t) < time.Hour {
			keep = append(keep, t)
		}
	}
	a.globalFails = keep
	if len(a.globalFails) >= maxFailsGlobal {
		return true
	}
	f := a.fails[ip]
	return f != nil && now.Before(f.lockedUntil)
}

func (a *Auth) recordFail(ip string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.globalFails = append(a.globalFails, time.Now())
	f := a.fails[ip]
	if f == nil {
		f = &failState{}
		a.fails[ip] = f
	}
	f.n++
	if f.n >= maxFailsPerIP {
		f.n = 0
		f.lockedUntil = time.Now().Add(ipLockout)
	}
}

func (a *Auth) recordOK(ip string) {
	a.mu.Lock()
	delete(a.fails, ip)
	a.mu.Unlock()
}

// Login serves the form (GET) and checks the password (POST).
func (a *Auth) Login(w http.ResponseWriter, r *http.Request) {
	next := safeNext(r.URL.Query().Get("next"))
	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		next = safeNext(r.FormValue("next"))
		ip := r.RemoteAddr
		if a.blocked(ip) {
			a.page(w, next, "Too many attempts. Try again in a few minutes.", http.StatusTooManyRequests)
			return
		}
		got := sha256.Sum256([]byte(r.FormValue("password")))
		want := sha256.Sum256([]byte(a.password))
		if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			a.recordFail(ip)
			time.Sleep(600 * time.Millisecond)
			a.page(w, next, "Wrong password.", http.StatusUnauthorized)
			return
		}
		a.recordOK(ip)
		exp := time.Now().Add(sessionLifetime)
		a.setCookie(w, r, a.sign(exp.Unix()), int(sessionLifetime.Seconds()))
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	if a.authed(r) {
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	a.page(w, next, "", http.StatusOK)
}

func (a *Auth) page(w http.ResponseWriter, next, msg string, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	errHTML := ""
	if msg != "" {
		errHTML = `<p class="err">` + html.EscapeString(msg) + `</p>`
	}
	fmt.Fprintf(w, loginHTML, errHTML, html.EscapeString(next))
}

const loginHTML = `<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Friday — sign in</title>
<style>
:root{color-scheme:dark}
body{margin:0;min-height:100vh;display:grid;place-items:center;background:#0d0d0e;color:#e8e8ea;font:15px/1.4 system-ui,-apple-system,sans-serif}
form{width:min(340px,86vw);display:grid;gap:14px;padding:28px;border:1px solid #26262a;border-radius:16px;background:#141416}
h1{margin:0 0 4px;font-size:20px;font-weight:600}
input{padding:12px 14px;border-radius:10px;border:1px solid #2c2c31;background:#0d0d0e;color:inherit;font:inherit}
input:focus{outline:2px solid #3b82f6;outline-offset:1px}
button{padding:12px;border:0;border-radius:10px;background:#e8e8ea;color:#0d0d0e;font:inherit;font-weight:600;cursor:pointer}
.err{margin:0;color:#f87171;font-size:13px}
</style></head><body>
<form method="post" action="/login">
<h1>Friday</h1>
%s
<input type="password" name="password" placeholder="Password" autocomplete="current-password" autofocus required>
<input type="hidden" name="next" value="%s">
<button type="submit">Sign in</button>
</form></body></html>`

// LocalOrAuth is LocalOnly that also admits a logged-in session. The
// X-Friday-Local header is still required, so other websites can't forge
// requests with the cookie (a custom header forces a CORS preflight, which
// this server never approves).
func LocalOrAuth(next http.Handler) http.Handler {
	local := LocalOnly(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if IsAuthed(r.Context()) && r.Header.Get("X-Friday-Local") == "1" {
			next.ServeHTTP(w, r)
			return
		}
		local.ServeHTTP(w, r)
	})
}

// LocalNavOrAuth is LocalNav that also admits a logged-in session, for
// plain browser navigations such as the Upstox OAuth redirect.
func LocalNavOrAuth(next http.Handler) http.Handler {
	local := LocalNav(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if IsAuthed(r.Context()) {
			next.ServeHTTP(w, r)
			return
		}
		local.ServeHTTP(w, r)
	})
}
