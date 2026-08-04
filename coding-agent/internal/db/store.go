// Package db provides a lightweight file-based persistent store for Friday agent.
// It saves task history, fix records, and training data (prompt/response pairs)
// so the data can be used to train a custom model in the future.
package db

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// TaskRecord is the persisted representation of a completed agent task.
type TaskRecord struct {
	ID           string     `json:"id"`
	Query        string     `json:"query"`
	Status       string     `json:"status"`
	Summary      string     `json:"summary"`
	FilesChanged []string   `json:"files_changed,omitempty"`
	PRNumber     int        `json:"pr_number,omitempty"`
	PRURL        string     `json:"pr_url,omitempty"`
	PRTitle      string     `json:"pr_title,omitempty"`
	TestsPassed  bool       `json:"tests_passed"`
	CreatedAt    time.Time  `json:"created_at"`
	CompletedAt  *time.Time `json:"completed_at,omitempty"`
	Error        string     `json:"error,omitempty"`
}

// FixRecord captures an issue→fix→PR cycle for future training.
type FixRecord struct {
	ID        string    `json:"id"`
	TaskID    string    `json:"task_id"`
	IssueNum  int       `json:"issue_number,omitempty"`
	IssueURL  string    `json:"issue_url,omitempty"`
	IssueBody string    `json:"issue_body,omitempty"`
	FixDiff   string    `json:"fix_diff,omitempty"`
	PRURL     string    `json:"pr_url,omitempty"`
	PRNumber  int       `json:"pr_number,omitempty"`
	RepoOwner string    `json:"repo_owner"`
	RepoName  string    `json:"repo_name"`
	CreatedAt time.Time `json:"created_at"`
}

// TrainingRecord stores a prompt/response pair for future fine-tuning.
type TrainingRecord struct {
	ID           string    `json:"id"`
	TaskID       string    `json:"task_id"`
	Role         string    `json:"role"` // "planner", "executor", "reviewer"
	Prompt       string    `json:"prompt"`
	Response     string    `json:"response"`
	CreatedAt    time.Time `json:"created_at"`
	Success      bool      `json:"success"`
	QualityScore float64   `json:"quality_score,omitempty"` // 0.0–1.0
	ModelVersion string    `json:"model_version,omitempty"` // e.g. "claude-sonnet-4-6"
}

// Store is a simple JSON-file-backed database.
type Store struct {
	dir          string
	mu           sync.Mutex
	tasks        []TaskRecord
	fixes        []FixRecord
	training     []TrainingRecord
	seenComments map[string]bool // comment IDs already processed by the watcher
}

// NewStore opens (or creates) the store at the given directory.
func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create db dir: %w", err)
	}
	s := &Store{dir: dir, seenComments: map[string]bool{}}
	// Load existing data (ignore not-found errors on first run)
	_ = s.loadJSON("tasks.json", &s.tasks)
	_ = s.loadJSON("fixes.json", &s.fixes)
	_ = s.loadJSON("training.json", &s.training)
	var seen []string
	if err := s.loadJSON("seen_comments.json", &seen); err == nil {
		for _, id := range seen {
			s.seenComments[id] = true
		}
	}
	return s, nil
}

// SaveTask persists a task record (upsert by ID).
func (s *Store) SaveTask(r TaskRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, t := range s.tasks {
		if t.ID == r.ID {
			s.tasks[i] = r
			return s.saveJSON("tasks.json", s.tasks)
		}
	}
	s.tasks = append(s.tasks, r)
	return s.saveJSON("tasks.json", s.tasks)
}

// SaveFix persists a fix record.
func (s *Store) SaveFix(r FixRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fixes = append(s.fixes, r)
	return s.saveJSON("fixes.json", s.fixes)
}

// SaveTraining persists a training prompt/response pair.
func (s *Store) SaveTraining(r TrainingRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.training = append(s.training, r)
	return s.saveJSON("training.json", s.training)
}

// ListTasks returns all stored task records.
func (s *Store) ListTasks() []TaskRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]TaskRecord, len(s.tasks))
	copy(out, s.tasks)
	return out
}

// IsCommentSeen returns true if this comment ID has already been processed.
func (s *Store) IsCommentSeen(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seenComments[id]
}

// MarkCommentSeen records a comment ID as processed so it won't be re-triggered.
func (s *Store) MarkCommentSeen(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seenComments[id] = true
	ids := make([]string, 0, len(s.seenComments))
	for k := range s.seenComments {
		ids = append(ids, k)
	}
	return s.saveJSON("seen_comments.json", ids)
}

// ListFixes returns all stored fix records.
func (s *Store) ListFixes() []FixRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]FixRecord, len(s.fixes))
	copy(out, s.fixes)
	return out
}

// ListTraining returns all stored training records.
func (s *Store) ListTraining() []TrainingRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]TrainingRecord, len(s.training))
	copy(out, s.training)
	return out
}

// ListSuccessfulTraining returns training records where Success is true.
func (s *Store) ListSuccessfulTraining() []TrainingRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []TrainingRecord
	for _, r := range s.training {
		if r.Success {
			out = append(out, r)
		}
	}
	return out
}

// CountSuccessfulTasks returns the number of successful task records.
func (s *Store) CountSuccessfulTasks() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, t := range s.tasks {
		if t.Status == "completed" {
			count++
		}
	}
	return count
}

// --- helpers ---

func (s *Store) loadJSON(name string, v interface{}) error {
	data, err := os.ReadFile(filepath.Join(s.dir, name))
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

func (s *Store) saveJSON(name string, v interface{}) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.dir, name), data, 0644)
}
