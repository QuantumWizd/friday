package models

import (
	"time"

	"github.com/google/uuid"
)

// BRDDocument is a generated Business Requirements Document from a planning
// session, stored in Postgres so it survives ephemeral-filesystem deploys.
type BRDDocument struct {
	ID          uuid.UUID `json:"id"`
	ProjectName string    `json:"project_name"`
	Version     int       `json:"version"`
	Filename    string    `json:"filename"`
	DocxData    []byte    `json:"-"`
	JSONData    []byte    `json:"json_data,omitempty"`
	Transcript  string    `json:"transcript,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// BRDSummary is BRDDocument without the file bytes, for list views.
type BRDSummary struct {
	ID          uuid.UUID `json:"id"`
	ProjectName string    `json:"project_name"`
	Version     int       `json:"version"`
	Filename    string    `json:"filename"`
	CreatedAt   time.Time `json:"created_at"`
}
