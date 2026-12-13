// Package planning tracks "project planning" voice sessions (the friday-planner
// BRD workflow) so the same logic works identically whether a turn arrives over
// the WebRTC path (internal/webrtc) or the HTTP fallback path (internal/api).
package planning

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/raghulr/voice-research-assistant/internal/integrations/ntfy"
	"github.com/raghulr/voice-research-assistant/internal/models"
	"github.com/raghulr/voice-research-assistant/internal/storage"
	"github.com/raghulr/voice-research-assistant/internal/tools"
)

// brdPathPattern matches generate_brd.py's "BRD_PATH=<path>" success line.
var brdPathPattern = regexp.MustCompile(`(?m)^BRD_PATH=(.+)$`)

// brdVersionPattern extracts the version number from a "BRD_v{N}.docx" filename.
var brdVersionPattern = regexp.MustCompile(`BRD_v(\d+)\.docx$`)

// SystemPrompt is the instruction set the LLM follows while a planning session is active.
const SystemPrompt = `You are Friday, an expert AI project planning assistant conducting a structured planning session.

Your job:
1. Ask ONE focused question at a time to understand the project fully.
2. Probe for: objectives, stakeholders, functional requirements, non-functional requirements, constraints, timeline, and success criteria.
3. Keep responses to 2-3 sentences max. Be professional and concise.
4. Avoid repeating questions. Build on previous answers.
5. When the user says "conclude" or "generate BRD", acknowledge and confirm you have enough information.

Do NOT answer general questions during planning mode. Stay focused on uncovering project requirements.`

// Turn is one exchange in a planning conversation, used both for LLM context and
// for assembling the final transcript handed to the BRD generator.
type Turn struct {
	Question string
	Answer   string
}

// Manager tracks which voice sessions are currently in an active planning session
// (sessionID → project name + accumulated turns), shared across every transport.
type Manager struct {
	mu      sync.Mutex
	active  map[uuid.UUID]string
	history map[uuid.UUID][]Turn

	storage *storage.Storage
	ntfy    *ntfy.Client
	logger  *zap.Logger
}

// NewManager creates a planning Manager. store may be nil (training-data logging
// becomes a no-op); logger may be nil (BRD-generation logging becomes a no-op);
// notifier may be nil or unconfigured (BRD-ready push notification becomes a no-op).
func NewManager(store *storage.Storage, notifier *ntfy.Client, logger *zap.Logger) *Manager {
	return &Manager{
		active:  make(map[uuid.UUID]string),
		history: make(map[uuid.UUID][]Turn),
		storage: store,
		ntfy:    notifier,
		logger:  logger,
	}
}

// IsStart reports whether text is a "begin planning" trigger phrase.
func IsStart(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	for _, t := range []string{"planning mode", "planning session", "start planning", "project planning"} {
		if strings.Contains(lower, t) {
			return true
		}
	}
	return false
}

// IsConclude reports whether text is a "wrap up and generate the BRD" trigger phrase.
func IsConclude(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	for _, t := range []string{"conclude", "generate brd", "finish planning", "create brd", "we're done planning", "done planning", "end planning"} {
		if strings.Contains(lower, t) {
			return true
		}
	}
	return false
}

// ExtractProjectName pulls the project name out of a "planning mode for X" style phrase.
func ExtractProjectName(text string) string {
	lower := strings.ToLower(text)
	for _, prefix := range []string{"planning mode for ", "planning session for ", "start planning ", "plan for "} {
		if idx := strings.Index(lower, prefix); idx != -1 {
			name := strings.TrimSpace(text[idx+len(prefix):])
			name = strings.TrimRight(name, ".,!?")
			return strings.ReplaceAll(strings.TrimSpace(name), " ", "_")
		}
	}
	return ""
}

// Start begins tracking a planning session for sessionID, clearing any prior history.
func (m *Manager) Start(sessionID uuid.UUID, project string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.active[sessionID] = project
	m.history[sessionID] = nil
}

// Project returns the active project name for sessionID, and whether one is active.
func (m *Manager) Project(sessionID uuid.UUID) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.active[sessionID]
	return p, ok
}

// Turns returns a copy of the active session's exchanges so far.
func (m *Manager) Turns(sessionID uuid.UUID) []Turn {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Turn(nil), m.history[sessionID]...)
}

// AppendTurn records a completed exchange for the active planning session.
func (m *Manager) AppendTurn(sessionID uuid.UUID, question, answer string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.history[sessionID] = append(m.history[sessionID], Turn{Question: question, Answer: answer})
}

