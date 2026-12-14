package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"go.uber.org/zap"

	"github.com/raghulr/voice-research-assistant/internal/evolve"
	customMiddleware "github.com/raghulr/voice-research-assistant/internal/middleware"
)

// ProposalHandler serves /v1/proposals: ideas Friday has for improving its own
// behaviour. They only take effect once approved here.
type ProposalHandler struct {
	store *evolve.Store
	log   *zap.Logger

	// Reflect runs the weekly reflection now (set from main).
	Reflect func(ctx context.Context) ([]evolve.Proposal, error)
}

func NewProposalHandler(store *evolve.Store, log *zap.Logger) *ProposalHandler {
	return &ProposalHandler{store: store, log: log}
}

func (h *ProposalHandler) Routes(r chi.Router) {
	r.Get("/", h.List)
	r.Get("/stats", h.Stats)
	r.Group(func(r chi.Router) {
		r.Use(customMiddleware.LocalOrAuth)
		r.Post("/reflect", h.RunReflect)
		r.Post("/{id}/approve", h.decide(true))
		r.Post("/{id}/reject", h.decide(false))
	})
}

func (h *ProposalHandler) json(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (h *ProposalHandler) List(w http.ResponseWriter, r *http.Request) {
	ps, err := h.store.ListProposals(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		h.log.Warn("proposals: list", zap.Error(err))
		h.json(w, 500, map[string]string{"error": "could not load proposals"})
		return
	}
	h.json(w, 200, map[string]any{"proposals": ps})
}

// Stats shows how Friday's tools have performed over the last 7 days.
func (h *ProposalHandler) Stats(w http.ResponseWriter, r *http.Request) {
	st, err := h.store.ToolStats(r.Context(), time.Now().Add(-7*24*time.Hour))
	if err != nil {
		h.json(w, 500, map[string]string{"error": "could not load stats"})
		return
	}
	if st == nil {
		st = []evolve.ToolStat{}
	}
	h.json(w, 200, map[string]any{"tools": st})
}

func (h *ProposalHandler) RunReflect(w http.ResponseWriter, r *http.Request) {
	if h.Reflect == nil {
		h.json(w, 503, map[string]string{"error": "reflection is not set up"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	added, err := h.Reflect(ctx)
	if err != nil {
		h.log.Warn("proposals: reflect", zap.Error(err))
		h.json(w, 502, map[string]string{"error": err.Error()})
		return
	}
	if added == nil {
		added = []evolve.Proposal{}
	}
	h.json(w, 200, map[string]any{"added": added})
}

func (h *ProposalHandler) decide(approve bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
		if err != nil {
			h.json(w, 400, map[string]string{"error": "bad id"})
			return
		}
		ok, err := h.store.Decide(r.Context(), id, approve)
		if err != nil {
			h.json(w, 500, map[string]string{"error": "could not save decision"})
			return
		}
		if !ok {
			h.json(w, 404, map[string]string{"error": "no such proposal in a state that can change"})
			return
		}
		h.json(w, 200, map[string]any{"ok": true})
	}
}
