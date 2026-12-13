package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/raghulr/voice-research-assistant/internal/models"
)

// sanitizeUTF8 removes invalid UTF-8 sequences from a string
func sanitizeUTF8(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	// Replace invalid UTF-8 sequences with replacement character
	return strings.ToValidUTF8(s, "")
}

// StoreTrainingData saves a training data record to the database
func (s *Storage) StoreTrainingData(ctx context.Context, record *models.TrainingDataRecord) error {
	query := `
		INSERT INTO training_data (
			id, created_at, task_type, input, output, context,
			model_used, request_id, rating, validated, validated_at,
			validated_by, metadata
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
	`

	// Sanitize UTF-8 strings to prevent encoding errors
	sanitizedInput := sanitizeUTF8(record.Input)
	sanitizedOutput := sanitizeUTF8(record.Output)

	_, err := s.pool.Exec(ctx, query,
		record.ID,
		record.CreatedAt,
		record.TaskType,
		sanitizedInput,
		sanitizedOutput,
		record.Context,
		record.ModelUsed,
		record.RequestID,
		record.Rating,
		record.Validated,
		record.ValidatedAt,
		record.ValidatedBy,
		record.Metadata,
	)

	if err != nil {
		return fmt.Errorf("failed to store training data: %w", err)
	}

	return nil
}

// GetTrainingData retrieves training data with optional filters
func (s *Storage) GetTrainingData(ctx context.Context, taskType *models.TrainingDataType, validated *bool, limit, offset int) ([]*models.TrainingDataRecord, error) {
	query := `
		SELECT id, created_at, task_type, input, output, context,
		       model_used, request_id, rating, validated, validated_at,
		       validated_by, metadata
		FROM training_data
		WHERE 1=1
	`
	args := []interface{}{}
	argCount := 1

	if taskType != nil {
		query += fmt.Sprintf(" AND task_type = $%d", argCount)
		args = append(args, *taskType)
		argCount++
	}

	if validated != nil {
		query += fmt.Sprintf(" AND validated = $%d", argCount)
		args = append(args, *validated)
		argCount++
	}

	query += " ORDER BY created_at DESC"

	if limit > 0 {
		query += fmt.Sprintf(" LIMIT $%d", argCount)
		args = append(args, limit)
		argCount++
	}

	if offset > 0 {
		query += fmt.Sprintf(" OFFSET $%d", argCount)
		args = append(args, offset)
	}

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query training data: %w", err)
	}
	defer rows.Close()

	var records []*models.TrainingDataRecord
	for rows.Next() {
		var record models.TrainingDataRecord
		err := rows.Scan(
			&record.ID,
			&record.CreatedAt,
			&record.TaskType,
			&record.Input,
			&record.Output,
			&record.Context,
			&record.ModelUsed,
			&record.RequestID,
			&record.Rating,
			&record.Validated,
			&record.ValidatedAt,
			&record.ValidatedBy,
			&record.Metadata,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan training data: %w", err)
		}
		records = append(records, &record)
	}

	return records, nil
}

// UpdateTrainingDataRating updates the rating for a training data record
func (s *Storage) UpdateTrainingDataRating(ctx context.Context, id uuid.UUID, rating int, validatedBy string) error {
	query := `
		UPDATE training_data
		SET rating = $1, validated = true, validated_at = NOW(), validated_by = $2
		WHERE id = $3
	`

	_, err := s.pool.Exec(ctx, query, rating, validatedBy, id)
	if err != nil {
		return fmt.Errorf("failed to update training data rating: %w", err)
	}

	return nil
}

// ExportTrainingDataAlpaca exports training data in Alpaca format
func (s *Storage) ExportTrainingDataAlpaca(ctx context.Context, taskType *models.TrainingDataType, validatedOnly bool) ([]byte, error) {
	var validated *bool
	if validatedOnly {
		t := true
		validated = &t
	}

	records, err := s.GetTrainingData(ctx, taskType, validated, 0, 0)
	if err != nil {
		return nil, fmt.Errorf("failed to get training data: %w", err)
	}

	alpacaRecords := make([]models.AlpacaFormat, 0, len(records))
	for _, record := range records {
		alpaca, err := record.ToAlpacaFormat()
		if err != nil {
			return nil, fmt.Errorf("failed to convert to alpaca format: %w", err)
		}
		alpacaRecords = append(alpacaRecords, *alpaca)
	}

	data, err := json.MarshalIndent(alpacaRecords, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("failed to marshal alpaca data: %w", err)
	}

	return data, nil
}

