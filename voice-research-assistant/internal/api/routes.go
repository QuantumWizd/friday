package api

import (
	"embed"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	customMiddleware "github.com/raghulr/voice-research-assistant/internal/middleware"
	"github.com/raghulr/voice-research-assistant/internal/storage"
	rtcpkg "github.com/raghulr/voice-research-assistant/internal/webrtc"
	"go.uber.org/zap"
)

//go:embed static
var staticFiles embed.FS

func SetupRouter(handler *Handler, voiceHandler *VoiceHandler, googleHandler *GoogleHandler, reminderHandler *ReminderHandler, signalingHandler *rtcpkg.SignalingHandler, intHandler *IntegrationHandler, store *storage.Storage, logger *zap.Logger) *chi.Mux {
	r := chi.NewRouter()

	r.Use(middleware.Recoverer)
	r.Use(middleware.RealIP)
	r.Use(customMiddleware.RequestID)
	r.Use(customMiddleware.AuditLogger(store, logger))

	r.Route("/v1", func(r chi.Router) {
		r.Post("/research", handler.Research)

		r.Route("/notes", func(r chi.Router) {
			r.Get("/", handler.ListNotes)
			r.Get("/{note_id}", handler.GetNote)

			r.Route("/drafts", func(r chi.Router) {
				r.Post("/", handler.CreateDraft)
				r.Post("/{draft_id}/approve", handler.ApproveDraft)
			})
		})

		r.Get("/audit", handler.GetAuditLogs)

		r.Route("/jobs", func(r chi.Router) {
			r.Post("/daily-digest", handler.DailyDigest)
		})

		r.Route("/training-data", func(r chi.Router) {
			r.Get("/", handler.GetTrainingDataHandler)
			r.Post("/{id}/rate", handler.RateTrainingDataHandler)
			r.Get("/stats", handler.GetTrainingDataStatsHandler)
		})

		// Voice API
		r.Post("/voice/tts", voiceHandler.TTS)
		r.Route("/voice/sessions", func(r chi.Router) {
			r.Post("/", voiceHandler.CreateSession)
			r.Get("/{id}", voiceHandler.GetSession)
			r.Post("/{id}/turn", voiceHandler.Turn)
			r.Post("/{id}/text-turn", voiceHandler.TextTurn)
			r.Post("/{id}/command", voiceHandler.Command)
		})

		// Memory API
		r.Get("/memory/search", voiceHandler.MemorySearch)
		r.Get("/memory/recent", voiceHandler.MemoryRecent)

		// Planning / BRD API — BRDs are stored in Postgres (see internal/planning),
		// not local disk, since that doesn't survive a Railway-style deploy.
		r.Get("/planning/brds", voiceHandler.ListBRDs)
		r.Get("/planning/brds/{project}/download", voiceHandler.DownloadBRD)

		// Calendar API
		r.Get("/calendar/today", googleHandler.CalendarToday)
		r.Get("/calendar/upcoming", googleHandler.CalendarUpcoming)
		r.Post("/calendar/events", googleHandler.CalendarCreate)

		// Reminders API
		r.Get("/reminders", reminderHandler.List)
		r.Delete("/reminders/{id}", reminderHandler.Dismiss)

		// Gmail API
		r.Get("/gmail/unread", googleHandler.GmailUnread)
		r.Get("/gmail/read", googleHandler.GmailRead)
		r.Post("/gmail/send", googleHandler.GmailSend)
	})

	// Reminders SSE stream (outside /v1 so it can have long timeout)
	r.Get("/reminders/stream", reminderHandler.Stream)

	// WebRTC signaling — browser connects here to negotiate a low-latency audio peer connection
	r.Get("/ws/voice", signalingHandler.Handle)

	// Integration endpoints
	r.Route("/v1/integrations", func(r chi.Router) {
		r.Get("/system/snapshot", intHandler.SystemSnapshot)
		r.Get("/system/processes", intHandler.SystemProcesses)
		r.Get("/github/prs", intHandler.GitHubPRs)
		r.Get("/github/issues", intHandler.GitHubIssues)
		r.Get("/github/activity", intHandler.GitHubActivity)
		r.Get("/spotify/now-playing", intHandler.SpotifyNowPlaying)
		r.Get("/spotify/playlists", intHandler.SpotifyPlaylists)
		r.Post("/spotify/play", intHandler.SpotifyPlay)
		r.Post("/spotify/pause", intHandler.SpotifyPause)
		r.Post("/spotify/next", intHandler.SpotifyNext)
		r.Post("/spotify/previous", intHandler.SpotifyPrevious)
		r.Get("/gaming/current", intHandler.GamingCurrent)
		r.Get("/gaming/recent", intHandler.GamingRecent)
		r.Post("/gaming/log", intHandler.GamingLog)
		r.Get("/openproject/tasks", intHandler.OPTasks)
		r.Post("/openproject/tasks", intHandler.OPCreateTask)
		r.Get("/news/top", intHandler.NewsTop)
	})

	// Insights endpoint
	r.Get("/v1/insights", intHandler.Insights)

	// Google OAuth2
	r.Get("/auth/google", googleHandler.AuthStart)
	r.Get("/auth/google/callback", googleHandler.AuthCallback)
	r.Get("/auth/google/status", googleHandler.AuthStatus)

	// Serve voice chat UI at /voice
	r.Get("/voice", func(w http.ResponseWriter, r *http.Request) {
		data, _ := staticFiles.ReadFile("static/voice.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(data)
	})

	// Serve static JS assets (three.min.js etc.)
	r.Get("/static/{file}", func(w http.ResponseWriter, r *http.Request) {
		file := chi.URLParam(r, "file")
		data, err := staticFiles.ReadFile("static/" + file)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if len(file) > 3 && file[len(file)-3:] == ".js" {
			w.Header().Set("Content-Type", "application/javascript")
		}
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.Write(data)
	})

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte("OK"))
	})

	return r
}
