package api

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/raghulr/voice-research-assistant/internal/models"
	"go.uber.org/zap"
)

// GetTrainingDataHandler returns training data with optional filters
func (h *Handler) GetTrainingDataHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Parse query parameters
	taskTypeStr := r.URL.Query().Get("task_type")
	validatedStr := r.URL.Query().Get("validated")
	limitStr := r.URL.Query().Get("limit")
	offsetStr := r.URL.Query().Get("offset")

	var taskType *models.TrainingDataType
	if taskTypeStr != "" {
		tt := models.TrainingDataType(taskTypeStr)
		taskType = &tt
	}

	var validated *bool
	if validatedStr != "" {
		v := validatedStr == "true"
		validated = &v
	}

	limit := 100
	if limitStr != "" {
		if l, err := strconv.Atoi(limitStr); err == nil {
			limit = l
		}
	}

	offset := 0
	if offsetStr != "" {
		if o, err := strconv.Atoi(offsetStr); err == nil {
			offset = o
		}
	}

	// Fetch training data
	records, err := h.storage.GetTrainingData(ctx, taskType, validated, limit, offset)
	if err != nil {
		http.Error(w, "Failed to fetch training data", http.StatusInternalServerError)
		h.logger.Error("Failed to fetch training data", zap.Error(err))
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"records": records,
		"count":   len(records),
		"limit":   limit,
		"offset":  offset,
	})
}

// RateTrainingDataHandler allows rating and validation of training data
func (h *Handler) RateTrainingDataHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Parse ID from URL
	idStr := chi.URLParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		http.Error(w, "Invalid ID", http.StatusBadRequest)
		return
	}

	// Parse request body
	var req struct {
		Rating      int    `json:"rating"`
		ValidatedBy string `json:"validated_by"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// Validate rating
	if req.Rating < 1 || req.Rating > 5 {
		http.Error(w, "Rating must be between 1 and 5", http.StatusBadRequest)
		return
	}

	if req.ValidatedBy == "" {
		req.ValidatedBy = "user"
	}

	// Update rating
	if err := h.storage.UpdateTrainingDataRating(ctx, id, req.Rating, req.ValidatedBy); err != nil {
		http.Error(w, "Failed to update rating", http.StatusInternalServerError)
		h.logger.Error("Failed to update rating", zap.Error(err))
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": "Rating updated successfully",
	})
}

// GetTrainingDataStatsHandler returns statistics about training data
func (h *Handler) GetTrainingDataStatsHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	stats, err := h.storage.GetTrainingDataStats(ctx)
	if err != nil {
		http.Error(w, "Failed to fetch stats", http.StatusInternalServerError)
		h.logger.Error("Failed to fetch stats", zap.Error(err))
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(stats)
}