// ExportTrainingDataChatML exports training data in ChatML format
func (s *Storage) ExportTrainingDataChatML(ctx context.Context, taskType *models.TrainingDataType, validatedOnly bool) ([]byte, error) {
	var validated *bool
	if validatedOnly {
		t := true
		validated = &t
	}

	records, err := s.GetTrainingData(ctx, taskType, validated, 0, 0)
	if err != nil {
		return nil, fmt.Errorf("failed to get training data: %w", err)
	}

	chatmlRecords := make([]models.ChatMLFormat, 0, len(records))
	for _, record := range records {
		chatml, err := record.ToChatMLFormat()
		if err != nil {
			return nil, fmt.Errorf("failed to convert to chatml format: %w", err)
		}
		chatmlRecords = append(chatmlRecords, *chatml)
	}

	data, err := json.MarshalIndent(chatmlRecords, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("failed to marshal chatml data: %w", err)
	}

	return data, nil
}

// GetTrainingDataStats retrieves statistics about training data
func (s *Storage) GetTrainingDataStats(ctx context.Context) (*models.TrainingDataStats, error) {
	stats := &models.TrainingDataStats{
		ByTaskType: make(map[models.TrainingDataType]int),
		ByModel:    make(map[string]int),
	}

	// Total records
	err := s.pool.QueryRow(ctx, "SELECT COUNT(*) FROM training_data").Scan(&stats.TotalRecords)
	if err != nil {
		return nil, fmt.Errorf("failed to count training data: %w", err)
	}

	// Validated records
	err = s.pool.QueryRow(ctx, "SELECT COUNT(*) FROM training_data WHERE validated = true").Scan(&stats.ValidatedRecords)
	if err != nil {
		return nil, fmt.Errorf("failed to count validated records: %w", err)
	}

	// Rated records
	err = s.pool.QueryRow(ctx, "SELECT COUNT(*) FROM training_data WHERE rating IS NOT NULL").Scan(&stats.RatedRecords)
	if err != nil {
		return nil, fmt.Errorf("failed to count rated records: %w", err)
	}

	// Average rating
	err = s.pool.QueryRow(ctx, "SELECT COALESCE(AVG(rating), 0) FROM training_data WHERE rating IS NOT NULL").Scan(&stats.AverageRating)
	if err != nil {
		return nil, fmt.Errorf("failed to calculate average rating: %w", err)
	}

	// By task type
	rows, err := s.pool.Query(ctx, "SELECT task_type, COUNT(*) FROM training_data GROUP BY task_type")
	if err != nil {
		return nil, fmt.Errorf("failed to group by task type: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var taskType models.TrainingDataType
		var count int
		if err := rows.Scan(&taskType, &count); err != nil {
			return nil, fmt.Errorf("failed to scan task type stats: %w", err)
		}
		stats.ByTaskType[taskType] = count
	}

	// By model
	rows, err = s.pool.Query(ctx, "SELECT model_used, COUNT(*) FROM training_data GROUP BY model_used")
	if err != nil {
		return nil, fmt.Errorf("failed to group by model: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var model string
		var count int
		if err := rows.Scan(&model, &count); err != nil {
			return nil, fmt.Errorf("failed to scan model stats: %w", err)
		}
		stats.ByModel[model] = count
	}

	// Date range
	var start, end *models.DateRange
	err = s.pool.QueryRow(ctx, `
		SELECT MIN(created_at), MAX(created_at)
		FROM training_data
	`).Scan(&start, &end)
	if err == nil && start != nil && end != nil {
		stats.DateRange = &models.DateRange{
			Start: start.Start,
			End:   end.End,
		}
	}

	return stats, nil
}
