package learning

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// EmbeddingRecord stores a task's query vector alongside its plan summary.
type EmbeddingRecord struct {
	TaskID       string    `json:"task_id"`
	Query        string    `json:"query"`
	PlanSummary  string    `json:"plan_summary"` // analysis + approach from the plan
	Vector       []float32 `json:"vector"`
	QualityScore float64   `json:"quality_score"`
	CreatedAt    time.Time `json:"created_at"`
}

// EmbedStore persists embedding records to a JSON file on disk.
type EmbedStore struct {
	path    string
	mu      sync.RWMutex
	records []EmbeddingRecord
}

// NewEmbedStore opens (or creates) the embed store at dir/embeddings.json.
func NewEmbedStore(dir string) (*EmbedStore, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	s := &EmbedStore{path: filepath.Join(dir, "embeddings.json")}
	data, err := os.ReadFile(s.path)
	if err == nil {
		_ = json.Unmarshal(data, &s.records)
	}
	return s, nil
}

// Add appends a record and flushes to disk.
func (s *EmbedStore) Add(r EmbeddingRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = append(s.records, r)
	return s.flush()
}

// List returns a snapshot of all records.
func (s *EmbedStore) List() []EmbeddingRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]EmbeddingRecord, len(s.records))
	copy(out, s.records)
	return out
}

// Count returns the number of stored embeddings.
func (s *EmbedStore) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.records)
}

func (s *EmbedStore) flush() error {
	data, err := json.MarshalIndent(s.records, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, data, 0644)
}