// ChatHistory returns the accumulated planning-session turns as chat messages
// (user/assistant pairs), formatted identically regardless of which transport
// handled each turn — for use with Orchestrator.PlainAnswer.
func (m *Manager) ChatHistory(sessionID uuid.UUID) []tools.ChatMessage {
	m.mu.Lock()
	turns := append([]Turn(nil), m.history[sessionID]...)
	m.mu.Unlock()

	messages := make([]tools.ChatMessage, 0, len(turns)*2)
	for _, t := range turns {
		messages = append(messages,
			tools.ChatMessage{Role: "user", Content: t.Question},
			tools.ChatMessage{Role: "assistant", Content: t.Answer},
		)
	}
	return messages
}

// Conclude stops tracking sessionID and returns its project name and full turn history.
func (m *Manager) Conclude(sessionID uuid.UUID) (project string, turns []Turn) {
	m.mu.Lock()
	defer m.mu.Unlock()
	project = m.active[sessionID]
	turns = m.history[sessionID]
	delete(m.active, sessionID)
	delete(m.history, sessionID)
	return project, turns
}

// SaveTurn persists a single planning exchange to the training-data table (fire-and-forget).
func (m *Manager) SaveTurn(project, userText, fridayText string) {
	if m.storage == nil {
		return
	}
	go func() {
		record := &models.TrainingDataRecord{
			ID:        uuid.New(),
			CreatedAt: time.Now(),
			TaskType:  models.TrainingDataTypePlanning,
			Input:     fmt.Sprintf("[Project: %s]\n[User]: %s", project, userText),
			Output:    fridayText,
			ModelUsed: "gemma",
			Validated: false,
		}
		if err := m.storage.StoreTrainingData(context.Background(), record); err != nil && m.logger != nil {
			m.logger.Warn("planning: failed to save turn", zap.Error(err))
		}
	}()
}

// SaveTranscript persists the full planning session as one training-data record.
func (m *Manager) SaveTranscript(project, transcript string) {
	if m.storage == nil {
		return
	}
	go func() {
		record := &models.TrainingDataRecord{
			ID:        uuid.New(),
			CreatedAt: time.Now(),
			TaskType:  models.TrainingDataTypePlanning,
			Input:     fmt.Sprintf("[Full planning session for: %s]", project),
			Output:    transcript,
			ModelUsed: "gemma",
			Validated: false,
		}
		_ = m.storage.StoreTrainingData(context.Background(), record)
	}()
}

// BuildTranscriptJSON serialises turns into the {"speaker","text"} array shape
// that friday-planner/generate_brd.py expects.
func BuildTranscriptJSON(turns []Turn) string {
	type entry struct {
		Speaker string `json:"speaker"`
		Text    string `json:"text"`
	}
	entries := make([]entry, 0, len(turns)*2)
	for _, t := range turns {
		entries = append(entries, entry{"User", t.Question}, entry{"Friday", t.Answer})
	}
	b, _ := json.Marshal(entries)
	return string(b)
}

// GenerateBRD calls the Python BRD generator as a background subprocess.
// sessionID keys the temp transcript file so concurrent sessions can't collide.
func (m *Manager) GenerateBRD(sessionID uuid.UUID, projectName string, turns []Turn) {
	go func() {
		plannerPath := findFridayPlannerPath()
		if plannerPath == "" {
			if m.logger != nil {
				m.logger.Warn("planning: friday-planner not found, skipping BRD generation")
			}
			return
		}

		transcript := BuildTranscriptJSON(turns)
		transcriptFile := filepath.Join(os.TempDir(), fmt.Sprintf("planning-%s-%s.json", projectName, sessionID))
		if err := os.WriteFile(transcriptFile, []byte(transcript), 0644); err != nil {
			if m.logger != nil {
				m.logger.Error("planning: failed to write transcript for BRD", zap.Error(err))
			}
			return
		}
		defer os.Remove(transcriptFile)

		cmd := exec.Command(plannerPython(plannerPath),
			filepath.Join(plannerPath, "generate_brd.py"),
			"--project", projectName,
			"--transcript", transcriptFile,
		)
		cmd.Dir = plannerPath
		out, err := cmd.CombinedOutput()
		if err != nil {
			if m.logger != nil {
				m.logger.Warn("planning: BRD generation failed", zap.Error(err), zap.String("output", string(out)))
			}
			return
		}
		if m.logger != nil {
			m.logger.Info("planning: BRD generated", zap.String("project", projectName))
		}

		m.saveBRDToDB(context.Background(), projectName, transcript, string(out))
	}()
}

