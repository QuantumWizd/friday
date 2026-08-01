package api

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/raghulr/voice-research-assistant/internal/models"
	"github.com/raghulr/voice-research-assistant/internal/orchestrator"
	"github.com/raghulr/voice-research-assistant/internal/storage"
)

type Handler struct {
	orchestrator *orchestrator.Orchestrator
	storage      *storage.Storage
	logger       *zap.Logger
}

func NewHandler(orch *orchestrator.Orchestrator, store *storage.Storage, logger *zap.Logger) *Handler {
	return &Handler{
		orchestrator: orch,
		storage:      store,
		logger:       logger,
	}
}

type ResearchRequest struct {
	Query      string `json:"query"`
	MaxSources int    `json:"max_sources"`
}

func (h *Handler) Research(w http.ResponseWriter, r *http.Request) {
	var req ResearchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.Query == "" {
		h.respondError(w, http.StatusBadRequest, "query is required")
		return
	}

	h.logger.Info("[HANDLER] starting research", zap.String("query", req.Query), zap.Int("max_sources", req.MaxSources))
	response, err := h.orchestrator.Research(r.Context(), req.Query, req.MaxSources)
	if err != nil {
		h.logger.Error("[HANDLER] research failed", zap.Error(err))
		h.respondError(w, http.StatusInternalServerError, "research failed")
		return
	}

	h.logger.Info("[HANDLER] sending response to client",
		zap.Int("summary_length", len(response.Summary)),
		zap.Int("citations", len(response.Citations)))
	h.respondJSON(w, http.StatusOK, response)
	h.logger.Info("[HANDLER] response sent to client successfully")
}

func (h *Handler) CreateDraft(w http.ResponseWriter, r *http.Request) {
	var req models.CreateDraftRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.Title == "" || req.Content == "" {
		h.respondError(w, http.StatusBadRequest, "title and content are required")
		return
	}

	if req.CreatedBy == "" {
		req.CreatedBy = "user"
	}

	draft, err := h.storage.CreateDraft(r.Context(), &req)
	if err != nil {
		h.logger.Error("failed to create draft", zap.Error(err))
		h.respondError(w, http.StatusInternalServerError, "failed to create draft")
		return
	}

	h.respondJSON(w, http.StatusCreated, draft)
}

func (h *Handler) ApproveDraft(w http.ResponseWriter, r *http.Request) {
	draftIDStr := chi.URLParam(r, "draft_id")
	draftID, err := uuid.Parse(draftIDStr)
	if err != nil {
		h.respondError(w, http.StatusBadRequest, "invalid draft ID")
		return
	}

	var req models.ApproveDraftRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.ApprovedBy == "" {
		req.ApprovedBy = "user"
	}

	note, err := h.storage.ApproveDraft(r.Context(), draftID, req.ApprovedBy)
	if err != nil {
		h.logger.Error("failed to approve draft", zap.Error(err))
		h.respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	h.respondJSON(w, http.StatusOK, map[string]interface{}{
		"note_id": note.ID,
		"version": note.LatestVersion,
	})
}

func (h *Handler) ListNotes(w http.ResponseWriter, r *http.Request) {
	search := r.URL.Query().Get("search")
	limitStr := r.URL.Query().Get("limit")
	offsetStr := r.URL.Query().Get("offset")

	limit := 20
	if limitStr != "" {
		if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
			limit = l
		}
	}

	offset := 0
	if offsetStr != "" {
		if o, err := strconv.Atoi(offsetStr); err == nil && o >= 0 {
			offset = o
		}
	}

	notes, err := h.storage.ListNotes(r.Context(), search, limit, offset)
	if err != nil {
		h.logger.Error("failed to list notes", zap.Error(err))
		h.respondError(w, http.StatusInternalServerError, "failed to list notes")
		return
	}

	h.respondJSON(w, http.StatusOK, map[string]interface{}{
		"notes":  notes,
		"limit":  limit,
		"offset": offset,
	})
}

func (h *Handler) GetNote(w http.ResponseWriter, r *http.Request) {
	noteIDStr := chi.URLParam(r, "note_id")
	noteID, err := uuid.Parse(noteIDStr)
	if err != nil {
		h.respondError(w, http.StatusBadRequest, "invalid note ID")
		return
	}

	version, citations, err := h.storage.GetNote(r.Context(), noteID)
	if err != nil {
		h.logger.Error("failed to get note", zap.Error(err))
		h.respondError(w, http.StatusNotFound, "note not found")
		return
	}

	h.respondJSON(w, http.StatusOK, map[string]interface{}{
		"note":      version,
		"citations": citations,
	})
}

func (h *Handler) GetAuditLogs(w http.ResponseWriter, r *http.Request) {
	limitStr := r.URL.Query().Get("limit")
	offsetStr := r.URL.Query().Get("offset")

	limit := 50
	if limitStr != "" {
		if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
			limit = l
		}
	}

	offset := 0
	if offsetStr != "" {
		if o, err := strconv.Atoi(offsetStr); err == nil && o >= 0 {
			offset = o
		}
	}

	logs, err := h.storage.GetAuditLogs(r.Context(), limit, offset)
	if err != nil {
		h.logger.Error("failed to get audit logs", zap.Error(err))
		h.respondError(w, http.StatusInternalServerError, "failed to get audit logs")
		return
	}

	h.respondJSON(w, http.StatusOK, map[string]interface{}{
		"logs":   logs,
		"limit":  limit,
		"offset": offset,
	})
}

func (h *Handler) respondJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

func (h *Handler) respondError(w http.ResponseWriter, status int, message string) {
	h.respondJSON(w, status, map[string]string{"error": message})
}
