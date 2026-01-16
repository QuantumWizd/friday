package api

import (
	"encoding/json"
	"net/http"

	"go.uber.org/zap"
)

func (h *Handler) DailyDigest(w http.ResponseWriter, r *http.Request) {
	sources := []string{}

	var req struct {
		Sources []string `json:"sources"`
	}

	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&req); err == nil {
			sources = req.Sources
		}
	}

	if len(sources) == 0 {
		h.respondError(w, http.StatusBadRequest, "sources are required")
		return
	}

	drafts, err := h.orchestrator.DigestSources(r.Context(), sources)
	if err != nil {
		h.logger.Error("daily digest failed", zap.Error(err))
		h.respondError(w, http.StatusInternalServerError, "daily digest failed")
		return
	}

	h.respondJSON(w, http.StatusOK, map[string]interface{}{
		"drafts_created": len(drafts),
		"drafts":         drafts,
	})
}
