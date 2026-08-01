package api

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/raghulr/voice-research-assistant/internal/reminders"
	"go.uber.org/zap"
)

// ReminderHandler handles reminder CRUD and SSE streaming.
type ReminderHandler struct {
	svc    *reminders.Service
	hub    *reminders.Hub
	logger *zap.Logger
}

func NewReminderHandler(svc *reminders.Service, hub *reminders.Hub, logger *zap.Logger) *ReminderHandler {
	return &ReminderHandler{svc: svc, hub: hub, logger: logger}
}

// GET /v1/reminders/stream — SSE endpoint; browser connects once, stays open
func (h *ReminderHandler) Stream(w http.ResponseWriter, r *http.Request) {
	h.hub.ServeSSE(w, r)
}

// GET /v1/reminders — list upcoming reminders
func (h *ReminderHandler) List(w http.ResponseWriter, r *http.Request) {
	list, err := h.svc.ListUpcoming(r.Context())
	if err != nil {
		h.jsonError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"reminders": list})
}

// DELETE /v1/reminders/{id} — dismiss a reminder
func (h *ReminderHandler) Dismiss(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	if err := h.svc.Dismiss(r.Context(), id); err != nil {
		h.jsonError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]bool{"dismissed": true})
}

func (h *ReminderHandler) jsonError(w http.ResponseWriter, err error) {
	h.logger.Warn("reminder error", zap.Error(err))
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusInternalServerError)
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}
