package middleware

import "net/http"

// LocalNav is LocalOnly for plain browser navigations (links and OAuth
// redirects), which can't carry the X-Friday-Local header: the TCP peer must
// be loopback and the Host header must be localhost. Use it only for GET
// endpoints that are safe to trigger by navigation.
func LocalNav(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer, _ := r.Context().Value(peerAddrKey).(string)
		if !isTrustedPeer(peer) || !isLocalHost(r.Host) {
			http.Error(w, "This page is only available from the computer Friday runs on (http://localhost).", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
