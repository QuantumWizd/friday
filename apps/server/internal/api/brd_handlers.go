package api

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/raghulr/voice-research-assistant/internal/models"
)

// GET /v1/planning/brds — list all saved BRDs (metadata only, no file bytes).
func (h *VoiceHandler) ListBRDs(w http.ResponseWriter, r *http.Request) {
	docs, err := h.storage.ListBRDs(r.Context())
	if err != nil {
		h.respondError(w, http.StatusInternalServerError, "failed to list BRDs")
		return
	}
	h.respondJSON(w, http.StatusOK, docs)
}

// GET /v1/planning/brds/{project}/download?version=N — download the .docx.
// Omit ?version to get the latest one for that project.
func (h *VoiceHandler) DownloadBRD(w http.ResponseWriter, r *http.Request) {
	project := chi.URLParam(r, "project")

	var doc *models.BRDDocument
	var err error
	if v := r.URL.Query().Get("version"); v != "" {
		version, verr := strconv.Atoi(v)
		if verr != nil {
			h.respondError(w, http.StatusBadRequest, "invalid version")
			return
		}
		doc, err = h.storage.GetBRD(r.Context(), project, version)
	} else {
		doc, err = h.storage.GetLatestBRD(r.Context(), project)
	}
	if err != nil {
		h.respondError(w, http.StatusNotFound, "BRD not found")
		return
	}

	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	w.Header().Set("Content-Disposition", `attachment; filename="`+doc.Filename+`"`)
	w.Write(doc.DocxData)
}

// GET /v1/planning/sessions/{id} — whether this session is in planning mode,
// and the conversation so far (lets the Planner page restore after a reload).
func (h *VoiceHandler) PlanningSession(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		h.respondError(w, http.StatusBadRequest, "invalid session id")
		return
	}
	project, active := h.planning.Project(id)
	type turn struct {
		Question string `json:"question"`
		Answer   string `json:"answer"`
	}
	turns := []turn{}
	if active {
		for _, t := range h.planning.Turns(id) {
			turns = append(turns, turn{t.Question, t.Answer})
		}
	}
	h.respondJSON(w, http.StatusOK, map[string]interface{}{"active": active, "project": project, "turns": turns})
}

// POST /v1/planning/brds/{project}/regenerate — retry BRD generation from the
// last saved planning transcript (runs in the background, like the first time).
func (h *VoiceHandler) RegenerateBRD(w http.ResponseWriter, r *http.Request) {
	if h.planning == nil {
		h.respondError(w, http.StatusServiceUnavailable, "planning is not available")
		return
	}
	if err := h.planning.RegenerateBRD(chi.URLParam(r, "project")); err != nil {
		h.respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.respondJSON(w, http.StatusAccepted, map[string]string{"status": "generating"})
}
