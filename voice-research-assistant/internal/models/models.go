package models

import (
	"time"

	"github.com/google/uuid"
)

type Note struct {
	ID            uuid.UUID `json:"id"`
	CreatedAt     time.Time `json:"created_at"`
	LatestVersion int       `json:"latest_version"`
}

type NoteVersion struct {
	ID        uuid.UUID `json:"id"`
	NoteID    uuid.UUID `json:"note_id"`
	Version   int       `json:"version"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
	CreatedBy string    `json:"created_by"`
}

type NoteSource struct {
	ID            uuid.UUID `json:"id"`
	NoteVersionID uuid.UUID `json:"note_version_id"`
	URL           string    `json:"url"`
	Title         string    `json:"title,omitempty"`
	FetchedAt     time.Time `json:"fetched_at"`
}

type NoteDraft struct {
	ID         uuid.UUID  `json:"id"`
	Title      string     `json:"title"`
	Content    string     `json:"content"`
	CreatedAt  time.Time  `json:"created_at"`
	CreatedBy  string     `json:"created_by"`
	Status     string     `json:"status"`
	ApprovedAt *time.Time `json:"approved_at,omitempty"`
	ApprovedBy *string    `json:"approved_by,omitempty"`
}

type NoteDraftSource struct {
	ID        uuid.UUID `json:"id"`
	DraftID   uuid.UUID `json:"draft_id"`
	URL       string    `json:"url"`
	Title     string    `json:"title,omitempty"`
	FetchedAt time.Time `json:"fetched_at"`
}

type AuditLog struct {
	ID         uuid.UUID              `json:"id"`
	CreatedAt  time.Time              `json:"created_at"`
	Actor      string                 `json:"actor"`
	Action     string                 `json:"action"`
	RequestID  string                 `json:"request_id"`
	InputJSON  map[string]interface{} `json:"input_json,omitempty"`
	OutputJSON map[string]interface{} `json:"output_json,omitempty"`
	Success    bool                   `json:"success"`
	ErrorText  *string                `json:"error_text,omitempty"`
}

const (
	DraftStatusPending  = "PENDING_APPROVAL"
	DraftStatusRejected = "REJECTED"
	DraftStatusApproved = "APPROVED"
)

type Citation struct {
	URL   string `json:"url"`
	Title string `json:"title"`
}

type ResearchResponse struct {
	Summary   string     `json:"summary"`
	Citations []Citation `json:"citations"`
	DraftNote *struct {
		Title   string     `json:"title"`
		Content string     `json:"content"`
		Sources []Citation `json:"sources"`
	} `json:"draft_note,omitempty"`
}

type CreateDraftRequest struct {
	Title     string     `json:"title"`
	Content   string     `json:"content"`
	Citations []Citation `json:"citations"`
	CreatedBy string     `json:"created_by"`
}

type ApproveDraftRequest struct {
	ApprovedBy string `json:"approved_by"`
}

// ── Voice session models ──────────────────────────────────────────────────────

type VoiceSession struct {
	ID        uuid.UUID `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Status    string    `json:"status"` // "active" | "completed"
}

// ModelResponse holds one LLM's answer to a question.
type ModelResponse struct {
	Provider string `json:"provider"` // "claude", "openai", "ollama"
	Model    string `json:"model"`
	Text     string `json:"text"`
}

type VoiceTurn struct {
	ID               uuid.UUID       `json:"id"`
	SessionID        uuid.UUID       `json:"session_id"`
	TurnNumber       int             `json:"turn_number"`
	Question         string          `json:"question"`
	Answer           string          `json:"answer"`          // original first answer played
	Corrections      []string        `json:"corrections"`
	FinalAnswer      string          `json:"final_answer"`    // answer after corrections
	ModelResponses   []ModelResponse `json:"model_responses"` // all LLM answers
	SelectedProvider string          `json:"selected_provider,omitempty"` // which model user chose
	QuestionType     string          `json:"question_type"` // "research" | "personal"
	CreatedAt        time.Time       `json:"created_at"`
}
