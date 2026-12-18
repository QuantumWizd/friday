package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	customMiddleware "github.com/raghulr/voice-research-assistant/internal/middleware"
	"github.com/raghulr/voice-research-assistant/internal/storage"
	rtcpkg "github.com/raghulr/voice-research-assistant/internal/webrtc"
	"github.com/raghulr/voice-research-assistant/internal/webui"
	"go.uber.org/zap"
)

func SetupRouter(handler *Handler, voiceHandler *VoiceHandler, googleHandler *GoogleHandler, reminderHandler *ReminderHandler, signalingHandler *rtcpkg.SignalingHandler, intHandler *IntegrationHandler, nimHandler *NIMHandler, codeHandler *CodeHandler, stockHandler *StockHandler, worldHandler *WorldHandler, knowledgeHandler *KnowledgeHandler, proposalHandler *ProposalHandler, intelHandler *IntelligenceHandler, store *storage.Storage, logger *zap.Logger) *chi.Mux {
	r := chi.NewRouter()

	r.Use(middleware.Recoverer)
	r.Use(customMiddleware.CapturePeerAddr) // before RealIP rewrites RemoteAddr
	r.Use(middleware.RealIP)
	r.Use(customMiddleware.RequestID)
	r.Use(customMiddleware.AuditLogger(store, logger))

	// Optional password gate (only when FRIDAY_PASSWORD is set).
	// (chi needs every Use before the first route, so mount it first.)
	auth := customMiddleware.NewAuth()
	r.Use(auth.Middleware)
	if auth.Enabled() {
		logger.Info("password gate enabled")
		r.Get("/login", auth.Login)
		r.Post("/login", auth.Login)
		r.Post("/logout", auth.Logout)
		r.Get("/logout", auth.Logout)
	}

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

		// NVIDIA NIM (build.nvidia.com) — call any hosted model; export what it returned.
		r.Route("/nim", nimHandler.Routes)

		// Coding agent — works in a folder on this machine; localhost-only.
		r.Route("/code", codeHandler.Routes)

		// Friday Stock Analyzer — Upstox charts + news + Groq AI (analysis only, no orders)
		r.Route("/stocks", stockHandler.Routes)

		// What Friday has learned (facts distilled from the web) — browse, dispute, delete, teach.
		r.Route("/knowledge", knowledgeHandler.Routes)
		r.Route("/proposals", proposalHandler.Routes)

		// Friday Intelligence: read-only evidence that Friday is improving.
		r.Get("/intelligence", intelHandler.Get)

		// World (REST Countries + OpenWeather + news) and Sky (NASA) pages.
		r.Route("/world", worldHandler.WorldRoutes)
		r.Route("/sky", worldHandler.SkyRoutes)

		// Chat history (ChatGPT-style sidebar)
		r.Route("/chats", voiceHandler.ChatRoutes)

		// Voice API
		r.Post("/voice/tts", voiceHandler.TTS)
		r.Post("/voice/transcribe", voiceHandler.Transcribe)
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
		r.Post("/planning/brds/{project}/regenerate", voiceHandler.RegenerateBRD)
		r.Get("/planning/sessions/{id}", voiceHandler.PlanningSession)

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

	// Upstox OAuth2 (demat account, read-only) — localhost only
	r.Route("/auth/upstox", stockHandler.AuthRoutes)

	// Google OAuth2
	r.Get("/auth/google", googleHandler.AuthStart)
	r.Get("/auth/google/callback", googleHandler.AuthCallback)
	r.Get("/auth/google/status", googleHandler.AuthStatus)

	// The Svelte app (apps/web), embedded at build time. Any GET that no
	// route above handles — /, /voice, /stocks, /planner, /developer, /assets/*
	// — is served by it; unknown pages fall back to index.html for the
	// client-side router.
	r.NotFound(webui.Handler().ServeHTTP)

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte("OK"))
	})

	return r
}
