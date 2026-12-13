package api

import (
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	customMiddleware "github.com/raghulr/voice-research-assistant/internal/middleware"
)

// chi panics if Use is called after a route is registered; the password gate
// mounts both, so guard the ordering.
func TestGateMountsWithoutPanic(t *testing.T) {
	t.Setenv("FRIDAY_PASSWORD", "x")
	r := chi.NewRouter()
	auth := customMiddleware.NewAuth()
	r.Use(auth.Middleware)
	r.Get("/login", auth.Login)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/login", nil))
	if rec.Code != 200 {
		t.Fatalf("login page: %d", rec.Code)
	}
}
