package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	googletools "github.com/raghulr/voice-research-assistant/internal/tools/google"
	"go.uber.org/zap"
)

// GoogleHandler handles OAuth2 flow and Calendar/Gmail API routes.
type GoogleHandler struct {
	google *googletools.Client
	logger *zap.Logger
}

func NewGoogleHandler(g *googletools.Client, logger *zap.Logger) *GoogleHandler {
	return &GoogleHandler{google: g, logger: logger}
}

func (h *GoogleHandler) notConfigured(w http.ResponseWriter) bool {
	if h.google == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprintf(w, `{"error":"Google tools not configured — add GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET to .env"}`)
		return true
	}
	return false
}

// GET /auth/google — redirect user to Google consent screen
func (h *GoogleHandler) AuthStart(w http.ResponseWriter, r *http.Request) {
	if h.notConfigured(w) {
		return
	}
	url := h.google.AuthURL()
	http.Redirect(w, r, url, http.StatusTemporaryRedirect)
}

// GET /auth/google/callback
func (h *GoogleHandler) AuthCallback(w http.ResponseWriter, r *http.Request) {
	if h.notConfigured(w) {
		return
	}
	code := r.URL.Query().Get("code")
	if code == "" {
		http.Error(w, "missing code", http.StatusBadRequest)
		return
	}

	if err := h.google.Exchange(r.Context(), code); err != nil {
		h.logger.Error("google oauth exchange failed", zap.Error(err))
		http.Error(w, "authorisation failed: "+err.Error(), http.StatusInternalServerError)
		return
	}

	h.logger.Info("google oauth authorised successfully")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(`<!DOCTYPE html><html><body style="font-family:sans-serif;background:#0f0f0f;color:#e8e8e8;display:flex;align-items:center;justify-content:center;height:100vh;margin:0">
<div style="text-align:center">
  <div style="font-size:3rem;margin-bottom:16px">✅</div>
  <h2 style="color:#4caf50;margin-bottom:8px">Friday is connected to Google</h2>
  <p style="color:#666">Calendar and Gmail are now available.</p>
  <p style="margin-top:24px"><a href="/voice" style="color:#4caf50">← Back to Friday</a></p>
</div></body></html>`))
}

// GET /auth/google/status
func (h *GoogleHandler) AuthStatus(w http.ResponseWriter, r *http.Request) {
	if h.google == nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"connected": false, "configured": false})
		return
	}
	connected := h.google.IsAuthorised(r.Context())
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]bool{"connected": connected})
}

// ── Calendar endpoints ────────────────────────────────────────────────────────

// GET /v1/calendar/today
func (h *GoogleHandler) CalendarToday(w http.ResponseWriter, r *http.Request) {
	if h.notConfigured(w) {
		return
	}
	events, err := h.google.ListToday(r.Context())
	if err != nil {
		h.jsonError(w, err)
		return
	}
	h.jsonOK(w, map[string]interface{}{
		"events":  events,
		"summary": googletools.FormatEventsForSpeech(events, "today"),
	})
}

// GET /v1/calendar/upcoming?days=7
func (h *GoogleHandler) CalendarUpcoming(w http.ResponseWriter, r *http.Request) {
	if h.notConfigured(w) {
		return
	}
	days := 7
	if d := r.URL.Query().Get("days"); d != "" {
		fmt.Sscan(d, &days)
	}
	events, err := h.google.ListUpcoming(r.Context(), days)
	if err != nil {
		h.jsonError(w, err)
		return
	}
	label := fmt.Sprintf("in the next %d days", days)
	h.jsonOK(w, map[string]interface{}{
		"events":  events,
		"summary": googletools.FormatEventsForSpeech(events, label),
	})
}

// POST /v1/calendar/events — create an event
// Body: {"title":"...","start":"2026-04-18T15:00:00Z","end":"2026-04-18T16:00:00Z","description":"..."}
func (h *GoogleHandler) CalendarCreate(w http.ResponseWriter, r *http.Request) {
	if h.notConfigured(w) {
		return
	}
	var body struct {
		Title       string `json:"title"`
		Start       string `json:"start"`
		End         string `json:"end"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Title == "" {
		http.Error(w, "title required", http.StatusBadRequest)
		return
	}

	start, err := time.Parse(time.RFC3339, body.Start)
	if err != nil {
		http.Error(w, "invalid start time (use RFC3339)", http.StatusBadRequest)
		return
	}
	end, err := time.Parse(time.RFC3339, body.End)
	if err != nil {
		end = start.Add(time.Hour) // default 1-hour event
	}

	event, err := h.google.CreateEvent(r.Context(), body.Title, start, end, body.Description)
	if err != nil {
		h.jsonError(w, err)
		return
	}
	h.jsonOK(w, map[string]interface{}{
		"event":   event,
		"summary": fmt.Sprintf("Created '%s' on %s at %s.", event.Title, event.Start.Format("Monday January 2"), event.Start.Format("3:04 PM")),
	})
}

// ── Gmail endpoints ───────────────────────────────────────────────────────────

// GET /v1/gmail/unread?limit=10
func (h *GoogleHandler) GmailUnread(w http.ResponseWriter, r *http.Request) {
	if h.notConfigured(w) {
		return
	}
	limit := 10
	if l := r.URL.Query().Get("limit"); l != "" {
		fmt.Sscan(l, &limit)
	}
	emails, err := h.google.ListUnread(r.Context(), limit)
	if err != nil {
		h.jsonError(w, err)
		return
	}
	h.jsonOK(w, map[string]interface{}{
		"emails":  emails,
		"count":   len(emails),
		"summary": googletools.FormatEmailsForSpeech(emails),
	})
}

// GET /v1/gmail/messages/{id}
func (h *GoogleHandler) GmailRead(w http.ResponseWriter, r *http.Request) {
	if h.notConfigured(w) {
		return
	}
	id := r.URL.Query().Get("id")
	if id == "" {
		http.Error(w, "id required", http.StatusBadRequest)
		return
	}
	email, err := h.google.ReadEmail(r.Context(), id)
	if err != nil {
		h.jsonError(w, err)
		return
	}
	_ = h.google.MarkRead(r.Context(), id)
	h.jsonOK(w, email)
}

// POST /v1/gmail/send
// Body: {"to":"...","subject":"...","body":"..."}
func (h *GoogleHandler) GmailSend(w http.ResponseWriter, r *http.Request) {
	if h.notConfigured(w) {
		return
	}
	var body struct {
		To      string `json:"to"`
		Subject string `json:"subject"`
		Body    string `json:"body"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.To == "" {
		http.Error(w, "to, subject, body required", http.StatusBadRequest)
		return
	}
	if err := h.google.SendEmail(r.Context(), body.To, body.Subject, body.Body); err != nil {
		h.jsonError(w, err)
		return
	}
	h.jsonOK(w, map[string]interface{}{
		"sent":    true,
		"summary": fmt.Sprintf("Email sent to %s about %s.", body.To, body.Subject),
	})
}

// ── helpers ───────────────────────────────────────────────────────────────────

func (h *GoogleHandler) jsonOK(w http.ResponseWriter, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(data)
}

func (h *GoogleHandler) jsonError(w http.ResponseWriter, err error) {
	h.logger.Warn("google tool error", zap.Error(err))
	msg := err.Error()
	// Surface auth hint clearly
	if strings.Contains(msg, "not authorised") || strings.Contains(msg, "oauth") {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		json.NewEncoder(w).Encode(map[string]string{
			"error":  msg,
			"action": "Visit /auth/google to connect your Google account",
		})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusInternalServerError)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
