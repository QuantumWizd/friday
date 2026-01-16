package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	customMiddleware "github.com/raghulr/voice-research-assistant/internal/middleware"
	"github.com/raghulr/voice-research-assistant/internal/storage"
	"go.uber.org/zap"
)

func SetupRouter(handler *Handler, store *storage.Storage, logger *zap.Logger) *chi.Mux {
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
	})

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte("OK"))
	})

	return r
}
