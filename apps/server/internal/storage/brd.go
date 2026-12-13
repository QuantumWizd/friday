package storage

import (
	"context"
	"fmt"

	"github.com/raghulr/voice-research-assistant/internal/models"
)

// SaveBRD stores a generated BRD document (Word doc bytes + raw JSON + transcript).
func (s *Storage) SaveBRD(ctx context.Context, doc *models.BRDDocument) error {
	query := `
		INSERT INTO brd_documents (id, project_name, version, filename, docx_data, json_data, transcript, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (project_name, version) DO UPDATE
		SET filename = EXCLUDED.filename, docx_data = EXCLUDED.docx_data,
		    json_data = EXCLUDED.json_data, transcript = EXCLUDED.transcript
	`
	_, err := s.pool.Exec(ctx, query,
		doc.ID, doc.ProjectName, doc.Version, doc.Filename,
		doc.DocxData, doc.JSONData, doc.Transcript, doc.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("failed to save BRD: %w", err)
	}
	return nil
}

// GetLatestBRD returns the highest-version BRD for a project.
func (s *Storage) GetLatestBRD(ctx context.Context, projectName string) (*models.BRDDocument, error) {
	return s.getBRD(ctx,
		`SELECT id, project_name, version, filename, docx_data, json_data, transcript, created_at
		 FROM brd_documents WHERE project_name=$1 ORDER BY version DESC LIMIT 1`,
		projectName)
}

// GetBRD returns a specific version of a project's BRD.
func (s *Storage) GetBRD(ctx context.Context, projectName string, version int) (*models.BRDDocument, error) {
	return s.getBRD(ctx,
		`SELECT id, project_name, version, filename, docx_data, json_data, transcript, created_at
		 FROM brd_documents WHERE project_name=$1 AND version=$2`,
		projectName, version)
}

func (s *Storage) getBRD(ctx context.Context, query string, args ...interface{}) (*models.BRDDocument, error) {
	var doc models.BRDDocument
	err := s.pool.QueryRow(ctx, query, args...).Scan(
		&doc.ID, &doc.ProjectName, &doc.Version, &doc.Filename,
		&doc.DocxData, &doc.JSONData, &doc.Transcript, &doc.CreatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to get BRD: %w", err)
	}
	return &doc, nil
}

// ListBRDs returns metadata (no file bytes) for all saved BRDs, most recent first.
func (s *Storage) ListBRDs(ctx context.Context) ([]models.BRDSummary, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, project_name, version, filename, created_at
		 FROM brd_documents ORDER BY created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("failed to list BRDs: %w", err)
	}
	defer rows.Close()

	var out []models.BRDSummary
	for rows.Next() {
		var b models.BRDSummary
		if err := rows.Scan(&b.ID, &b.ProjectName, &b.Version, &b.Filename, &b.CreatedAt); err != nil {
			return nil, fmt.Errorf("failed to scan BRD row: %w", err)
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
