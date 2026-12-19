package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/raghulr/voice-research-assistant/internal/learning"
	"github.com/raghulr/voice-research-assistant/internal/memory"
	customMiddleware "github.com/raghulr/voice-research-assistant/internal/middleware"
)

// KnowledgeHandler serves /v1/knowledge: browse what Friday has learned,
// dispute or delete wrong facts, and teach it a topic on demand.
type KnowledgeHandler struct {
	mem     *memory.Memory
	learner *learning.Learner
	log     *zap.Logger

	// RunDaily runs the NASA/World learning job now (set from main).
	// Auto is the automatic feed learner (nil when FRIDAY_AUTOLEARN is off).
	Auto *learning.AutoLearner

	RunDaily func(ctx context.Context, send bool) (*learning.Brief, error)
}

func NewKnowledgeHandler(mem *memory.Memory, learner *learning.Learner, log *zap.Logger) *KnowledgeHandler {
	return &KnowledgeHandler{mem: mem, learner: learner, log: log}
}

func (h *KnowledgeHandler) Routes(r chi.Router) {
	r.Get("/", h.List)
	r.Get("/auto", h.AutoStatus)
	// Changes need the logged-in session (or localhost) plus X-Friday-Local.
	r.Group(func(r chi.Router) {
		r.Use(customMiddleware.LocalOrAuth)
		r.Post("/learn", h.Learn)
		r.Post("/daily", h.Daily)
		r.Post("/auto/pause", h.autoCtl("pause"))
		r.Post("/auto/resume", h.autoCtl("resume"))
		r.Post("/auto/run", h.autoCtl("run"))
		r.Post("/{id}/dispute", h.setStatus("disputed"))
		r.Post("/{id}/restore", h.setStatus("active"))
		r.Delete("/{id}", h.Delete)
	})
}

func (h *KnowledgeHandler) json(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (h *KnowledgeHandler) List(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	facts, err := h.mem.ListFacts(r.Context(), r.URL.Query().Get("q"), limit)
	if err != nil {
		h.log.Warn("knowledge: list", zap.Error(err))
		h.json(w, 500, map[string]string{"error": "could not load knowledge"})
		return
	}
	h.json(w, 200, map[string]any{"facts": facts})
}

func (h *KnowledgeHandler) Learn(w http.ResponseWriter, r *http.Request) {
	if h.learner == nil {
		h.json(w, 503, map[string]string{"error": "learning is not set up"})
		return
	}
	var body struct {
		Topic string `json:"topic"`
		Force bool   `json:"force"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&body); err != nil || strings.TrimSpace(body.Topic) == "" {
		h.json(w, 400, map[string]string{"error": "send {\"topic\": \"...\"}"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	res, err := h.learner.Learn(ctx, body.Topic, body.Force)
	switch {
	case err == nil:
		h.json(w, 200, res)
	case errors.Is(err, learning.ErrCooldown):
		h.json(w, 409, map[string]string{"error": "learned recently — send force:true to learn again"})
	case errors.Is(err, learning.ErrKnown):
		h.json(w, 409, map[string]string{"error": "already know enough about this — send force:true to learn more"})
	case errors.Is(err, learning.ErrBudget):
		h.json(w, 429, map[string]string{"error": "daily learning budget used up"})
	case errors.Is(err, learning.ErrNotFactual):
		h.json(w, 400, map[string]string{"error": "that is not a topic worth learning"})
	default:
		h.log.Warn("knowledge: learn", zap.String("topic", body.Topic), zap.Error(err))
		h.json(w, 502, map[string]string{"error": err.Error()})
	}
}

// Daily runs the NASA/World learning job on demand. ?send=0 learns without
// messaging the brief.
func (h *KnowledgeHandler) Daily(w http.ResponseWriter, r *http.Request) {
	if h.RunDaily == nil {
		h.json(w, 503, map[string]string{"error": "daily learning is not set up"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Minute)
	defer cancel()
	br, err := h.RunDaily(ctx, r.URL.Query().Get("send") != "0")
	if err != nil {
		h.log.Warn("knowledge: daily run", zap.Error(err))
		h.json(w, 502, map[string]any{"error": err.Error(), "brief": br})
		return
	}
	h.json(w, 200, br)
}

func (h *KnowledgeHandler) setStatus(status string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			h.json(w, 400, map[string]string{"error": "bad id"})
			return
		}
		if err := h.mem.SetFactStatus(r.Context(), id, status); err != nil {
			h.json(w, 404, map[string]string{"error": err.Error()})
			return
		}
		h.json(w, 200, map[string]string{"status": status})
	}
}

func (h *KnowledgeHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		h.json(w, 400, map[string]string{"error": "bad id"})
		return
	}
	if err := h.mem.DeleteFact(r.Context(), id); err != nil {
		h.json(w, 404, map[string]string{"error": err.Error()})
		return
	}
	h.json(w, 200, map[string]string{"status": "deleted"})
}

// AutoStatus reports the automatic learner's progress today.
func (h *KnowledgeHandler) AutoStatus(w http.ResponseWriter, r *http.Request) {
	if h.Auto == nil {
		h.json(w, 200, map[string]any{"enabled": false, "note": "set FRIDAY_AUTOLEARN=on to enable"})
		return
	}
	h.json(w, 200, h.Auto.Status(r.Context()))
}

func (h *KnowledgeHandler) autoCtl(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.Auto == nil {
			h.json(w, 503, map[string]string{"error": "auto-learning is off (FRIDAY_AUTOLEARN)"})
			return
		}
		switch action {
		case "pause":
			h.Auto.Pause()
		case "resume":
			h.Auto.Resume()
		case "run":
			ctx, cancel := context.WithTimeout(r.Context(), 4*time.Minute)
			defer cancel()
			if err := h.Auto.Tick(ctx, true); err != nil {
				h.log.Warn("knowledge: auto run", zap.Error(err))
			}
		}
		h.json(w, 200, h.Auto.Status(r.Context()))
	}
}