// saveBRDToDB reads the .docx/.json files generate_brd.py just wrote to local
// disk and stores them in Postgres, since that local disk doesn't survive a
// deploy/restart on platforms like Railway. Parses the "BRD_PATH=<path>" line
// generate_brd.py prints on success to find the file.
func (m *Manager) saveBRDToDB(ctx context.Context, projectName, transcript, subprocessOutput string) {
	if m.storage == nil {
		return
	}
	match := brdPathPattern.FindStringSubmatch(subprocessOutput)
	if len(match) < 2 {
		if m.logger != nil {
			m.logger.Warn("planning: could not find BRD_PATH in generator output — not saved to database", zap.String("project", projectName))
		}
		return
	}
	docxPath := strings.TrimSpace(match[1])

	docxData, err := os.ReadFile(docxPath)
	if err != nil {
		if m.logger != nil {
			m.logger.Error("planning: failed to read generated BRD file", zap.Error(err), zap.String("path", docxPath))
		}
		return
	}

	var jsonData []byte
	jsonPath := strings.TrimSuffix(docxPath, filepath.Ext(docxPath)) + ".json"
	if b, err := os.ReadFile(jsonPath); err == nil {
		jsonData = b
	}

	version := 1
	if vm := brdVersionPattern.FindStringSubmatch(docxPath); len(vm) == 2 {
		if v, err := strconv.Atoi(vm[1]); err == nil {
			version = v
		}
	}

	doc := &models.BRDDocument{
		ID:          uuid.New(),
		ProjectName: projectName,
		Version:     version,
		Filename:    filepath.Base(docxPath),
		DocxData:    docxData,
		JSONData:    jsonData,
		Transcript:  transcript,
		CreatedAt:   time.Now(),
	}
	if err := m.storage.SaveBRD(ctx, doc); err != nil {
		if m.logger != nil {
			m.logger.Error("planning: failed to save BRD to database", zap.Error(err))
		}
		return
	}
	if m.logger != nil {
		m.logger.Info("planning: BRD saved to database", zap.String("project", projectName), zap.Int("version", version))
	}

	// Push a notification now that the BRD actually exists in the database —
	// this is the real "done" point. Generation runs as a background subprocess
	// that can take a minute or more, so by the time it finishes the user may
	// well have closed the tab or walked away; this reaches them regardless.
	if m.ntfy != nil && m.ntfy.IsConfigured() {
		title := "BRD Ready"
		msg := fmt.Sprintf("%s (v%d) has been generated and saved.", strings.ReplaceAll(projectName, "_", " "), version)
		if err := m.ntfy.Notify(ctx, title, msg); err != nil && m.logger != nil {
			m.logger.Warn("planning: ntfy notification failed", zap.Error(err))
		}
	}
}

// RegenerateBRD re-runs BRD generation for a project from the transcript the
// generator saved last time (friday-planner/projects/<project>/session_transcript.json)
// — for when a previous attempt failed (model down, network, …).
func (m *Manager) RegenerateBRD(projectName string) error {
	if !safeProject.MatchString(projectName) {
		return fmt.Errorf("invalid project name")
	}
	plannerPath := findFridayPlannerPath()
	if plannerPath == "" {
		return fmt.Errorf("friday-planner not found")
	}
	raw, err := os.ReadFile(filepath.Join(plannerPath, "projects", projectName, "session_transcript.json"))
	if err != nil {
		return fmt.Errorf("no saved planning transcript for %s", projectName)
	}
	var entries []struct {
		Speaker string `json:"speaker"`
		Text    string `json:"text"`
	}
	if err := json.Unmarshal(raw, &entries); err != nil {
		return fmt.Errorf("saved transcript is unreadable: %w", err)
	}
	var turns []Turn
	for i := 0; i < len(entries); i++ {
		if entries[i].Speaker != "User" {
			continue
		}
		t := Turn{Question: entries[i].Text}
		if i+1 < len(entries) && entries[i+1].Speaker != "User" {
			t.Answer = entries[i+1].Text
			i++
		}
		turns = append(turns, t)
	}
	if len(turns) == 0 {
		return fmt.Errorf("saved transcript for %s is empty", projectName)
	}
	m.GenerateBRD(uuid.New(), projectName, turns)
	return nil
}

var safeProject = regexp.MustCompile(`^[A-Za-z0-9_\-]{1,120}$`)

// plannerPython prefers the planner's own virtualenv (it has python-docx,
// openai, …) and falls back to python3 on PATH (the Docker image's venv).
func plannerPython(plannerPath string) string {
	for _, p := range []string{
		filepath.Join(plannerPath, ".venv", "bin", "python"),
		filepath.Join(plannerPath, "venv", "bin", "python"),
	} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "python3"
}

func findFridayPlannerPath() string {
	// The server runs from apps/server (monorepo), so the full friday-planner
	// project is at ../../friday-planner; ./friday-planner-brd is the vendored
	// copy that ships in the Docker image (which also sets FRIDAY_PLANNER_PATH).
	candidates := []string{
		os.Getenv("FRIDAY_PLANNER_PATH"),
		"../../friday-planner",
		"../friday-planner",
		"./friday-planner",
		"./friday-planner-brd",
	}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		abs, err := filepath.Abs(c)
		if err != nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(abs, "generate_brd.py")); err == nil {
			return abs
		}
	}
	return ""
}
