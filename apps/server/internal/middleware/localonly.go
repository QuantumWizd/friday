package middleware

import (
	"context"
	"net"
	"net/http"
	"os"
)

const peerAddrKey contextKey = "peer_addr"

// CapturePeerAddr records the TCP peer address before chi's RealIP rewrites
// r.RemoteAddr from (spoofable) X-Forwarded-For / X-Real-IP headers. It must
// be installed ahead of RealIP.
func CapturePeerAddr(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), peerAddrKey, r.RemoteAddr)))
	})
}

// LocalOnly guards endpoints that touch the local filesystem or run shell
// commands. The server has no auth and listens on all interfaces, so these
// must only be reachable from this machine:
//   - the TCP peer must be loopback (not just a forwarded header claiming so);
//   - the Host header must be localhost, which blocks DNS-rebinding pages;
//   - X-Friday-Local: 1 must be set — a custom header forces a CORS
//     preflight, which this server never approves, so other websites open
//     in the browser can't forge requests.
func LocalOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer, _ := r.Context().Value(peerAddrKey).(string)
		if !isTrustedPeer(peer) || !isLocalHost(r.Host) || r.Header.Get("X-Friday-Local") != "1" {
			http.Error(w, `{"error":"this feature is only available from the computer Friday runs on (http://localhost)"}`, http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// trustDockerHost: under docker-compose, requests from this Mac reach the
// container from the Docker gateway (a private IP such as 192.168.65.1), not
// from loopback. FRIDAY_TRUST_DOCKER_HOST=1 — set only in docker-compose.yml,
// which publishes the port on 127.0.0.1 so nothing else can reach it — treats
// private-range peers as local. Never set it on a public deploy (Railway).
var trustDockerHost = os.Getenv("FRIDAY_TRUST_DOCKER_HOST") == "1"

func isTrustedPeer(addr string) bool {
	if isLoopback(addr) {
		return true
	}
	if !trustDockerHost {
		return false
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsPrivate()
}

func isLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func isLocalHost(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = hostport
	}
	return host == "localhost" || isLoopback(host)
}
