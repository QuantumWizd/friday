package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/raghulr/voice-research-assistant/internal/agenttools"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/raghulr/voice-research-assistant/internal/memory"
	"github.com/raghulr/voice-research-assistant/internal/models"
	"github.com/raghulr/voice-research-assistant/internal/orchestrator"
	"github.com/raghulr/voice-research-assistant/internal/persona"
	"github.com/raghulr/voice-research-assistant/internal/planning"
	"github.com/raghulr/voice-research-assistant/internal/reminders"
	"github.com/raghulr/voice-research-assistant/internal/storage"
	googletools "github.com/raghulr/voice-research-assistant/internal/tools/google"
	"github.com/raghulr/voice-research-assistant/internal/voice"
)

// agentFailureMessage is spoken/captioned in place of a real answer whenever
// AgentAnswer fails (LLM rate-limited, timed out, etc.) — so the browser gets
// a spoken explanation instead of silently sliding from "thinking" back to
// "sleeping" as if the question was never heard.
const agentFailureMessage = "Sorry, I hit a snag reaching my brain just now — give it a moment and try again."

// activeTurn tracks the in-progress Q&A for one session turn.
// It is flushed to the DB when the user says "next question".
type activeTurn struct {
	TurnNumber       int
	Question         string
	ModelResponses   []models.ModelResponse // all LLM answers collected in parallel
	CurrentIndex     int                    // which response is currently being heard
	CurrentAnswer    string                 // answer currently shown (may be corrected)
	SelectedProvider string                 // provider of the response the user accepted
	Corrections      []string
}

// recentTurn is a lightweight Q+A pair kept in memory for conversation continuity.
type recentTurn struct {
	Question string
	Answer   string
}

// VoiceHandler handles all /v1/voice/* routes.
type VoiceHandler struct {
	stt          *voice.STT
	tts          *voice.TTS
	orchestrator *orchestrator.Orchestrator
	llms         []orchestrator.NamedLLM
	storage      *storage.Storage
	memory       *memory.Memory
	persona      *persona.Persona
	planning     *planning.Manager
	google       *googletools.Client // may be nil if not configured
	reminders    *reminders.Service  // may be nil if not wired
	intHandler   *IntegrationHandler // may be nil if integrations not yet wired
	logger       *zap.Logger

	mu          sync.Mutex
	active      map[uuid.UUID]*activeTurn
	turns       map[uuid.UUID]int
	recentTurns map[uuid.UUID][]recentTurn // last N Q&A pairs per session for follow-up context
}

func NewVoiceHandler(
	stt *voice.STT,
	tts *voice.TTS,
	orch *orchestrator.Orchestrator,
	llms []orchestrator.NamedLLM,
	store *storage.Storage,
	mem *memory.Memory,
	p *persona.Persona,
	planningMgr *planning.Manager,
	g *googletools.Client,
	rem *reminders.Service,
	logger *zap.Logger,
) *VoiceHandler {
	return &VoiceHandler{
		stt:          stt,
		tts:          tts,
		orchestrator: orch,
		llms:         llms,
		storage:      store,
		memory:       mem,
		persona:      p,
		planning:     planningMgr,
		google:       g,
		reminders:    rem,
		logger:       logger,
		active:       make(map[uuid.UUID]*activeTurn),
		turns:        make(map[uuid.UUID]int),
		recentTurns:  make(map[uuid.UUID][]recentTurn),
		intHandler:   nil, // set via SetIntegrationHandler after construction
	}
}

// ── routes ────────────────────────────────────────────────────────────────────

// POST /v1/voice/sessions
func (h *VoiceHandler) CreateSession(w http.ResponseWriter, r *http.Request) {
	session, err := h.storage.CreateVoiceSession(r.Context())
	if err != nil {
		h.respondError(w, http.StatusInternalServerError, "failed to create session")
		return
	}

	now := time.Now()
	greeting, _ := h.orchestrator.Greet(r.Context(), now.Hour(), now.Weekday().String())
	if greeting == "" {
		greeting = "Hello! I'm ready to help you."
	}
	// Volunteer the top proactive insight (a task due today, a gaming streak
	// reminder, etc.) right away instead of only surfacing it if the user
	// happens to click the insights strip.
	if h.intHandler != nil {
		if top := h.intHandler.TopInsight(r.Context()); top != nil {
			greeting += " Also — " + top.Message
		}
	}
	audio, _ := h.tts.Speak(r.Context(), greeting)

	h.respondJSON(w, http.StatusCreated, map[string]interface{}{
		"session_id": session.ID,
		"message":    greeting,
		"audio":      b64(audio),
	})
}

// POST /v1/voice/sessions/{id}/turn
// Accepts multipart form with field "audio" (webm/mp3/wav).
// Intent routing:
//   - "next question" / "move on"  → save turn to DB, ready for new question
//   - "next model" / "compare"     → play next LLM's answer
//   - "use this" / "select this"   → lock in current model's answer
//   - anything else, no active turn → treat as new question
//   - anything else, has active turn → treat as correction
func (h *VoiceHandler) Turn(w http.ResponseWriter, r *http.Request) {
	sessionID, err := parseSessionID(r)
	if err != nil {
		h.respondError(w, http.StatusBadRequest, "invalid session id")
		return
	}

	if err := r.ParseMultipartForm(25 << 20); err != nil {
		h.respondError(w, http.StatusBadRequest, "failed to parse form")
		return
	}
	file, header, err := r.FormFile("audio")
	if err != nil {
		h.respondError(w, http.StatusBadRequest, "audio field required")
		return
	}
	defer file.Close()

	// Transcribe
	transcript, err := h.stt.Transcribe(r.Context(), file, header.Filename)
	if err != nil {
		h.logger.Warn("transcription skipped", zap.Error(err))
		// Return a friendly no-op response so the UI doesn't show an error
		h.respondJSON(w, http.StatusOK, map[string]interface{}{
			"action":  "no_speech",
			"message": "No speech detected — please try again",
		})
		return
	}
	transcript = strings.TrimSpace(transcript)
	h.logger.Info("transcribed", zap.String("session", sessionID.String()), zap.String("text", transcript))

	// Planning mode takes priority over everything else. If a session is already
	// planning, every turn goes to the planning conversation (or concludes it) —
	// otherwise a "start planning" phrase can begin one.
	if project, ok := h.planning.Project(sessionID); ok {
		if planning.IsConclude(transcript) {
			h.handlePlanningConclude(w, r, sessionID, transcript, project)
		} else {
			h.handlePlanningConversation(w, r, sessionID, transcript, project)
		}
		return
	}
	if h.tryConfirm(w, r, sessionID, transcript) {
		return
	}
	if planning.IsStart(transcript) {
		h.handlePlanningStart(w, r, sessionID, transcript)
		return
	}

	// Route by intent
	switch {
	case isIntent(transcript, "next_question"):
		h.handleNext(w, r, sessionID)
	case isIntent(transcript, "next_model"):
		h.handleNextModel(w, r, sessionID, transcript)
	case isIntent(transcript, "select"):
		h.handleSelect(w, r, sessionID, transcript)
	case isIntent(transcript, "reminder"):
		h.handleReminder(w, r, transcript)
	case isIntent(transcript, "calendar"):
		h.handleCalendar(w, r, transcript)
	case isIntent(transcript, "email"):
		h.handleEmail(w, r, transcript)
	case isIntent(transcript, "spotify"):
		h.handleIntegration(w, r, sessionID, transcript, "spotify")
	case isIntent(transcript, "github"):
		h.handleIntegration(w, r, sessionID, transcript, "github")
	case isIntent(transcript, "openproject"):
		h.handleIntegration(w, r, sessionID, transcript, "openproject")
	case isIntent(transcript, "gaming"):
		h.handleIntegration(w, r, sessionID, transcript, "gaming")
	case isIntent(transcript, "system"):
		h.handleIntegration(w, r, sessionID, transcript, "system")
	case isIntent(transcript, "news"):
		h.handleIntegration(w, r, sessionID, transcript, "news")
	default:
		// Auto-save any previous turn before treating this as a new question.
		h.flushActiveTurn(r.Context(), sessionID)
		if answer, ok := h.persona.Classify(r.Context(), transcript, h.recentHistoryText(sessionID)); ok {
			h.handlePersonal(w, r, sessionID, transcript, answer)
		} else {
			h.handleQuestion(w, r, sessionID, transcript)
		}
	}
}

// textTurn is the body of TextTurn (see chat_handlers.go, which wraps it to
// save every message to the chat history).
func (h *VoiceHandler) textTurn(w http.ResponseWriter, r *http.Request) {
	sessionID, err := parseSessionID(r)
	if err != nil {
		h.respondError(w, http.StatusBadRequest, "invalid session id")
		return
	}
	var body struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Text == "" {
		h.respondError(w, http.StatusBadRequest, "text required")
		return
	}
	text := strings.TrimSpace(body.Text)
	h.logger.Info("text turn", zap.String("session", sessionID.String()), zap.String("text", text))

	// Planning mode takes priority over everything else (see Turn() for details).
	if project, ok := h.planning.Project(sessionID); ok {
		if planning.IsConclude(text) {
			h.handlePlanningConclude(w, r, sessionID, text, project)
		} else {
			h.handlePlanningConversation(w, r, sessionID, text, project)
		}
		return
	}
	if h.tryConfirm(w, r, sessionID, text) {
		return
	}
	if planning.IsStart(text) {
		h.handlePlanningStart(w, r, sessionID, text)
		return
	}

	switch {
	case isIntent(text, "next_question"):
		h.handleNext(w, r, sessionID)
	case isIntent(text, "next_model"):
		h.handleNextModel(w, r, sessionID, text)
	case isIntent(text, "select"):
		h.handleSelect(w, r, sessionID, text)
	case isIntent(text, "reminder"):
		h.handleReminder(w, r, text)
	case isIntent(text, "calendar"):
		h.handleCalendar(w, r, text)
	case isIntent(text, "email"):
		h.handleEmail(w, r, text)
	case isIntent(text, "spotify"):
		h.handleIntegration(w, r, sessionID, text, "spotify")
	case isIntent(text, "github"):
		h.handleIntegration(w, r, sessionID, text, "github")
	case isIntent(text, "openproject"):
		h.handleIntegration(w, r, sessionID, text, "openproject")
	case isIntent(text, "gaming"):
		h.handleIntegration(w, r, sessionID, text, "gaming")
	case isIntent(text, "system"):
		h.handleIntegration(w, r, sessionID, text, "system")
	case isIntent(text, "news"):
		h.handleIntegration(w, r, sessionID, text, "news")
	default:
		h.flushActiveTurn(r.Context(), sessionID)
		if answer, ok := h.persona.Classify(r.Context(), text, h.recentHistoryText(sessionID)); ok {
			h.handlePersonal(w, r, sessionID, text, answer)
		} else {
			h.handleQuestionText(w, r, sessionID, text)
		}
	}
}

// handleQuestionText is handleQuestion but returns text only (no TTS audio).
func (h *VoiceHandler) handleQuestionText(w http.ResponseWriter, r *http.Request, sessionID uuid.UUID, question string) {
	h.logger.Info("text question", zap.String("q", question))

	// Recent conversation history (resolves "this", "that", "explain more", etc.)
	// is passed separately from long-term semantic memory so the model always
	// prioritizes the immediate conversation over unrelated past sessions.
	history := h.recentHistoryText(sessionID)

	// RAG: semantically relevant memories from past sessions
	var memEntries []memory.Entry
	if h.memory != nil {
		if entries, err := h.memory.Search(r.Context(), question, 4); err == nil && len(entries) > 0 {
			memEntries = entries
			h.logger.Info("memory context injected", zap.Int("memories", len(entries)))
		}
	}

	// ADK+RAG: run the agentic tool-use loop
	answer, err := h.orchestrator.AgentAnswer(agenttools.WithSession(r.Context(), sessionID.String()), question, history, memEntries)
	if err != nil {
		// Respond 200 with a friendly fallback answer instead of an HTTP error —
		// askText() on the frontend only ever reads current_answer, so an error
		// response is indistinguishable from "no answer at all" and the UI just
		// goes quiet. See agentFailureMessage for the full rationale.
		h.logger.Error("agent answer failed", zap.Error(err))
		h.respondJSON(w, http.StatusOK, map[string]interface{}{
			"action":         "answer_failed",
			"transcript":     question,
			"current_answer": agentFailureMessage,
		})
		return
	}

	if h.storage != nil {
		go func() {
			record := &models.TrainingDataRecord{
				ID:        uuid.New(),
				CreatedAt: time.Now(),
				TaskType:  models.TrainingDataTypeVoiceConversation,
				Input:     question,
				Output:    answer,
				ModelUsed: "llama-4-scout",
				Validated: false,
			}
			if err := h.storage.StoreTrainingData(context.Background(), record); err != nil {
				h.logger.Warn("failed to log training data", zap.Error(err))
			}
		}()
	}

	responses := []models.ModelResponse{{Provider: "gemma", Model: "agentic", Text: answer}}

	h.mu.Lock()
	h.turns[sessionID]++
	turn := &activeTurn{
		TurnNumber:       h.turns[sessionID],
		Question:         question,
		ModelResponses:   responses,
		CurrentIndex:     0,
		CurrentAnswer:    answer,
		SelectedProvider: "gemma",
	}
	h.active[sessionID] = turn
	h.mu.Unlock()

	// Store Q+A so follow-up questions have context.
	h.appendRecentTurn(sessionID, question, answer)

	h.respondJSON(w, http.StatusOK, map[string]interface{}{
		"action":           "answered",
		"transcript":       question,
		"current_provider": "gemma",
		"current_answer":   answer,
		"all_providers":    []string{"gemma"},
		"all_answers":      responses,
		"memory_count":     len(memEntries),
	})
}

// tryConfirm answers a plain yes/no to an action Friday drafted earlier in this
// session (send mail, create an event…). Only the user's own message can do
// this; it never comes from tool or web output.
func (h *VoiceHandler) tryConfirm(w http.ResponseWriter, r *http.Request, sessionID uuid.UUID, text string) bool {
	reg := h.orchestrator.Tools()
	if reg == nil {
		return false
	}
	reply, ok := reg.Confirm(agenttools.WithSession(r.Context(), sessionID.String()), text)
	if !ok {
		return false
	}
	h.appendRecentTurn(sessionID, text, reply)
	h.respondJSON(w, http.StatusOK, map[string]interface{}{
		"action":           "answered",
		"transcript":       text,
		"current_provider": "Friday",
		"current_answer":   reply,
		"all_providers":    []string{"Friday"},
	})
	return true
}

// handlePersonal answers a personal/identity question from persona.json.
// Saves to DB with question_type="personal" so training data is tagged correctly.
func (h *VoiceHandler) handlePersonal(w http.ResponseWriter, r *http.Request, sessionID uuid.UUID, question, answer string) {
	h.logger.Info("personal question", zap.String("q", question))

	if h.storage != nil {
		go func() {
			record := &models.TrainingDataRecord{
				ID:        uuid.New(),
				CreatedAt: time.Now(),
				TaskType:  models.TrainingDataTypeVoiceConversation,
				Input:     question,
				Output:    answer,
				ModelUsed: "persona",
				Validated: false,
			}
			if err := h.storage.StoreTrainingData(context.Background(), record); err != nil {
				h.logger.Warn("failed to log personal training data", zap.Error(err))
			}
		}()
	}

	h.mu.Lock()
	h.turns[sessionID]++
	turn := &activeTurn{
		TurnNumber:       h.turns[sessionID],
		Question:         question,
		ModelResponses:   []models.ModelResponse{{Provider: "persona", Model: "persona.json", Text: answer}},
		CurrentIndex:     0,
		CurrentAnswer:    answer,
		SelectedProvider: "persona",
	}
	h.active[sessionID] = turn
	h.mu.Unlock()

	h.respondJSON(w, http.StatusOK, map[string]interface{}{
		"action":           "answered",
		"transcript":       question,
		"current_provider": "Friday",
		"current_answer":   answer,
		"all_providers":    []string{"Friday"},
		"question_type":    "personal",
	})
}

// POST /v1/voice/sessions/{id}/command — text-based shortcut for quick actions
// Body: {"text": "next model"} — used by the browser UI buttons
func (h *VoiceHandler) Command(w http.ResponseWriter, r *http.Request) {
	sessionID, err := parseSessionID(r)
	if err != nil {
		h.respondError(w, http.StatusBadRequest, "invalid session id")
		return
	}
	var body struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Text == "" {
		h.respondError(w, http.StatusBadRequest, "text required")
		return
	}
	text := strings.TrimSpace(body.Text)
	switch {
	case isIntent(text, "next_question"):
		h.handleNext(w, r, sessionID)
	case isIntent(text, "next_model"):
		h.handleNextModel(w, r, sessionID, text)
	case isIntent(text, "select"):
		h.handleSelect(w, r, sessionID, text)
	default:
		h.respondError(w, http.StatusBadRequest, "unknown command: "+text)
	}
}

// GET /v1/memory/search?q=...&limit=10
func (h *VoiceHandler) MemorySearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	if q == "" {
		h.respondError(w, http.StatusBadRequest, "q required")
		return
	}
	limit := 10
	entries, err := h.memory.Search(r.Context(), q, limit)
	if err != nil {
		h.respondError(w, http.StatusInternalServerError, "memory search failed")
		return
	}
	h.respondJSON(w, http.StatusOK, map[string]interface{}{"entries": entries, "count": len(entries)})
}

// GET /v1/memory/recent?limit=20
func (h *VoiceHandler) MemoryRecent(w http.ResponseWriter, r *http.Request) {
	entries, err := h.memory.GetRecent(r.Context(), 20)
	if err != nil {
		h.respondError(w, http.StatusInternalServerError, "memory fetch failed")
		return
	}
	total, _ := h.memory.Count(r.Context())
	h.respondJSON(w, http.StatusOK, map[string]interface{}{"entries": entries, "total": total})
}

// POST /v1/voice/tts — converts text to Friday's voice (Kokoro / OpenAI TTS)
// Body: {"text": "..."}  Returns: audio/mpeg MP3
func (h *VoiceHandler) TTS(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Text == "" {
		h.respondError(w, http.StatusBadRequest, "text required")
		return
	}
	audio, err := h.tts.Speak(r.Context(), body.Text)
	if err != nil {
		h.logger.Warn("tts failed", zap.Error(err))
		h.respondError(w, http.StatusInternalServerError, "tts failed: "+err.Error())
		return
	}
	// Detect format from magic bytes: RIFF = WAV, else assume MP3
	ct := "audio/mpeg"
	if len(audio) > 4 && string(audio[0:4]) == "RIFF" {
		ct = "audio/wav"
	}
	w.Header().Set("Content-Type", ct)
	w.WriteHeader(http.StatusOK)
	w.Write(audio)
}

// GET /v1/voice/sessions/{id}
func (h *VoiceHandler) GetSession(w http.ResponseWriter, r *http.Request) {
	sessionID, err := parseSessionID(r)
	if err != nil {
		h.respondError(w, http.StatusBadRequest, "invalid session id")
		return
	}
	session, turns, err := h.storage.GetVoiceSession(r.Context(), sessionID)
	if err != nil {
		h.respondError(w, http.StatusNotFound, "session not found")
		return
	}
	h.respondJSON(w, http.StatusOK, map[string]interface{}{
		"session": session,
		"turns":   turns,
	})
}

// ── intent handlers ───────────────────────────────────────────────────────────

func (h *VoiceHandler) handleQuestion(w http.ResponseWriter, r *http.Request, sessionID uuid.UUID, question string) {
	h.logger.Info("voice question", zap.String("q", question))

	// Recent conversation history (resolves "this", "that", "explain more", etc.)
	// is passed separately from long-term semantic memory so the model always
	// prioritizes the immediate conversation over unrelated past sessions.
	history := h.recentHistoryText(sessionID)

	// RAG: semantically relevant memories from past sessions
	var memEntries []memory.Entry
	if h.memory != nil {
		if entries, err := h.memory.Search(r.Context(), question, 4); err == nil && len(entries) > 0 {
			memEntries = entries
			h.logger.Info("memory context injected", zap.Int("memories", len(entries)))
		}
	}

	// ADK+RAG: run the agentic tool-use loop
	answer, err := h.orchestrator.AgentAnswer(agenttools.WithSession(r.Context(), sessionID.String()), question, history, memEntries)
	if err != nil {
		// Speak the failure instead of just returning an HTTP error — otherwise
		// the browser sits in "thinking" with no signal at all, then silently
		// resets to sleeping once the fetch resolves, which looks exactly like
		// Friday just ignored the question.
		h.logger.Error("agent answer failed", zap.Error(err))
		answer = agentFailureMessage
	}

	if h.storage != nil && err == nil {
		go func() {
			record := &models.TrainingDataRecord{
				ID:        uuid.New(),
				CreatedAt: time.Now(),
				TaskType:  models.TrainingDataTypeVoiceConversation,
				Input:     question,
				Output:    answer,
				ModelUsed: "llama-4-scout",
				Validated: false,
			}
			if err := h.storage.StoreTrainingData(context.Background(), record); err != nil {
				h.logger.Warn("failed to log training data", zap.Error(err))
			}
		}()
	}

	spokenAnswer := answer
	if err == nil {
		responses := []models.ModelResponse{{Provider: "gemma", Model: "agentic", Text: answer}}

		h.mu.Lock()
		h.turns[sessionID]++
		turn := &activeTurn{
			TurnNumber:       h.turns[sessionID],
			Question:         question,
			ModelResponses:   responses,
			CurrentIndex:     0,
			CurrentAnswer:    answer,
			SelectedProvider: "gemma",
		}
		h.active[sessionID] = turn
		h.mu.Unlock()

		// Store Q+A so follow-up questions ("explain more", "give an example") have context.
		h.appendRecentTurn(sessionID, question, answer)

		spokenAnswer = fmt.Sprintf("%s  — Speak a correction or say 'next question' when done.", clamp(answer, 2800))
	}
	audio, _ := h.tts.Speak(r.Context(), spokenAnswer)

	h.respondJSON(w, http.StatusOK, map[string]interface{}{
		"action":           "answered",
		"transcript":       question,
		"current_provider": "gemma",
		"current_answer":   answer,
		"all_providers":    []string{"gemma"},
		"audio":            b64(audio),
		"memory_count":     len(memEntries),
	})
}

func (h *VoiceHandler) handleNextModel(w http.ResponseWriter, r *http.Request, sessionID uuid.UUID, transcript string) {
	h.mu.Lock()
	turn := h.active[sessionID]
	if turn == nil {
		h.mu.Unlock()
		h.respondError(w, http.StatusBadRequest, "no active question — ask a question first")
		return
	}
	turn.CurrentIndex = (turn.CurrentIndex + 1) % len(turn.ModelResponses)
	resp := turn.ModelResponses[turn.CurrentIndex]
	turn.CurrentAnswer = resp.Text
	turn.SelectedProvider = resp.Provider
	allProviders := make([]string, len(turn.ModelResponses))
	for i, r := range turn.ModelResponses {
		allProviders[i] = r.Provider
	}
	idx := turn.CurrentIndex
	h.mu.Unlock()

	spokenAnswer := fmt.Sprintf(
		"Now here is %s's answer. %s  — Say 'next model' for another, speak a correction, or 'next question' when done.",
		resp.Provider,
		clamp(resp.Text, 2800),
	)
	audio, _ := h.tts.Speak(r.Context(), spokenAnswer)

	h.respondJSON(w, http.StatusOK, map[string]interface{}{
		"action":           "next_model",
		"current_provider": resp.Provider,
		"current_answer":   resp.Text,
		"index":            idx,
		"total_models":     len(allProviders),
		"all_providers":    allProviders,
		"audio":            b64(audio),
	})
}

func (h *VoiceHandler) handleSelect(w http.ResponseWriter, r *http.Request, sessionID uuid.UUID, transcript string) {
	h.mu.Lock()
	turn := h.active[sessionID]
	if turn == nil {
		h.mu.Unlock()
		h.respondError(w, http.StatusBadRequest, "no active question")
		return
	}
	provider := turn.SelectedProvider
	answer := turn.CurrentAnswer
	h.mu.Unlock()

	reply := fmt.Sprintf("Selected %s's answer. You can still correct it or say 'next question' to save and continue.", provider)
	audio, _ := h.tts.Speak(r.Context(), reply)

	h.respondJSON(w, http.StatusOK, map[string]interface{}{
		"action":            "selected",
		"selected_provider": provider,
		"answer":            answer,
		"audio":             b64(audio),
	})
}

func (h *VoiceHandler) handleCorrection(w http.ResponseWriter, r *http.Request, sessionID uuid.UUID, correction string) {
	h.logger.Info("voice correction", zap.String("correction", correction))

	h.mu.Lock()
	turn := h.active[sessionID]
	turn.Corrections = append(turn.Corrections, correction)
	currentAnswer := turn.CurrentAnswer
	h.mu.Unlock()

	corrected, err := h.orchestrator.ApplyCorrection(r.Context(), currentAnswer, correction)
	if err != nil {
		corrected = currentAnswer + "\n\nCorrection noted: " + correction
	}

	h.mu.Lock()
	turn.CurrentAnswer = corrected
	h.mu.Unlock()

	reply := fmt.Sprintf("Got it. Updated answer: %s  — Say 'next question' to save and continue.", clamp(corrected, 2500))
	audio, _ := h.tts.Speak(r.Context(), reply)

	h.respondJSON(w, http.StatusOK, map[string]interface{}{
		"action":         "corrected",
		"transcript":     correction,
		"updated_answer": corrected,
		"audio":          b64(audio),
	})
}

// SetIntegrationHandler wires the integration handler after construction.
func (h *VoiceHandler) SetIntegrationHandler(ih *IntegrationHandler) {
	h.intHandler = ih
}

// handleIntegration routes voice commands to the appropriate integration.
// For simple action commands it calls the integration directly and speaks a confirmation.
// For info queries it falls back to the LLM agent with the query as context.
func (h *VoiceHandler) handleIntegration(w http.ResponseWriter, r *http.Request, sessionID uuid.UUID, text, source string) {
	lower := strings.ToLower(text)
	ctx := r.Context()
	var reply string

	if h.intHandler == nil {
		h.handleQuestion(w, r, sessionID, text)
		return
	}

	switch source {

	// ── SPOTIFY ────────────────────────────────────────────────────────────────
	case "spotify":
		switch {
		case contains(lower, "next track", "next song", "skip"):
			if err := h.intHandler.spotify.Next(ctx); err == nil {
				reply = "Skipping to next track."
			} else {
				reply = "Could not skip. Make sure Spotify is open and playing."
			}

		case contains(lower, "previous track", "previous song", "go back"):
			if err := h.intHandler.spotify.Previous(ctx); err == nil {
				reply = "Going back to previous track."
			}

		case contains(lower, "pause", "stop music"):
			if err := h.intHandler.spotify.Pause(ctx); err == nil {
				reply = "Music paused."
			}

		case contains(lower, "resume", "unpause") || (contains(lower, "play") && !containsAny(lower, "play ", "playlist")):
			if err := h.intHandler.spotify.Play(ctx); err == nil {
				reply = "Resuming playback."
			}

		case contains(lower, "volume up"):
			if err := h.intHandler.spotify.SetVolume(ctx, 80); err == nil {
				reply = "Volume set to 80 percent."
			}

		case contains(lower, "volume down"):
			if err := h.intHandler.spotify.SetVolume(ctx, 40); err == nil {
				reply = "Volume set to 40 percent."
			}

		case contains(lower, "what's playing", "what is playing", "current song", "current track"):
			if t, err := h.intHandler.spotify.CurrentlyPlaying(ctx); err == nil && t != nil {
				status := "Playing"
				if !t.IsPlaying {
					status = "Paused on"
				}
				reply = fmt.Sprintf("%s %s by %s from the album %s.", status, t.Name, t.Artist, t.Album)
			} else {
				reply = "Nothing is playing on Spotify right now."
			}

		case contains(lower, "open playlist", "show playlist", "my playlist", "list playlist"):
			if playlists, err := h.intHandler.spotify.ListPlaylists(ctx); err == nil && len(playlists) > 0 {
				names := make([]string, 0, 5)
				for i, p := range playlists {
					if i >= 5 {
						break
					}
					names = append(names, p.Name)
				}
				reply = fmt.Sprintf("You have %d playlists. %s. Which one would you like to play?", len(playlists), joinAnd(names))
			} else {
				reply = "Could not load your playlists. Make sure Spotify is configured."
			}

		default:
			// "play [song name]" — extract after "play"
			if idx := strings.Index(lower, "play "); idx != -1 {
				query := text[idx+5:]
				if err := h.intHandler.spotify.SearchAndPlay(ctx, query); err == nil {
					reply = fmt.Sprintf("Playing %s on Spotify.", query)
				} else {
					reply = fmt.Sprintf("Could not find %s on Spotify.", query)
				}
			} else {
				reply = "What would you like to do with Spotify? You can say play, pause, next track, or open playlist."
			}
		}

	// ── GITHUB ─────────────────────────────────────────────────────────────────
	case "github":
		switch {
		case contains(lower, "pull request", "my pr", "open pr"):
			prs, err := h.intHandler.github.ListMyPRs(ctx)
			if err != nil || len(prs) == 0 {
				reply = "No open pull requests found."
			} else {
				titles := make([]string, 0, 3)
				for i, pr := range prs {
					if i >= 3 {
						break
					}
					titles = append(titles, pr.Title)
				}
				reply = fmt.Sprintf("You have %d open pull requests. %s.", len(prs), joinAnd(titles))
			}

		case contains(lower, "issue", "my issue", "assigned issue"):
			issues, err := h.intHandler.github.ListMyIssues(ctx)
			if err != nil || len(issues) == 0 {
				reply = "No issues assigned to you."
			} else {
				titles := make([]string, 0, 3)
				for i, iss := range issues {
					if i >= 3 {
						break
					}
					titles = append(titles, iss.Title)
				}
				reply = fmt.Sprintf("You have %d assigned issues. %s.", len(issues), joinAnd(titles))
			}

		case contains(lower, "commit", "recent activity", "activity", "what did i"):
			events, err := h.intHandler.github.RecentActivity(ctx)
			if err != nil || len(events) == 0 {
				reply = "No recent GitHub activity found."
			} else {
				repos := make([]string, 0, 3)
				seen := map[string]bool{}
				for _, e := range events {
					if !seen[e.Repo] && len(repos) < 3 {
						repos = append(repos, e.Repo)
						seen[e.Repo] = true
					}
				}
				reply = fmt.Sprintf("Your recent activity spans %d events. Repositories include %s.", len(events), joinAnd(repos))
			}

		case contains(lower, "star", "how many star"):
			stars, err := h.intHandler.github.TotalStars(ctx)
			if err != nil {
				reply = "Could not fetch your star count."
			} else {
				reply = fmt.Sprintf("Your repositories have earned %d stars in total.", stars)
			}

		default:
			reply = "You can ask me about your pull requests, issues, recent commits, or star count."
		}

	// ── OPENPROJECT ─────────────────────────────────────────────────────────────
	case "openproject":
		switch {
		case contains(lower, "create task", "create a task", "create ticket", "new task", "add task", "new ticket"):
			// Extract subject after the keyword
			subject := extractAfter(text, "task for", "ticket for", "task named", "task:")
			if subject == "" {
				subject = extractAfter(text, "create task", "create ticket", "new task", "add task")
			}
			subject = strings.TrimSpace(subject)
			if subject == "" {
				reply = "What should I name the task? Say: create a task for [task name]."
			} else {
				wp, err := h.intHandler.op.CreateWorkPackage(ctx, 0, subject, "")
				if err != nil {
					reply = fmt.Sprintf("Could not create task: %v", err)
				} else {
					reply = fmt.Sprintf("Task created: %s. Task ID is %d.", wp.Subject, wp.ID)
				}
			}

		case contains(lower, "due today", "what's due", "urgent"):
			tasks, err := h.intHandler.op.ListMyWorkPackages(ctx)
			if err != nil {
				reply = "Could not fetch tasks."
			} else {
				dueToday := make([]string, 0)
				for _, t := range tasks {
					if t.IsDueToday {
						dueToday = append(dueToday, t.Subject)
					}
				}
				if len(dueToday) == 0 {
					reply = "Nothing is due today. Great job!"
				} else {
					reply = fmt.Sprintf("%d task due today: %s.", len(dueToday), joinAnd(dueToday))
				}
			}

		default:
			tasks, err := h.intHandler.op.ListMyWorkPackages(ctx)
			if err != nil || len(tasks) == 0 {
				reply = "No open tasks found in OpenProject."
			} else {
				dueToday := 0
				for _, t := range tasks {
					if t.IsDueToday {
						dueToday++
					}
				}
				titles := make([]string, 0, 3)
				for i, t := range tasks {
					if i >= 3 {
						break
					}
					titles = append(titles, t.Subject)
				}
				reply = fmt.Sprintf("You have %d open tasks", len(tasks))
				if dueToday > 0 {
					reply += fmt.Sprintf(", %d due today", dueToday)
				}
				reply += fmt.Sprintf(". Top tasks: %s.", joinAnd(titles))
			}
		}

	// ── GAMING ─────────────────────────────────────────────────────────────────
	case "gaming":
		switch {
		case contains(lower, "how long today", "playtime today", "today's time", "played today"):
			today, err := h.intHandler.gaming.TodaysPlaytime(ctx)
			if err != nil || len(today) == 0 {
				reply = "No gaming sessions logged today."
			} else {
				var parts []string
				for game, mins := range today {
					parts = append(parts, fmt.Sprintf("%s for %s", game, fmtMinutes(mins)))
				}
				reply = fmt.Sprintf("Today you played %s.", strings.Join(parts, ", "))
			}

		case contains(lower, "library", "recent game", "what have i played"):
			games, err := h.intHandler.gaming.RecentGames(ctx)
			if err != nil || len(games) == 0 {
				reply = "No recent games found. Make sure your Steam API key is set."
			} else {
				names := make([]string, 0, 4)
				for i, g := range games {
					if i >= 4 {
						break
					}
					names = append(names, g.Name)
				}
				reply = fmt.Sprintf("Your recent games are %s.", joinAnd(names))
			}

		default:
			game, err := h.intHandler.gaming.CurrentGame(ctx)
			if err != nil || game == nil {
				reply = "No game is currently running. You can ask about your library or today's playtime."
			} else {
				reply = fmt.Sprintf("You are currently playing %s.", game.Name)
			}
		}

	// ── NEWS ───────────────────────────────────────────────────────────────────
	case "news":
		stories, err := h.intHandler.news.TopStories(ctx, 5)
		if err != nil || len(stories) == 0 {
			reply = "Could not fetch news right now. Check your internet connection."
		} else {
			titles := make([]string, 0, 5)
			for _, s := range stories {
				titles = append(titles, s.Title)
			}
			reply = fmt.Sprintf("Here are the top %d stories. %s", len(stories), joinAnd(titles))
		}

	// ── SYSTEM ─────────────────────────────────────────────────────────────────
	case "system":
		switch {
		case contains(lower, "top process", "what's heavy", "slow", "high cpu"):
			procs, err := h.intHandler.sys.TopProcesses(ctx, 4)
			if err != nil || len(procs) == 0 {
				reply = "Could not fetch process list."
			} else {
				names := make([]string, 0, 4)
				for _, p := range procs {
					names = append(names, fmt.Sprintf("%s at %.0f%%", p.Name, p.CPUPercent))
				}
				reply = fmt.Sprintf("Top processes by CPU: %s.", joinAnd(names))
			}

		default:
			snap, err := h.intHandler.sys.Snapshot(ctx)
			if err != nil {
				reply = "Could not read system stats."
			} else {
				reply = fmt.Sprintf("CPU is at %.0f percent. RAM is %.1f of %.1f gigabytes. Disk is %.0f percent full. Uptime is %s.",
					snap.CPUPercent, snap.MemUsedGB, snap.MemTotalGB, snap.DiskPercent,
					formatUptime(snap.UptimeSeconds))
			}
		}
	}

	if reply != "" {
		audio, _ := h.tts.Speak(ctx, reply)
		h.appendRecentTurn(sessionID, text, reply)
		h.respondJSON(w, http.StatusOK, map[string]interface{}{
			"action":         "answered",
			"transcript":     text,
			"current_answer": reply,
			"audio":          b64(audio),
		})
		return
	}

	// Fall back to LLM only if nothing matched
	h.handleQuestion(w, r, sessionID, text)
}

// contains checks if s contains any of the substrings.
func contains(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// containsAny is an alias for contains (used for readability in negation).
func containsAny(s string, subs ...string) bool { return contains(s, subs...) }

// joinAnd joins a slice with commas and "and" before the last element.
func joinAnd(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	case 2:
		return items[0] + " and " + items[1]
	default:
		return strings.Join(items[:len(items)-1], ", ") + ", and " + items[len(items)-1]
	}
}

// extractAfter extracts the text that follows the first matching keyword.
func extractAfter(text string, keywords ...string) string {
	lower := strings.ToLower(text)
	for _, kw := range keywords {
		if idx := strings.Index(lower, kw); idx != -1 {
			return strings.TrimSpace(text[idx+len(kw):])
		}
	}
	return ""
}

// fmtMinutes converts minutes to "Xh Ym" or "Ym" string.
func fmtMinutes(mins int) string {
	if mins >= 60 {
		return fmt.Sprintf("%dh %dm", mins/60, mins%60)
	}
	return fmt.Sprintf("%dm", mins)
}

func formatUptime(seconds uint64) string {
	d := seconds / 86400
	h := (seconds % 86400) / 3600
	m := (seconds % 3600) / 60
	if d > 0 {
		return fmt.Sprintf("%dd %dh", d, h)
	}
	return fmt.Sprintf("%dh %dm", h, m)
}

// ═══════════════════════════════════════
//  PLANNING MODE
//  (shared with the WebRTC path — see internal/planning and internal/webrtc/peer.go)
// ═══════════════════════════════════════

// handlePlanningStart enters planning mode for a named project.
func (h *VoiceHandler) handlePlanningStart(w http.ResponseWriter, r *http.Request, sessionID uuid.UUID, text string) {
	// Extract project name from: "planning mode for X" or "start planning X"
	projectName := planning.ExtractProjectName(text)
	if projectName == "" {
		projectName = "Unnamed_Project"
	}
	h.planning.Start(sessionID, projectName)

	greeting := fmt.Sprintf(
		"Planning mode activated for %s. Let's build your Business Requirements Document. "+
			"To start — could you give me a brief overview of what this project aims to achieve?",
		strings.ReplaceAll(projectName, "_", " "),
	)

	audio, _ := h.tts.Speak(r.Context(), greeting)
	h.planning.AppendTurn(sessionID, text, greeting)
	h.planning.SaveTurn(projectName, text, greeting)

	h.respondJSON(w, http.StatusOK, map[string]interface{}{
		"action":         "planning_started",
		"project":        projectName,
		"transcript":     text,
		"current_answer": greeting,
		"audio":          b64(audio),
	})
}

// handlePlanningConversation handles turns while in planning mode.
func (h *VoiceHandler) handlePlanningConversation(w http.ResponseWriter, r *http.Request, sessionID uuid.UUID, text, projectName string) {
	answer, err := h.orchestrator.PlainAnswer(r.Context(), planning.SystemPrompt, h.planning.ChatHistory(sessionID), text)
	if err != nil {
		h.logger.Warn("planning response failed", zap.Error(err))
		h.respondError(w, http.StatusInternalServerError, "planning response failed")
		return
	}

	h.planning.AppendTurn(sessionID, text, answer)
	h.planning.SaveTurn(projectName, text, answer)

	audio, _ := h.tts.Speak(r.Context(), answer)
	h.respondJSON(w, http.StatusOK, map[string]interface{}{
		"action":         "planning_response",
		"project":        projectName,
		"transcript":     text,
		"current_answer": answer,
		"audio":          b64(audio),
	})
}

// handlePlanningConclude exits planning mode and triggers BRD generation.
func (h *VoiceHandler) handlePlanningConclude(w http.ResponseWriter, r *http.Request, sessionID uuid.UUID, text, projectName string) {
	_, turns := h.planning.Conclude(sessionID)

	if projectName == "" {
		h.respondError(w, http.StatusBadRequest, "no active planning session")
		return
	}

	transcript := planning.BuildTranscriptJSON(turns)
	h.planning.SaveTranscript(projectName, transcript)
	h.planning.GenerateBRD(sessionID, projectName, turns)

	msg := fmt.Sprintf(
		"Planning session concluded for %s. I'm generating your BRD document now — "+
			"it'll be saved to the database in a minute, downloadable from the planning BRDs list. "+
			"All conversation data has been saved to the database for model training.",
		strings.ReplaceAll(projectName, "_", " "),
	)
	audio, _ := h.tts.Speak(r.Context(), msg)

	h.respondJSON(w, http.StatusOK, map[string]interface{}{
		"action":         "planning_concluded",
		"project":        projectName,
		"transcript":     text,
		"current_answer": msg,
		"audio":          b64(audio),
	})
}

// recentContext returns the last N turns of the session as memory.Entry objects so the
// LLM can resolve follow-up references like "explain this more" or "give an example".
// It always returns the most recent turns regardless of semantic similarity.
// recentHistoryText returns the last few Q&A pairs for this session as plain
// text ("User: ...\nFriday: ...\n\n"), or "" if there's no history yet.
func (h *VoiceHandler) recentHistoryText(sessionID uuid.UUID) string {
	const maxRecent = 3
	h.mu.Lock()
	turns := h.recentTurns[sessionID]
	h.mu.Unlock()

	if len(turns) == 0 {
		return ""
	}
	start := len(turns) - maxRecent
	if start < 0 {
		start = 0
	}
	var sb strings.Builder
	sb.WriteString("Recent conversation history (most recent last):\n")
	for _, t := range turns[start:] {
		sb.WriteString("User: ")
		sb.WriteString(t.Question)
		sb.WriteString("\nFriday: ")
		sb.WriteString(t.Answer)
		sb.WriteString("\n\n")
	}
	return strings.TrimSpace(sb.String())
}

// appendRecentTurn stores a completed Q+A pair for this session (capped at 5 turns).
func (h *VoiceHandler) appendRecentTurn(sessionID uuid.UUID, question, answer string) {
	const cap = 5
	h.mu.Lock()
	defer h.mu.Unlock()
	turns := h.recentTurns[sessionID]
	turns = append(turns, recentTurn{Question: question, Answer: answer})
	if len(turns) > cap {
		turns = turns[len(turns)-cap:]
	}
	h.recentTurns[sessionID] = turns
}

// flushActiveTurn saves the current active turn to DB and memory, then clears it.
// Called automatically before each new question so users never need to say "next question".
func (h *VoiceHandler) flushActiveTurn(ctx context.Context, sessionID uuid.UUID) {
	h.mu.Lock()
	turn := h.active[sessionID]
	delete(h.active, sessionID)
	h.mu.Unlock()

	if turn == nil {
		return
	}
	qt := "research"
	if turn.SelectedProvider == "persona" {
		qt = "personal"
	}
	vt := &models.VoiceTurn{
		ID:               uuid.New(),
		SessionID:        sessionID,
		TurnNumber:       turn.TurnNumber,
		Question:         turn.Question,
		Answer:           turn.ModelResponses[0].Text,
		Corrections:      turn.Corrections,
		FinalAnswer:      turn.CurrentAnswer,
		ModelResponses:   turn.ModelResponses,
		SelectedProvider: turn.SelectedProvider,
		QuestionType:     qt,
		CreatedAt:        time.Now(),
	}
	if err := h.storage.SaveVoiceTurn(ctx, vt); err != nil {
		h.logger.Error("failed to save voice turn", zap.Error(err))
	}
	if h.memory != nil {
		sid := sessionID
		if err := h.memory.Store(ctx, memory.Entry{
			Type:       memory.TypeConversation,
			Content:    turn.Question + " " + turn.CurrentAnswer,
			Summary:    memory.MakeSummary(turn.Question, turn.CurrentAnswer),
			SessionID:  &sid,
			TurnNumber: turn.TurnNumber,
		}); err != nil {
			h.logger.Warn("failed to store memory", zap.Error(err))
		} else {
			preview := turn.Question
			if len(preview) > 50 {
				preview = preview[:50]
			}
			h.logger.Info("memory stored", zap.String("q", preview))
		}
	}
}

func (h *VoiceHandler) handleNext(w http.ResponseWriter, r *http.Request, sessionID uuid.UUID) {
	h.flushActiveTurn(r.Context(), sessionID)

	reply := "Saved. Ask your next question whenever you're ready."
	audio, _ := h.tts.Speak(r.Context(), reply)

	h.respondJSON(w, http.StatusOK, map[string]interface{}{
		"action":  "next_question",
		"message": reply,
		"saved":   true,
		"audio":   b64(audio),
	})
}

// ── Reminder handler ──────────────────────────────────────────────────────────

func (h *VoiceHandler) handleReminder(w http.ResponseWriter, r *http.Request, text string) {
	if h.reminders == nil {
		h.respondJSON(w, http.StatusOK, map[string]interface{}{
			"action": "answered", "current_provider": "Friday",
			"current_answer": "Reminder system is not initialised.",
		})
		return
	}

	remindAt, message, err := h.reminders.ParseTime(text)
	if err != nil {
		h.logger.Warn("reminder parse failed", zap.Error(err))
		reply := "I couldn't figure out the date or time. Try saying something like: remind me on 20th April to attend the meeting."
		h.respondJSON(w, http.StatusOK, map[string]interface{}{
			"action": "answered", "current_provider": "Friday",
			"current_answer": reply,
		})
		return
	}

	_, err = h.reminders.Store(r.Context(), message, remindAt)
	if err != nil {
		h.logger.Error("reminder store failed", zap.Error(err))
		h.respondJSON(w, http.StatusOK, map[string]interface{}{
			"action": "answered", "current_provider": "Friday",
			"current_answer": "Sorry, I couldn't save that reminder.",
		})
		return
	}

	reply := reminders.FormatConfirmation(message, remindAt)
	h.logger.Info("reminder set", zap.String("message", message), zap.Time("at", remindAt))

	h.respondJSON(w, http.StatusOK, map[string]interface{}{
		"action":           "answered",
		"current_provider": "Friday",
		"current_answer":   reply,
		"all_providers":    []string{"Friday"},
	})
}

// ── Calendar & Email handlers ─────────────────────────────────────────────────

func (h *VoiceHandler) handleCalendar(w http.ResponseWriter, r *http.Request, text string) {
	if h.google == nil || !h.google.IsAuthorised(r.Context()) {
		reply := "Google Calendar is not connected. Visit localhost:7080/auth/google to link your account."
		h.respondJSON(w, http.StatusOK, map[string]interface{}{"action": "answered", "current_provider": "Friday", "current_answer": reply})
		return
	}

	lower := strings.ToLower(text)
	var reply string
	var err error

	switch {
	case strings.Contains(lower, "today"):
		events, e := h.google.ListToday(r.Context())
		err = e
		if e == nil {
			reply = googletools.FormatEventsForSpeech(events, "today")
		}
	case strings.Contains(lower, "week") || strings.Contains(lower, "upcoming") || strings.Contains(lower, "next"):
		events, e := h.google.ListUpcoming(r.Context(), 7)
		err = e
		if e == nil {
			reply = googletools.FormatEventsForSpeech(events, "this week")
		}
	case strings.Contains(lower, "tomorrow"):
		events, e := h.google.ListUpcoming(r.Context(), 2)
		err = e
		if e == nil {
			// Filter to tomorrow only
			tomorrow := time.Now().Add(24 * time.Hour)
			var filtered []googletools.CalendarEvent
			for _, ev := range events {
				if ev.Start.Day() == tomorrow.Day() {
					filtered = append(filtered, ev)
				}
			}
			reply = googletools.FormatEventsForSpeech(filtered, "tomorrow")
		}
	default:
		events, e := h.google.ListToday(r.Context())
		err = e
		if e == nil {
			reply = googletools.FormatEventsForSpeech(events, "today")
		}
	}

	if err != nil {
		h.logger.Warn("calendar error", zap.Error(err))
		reply = "Sorry, I had trouble accessing your calendar. " + err.Error()
	}

	h.respondJSON(w, http.StatusOK, map[string]interface{}{
		"action":           "answered",
		"current_provider": "Google Calendar",
		"current_answer":   reply,
		"all_providers":    []string{"Google Calendar"},
	})
}

func (h *VoiceHandler) handleEmail(w http.ResponseWriter, r *http.Request, text string) {
	if h.google == nil || !h.google.IsAuthorised(r.Context()) {
		reply := "Gmail is not connected. Visit localhost:7080/auth/google to link your account."
		h.respondJSON(w, http.StatusOK, map[string]interface{}{"action": "answered", "current_provider": "Friday", "current_answer": reply})
		return
	}

	lower := strings.ToLower(text)
	var reply string
	var err error

	switch {
	case strings.Contains(lower, "unread") || strings.Contains(lower, "check") || strings.Contains(lower, "inbox") || strings.Contains(lower, "new"):
		emails, e := h.google.ListUnread(r.Context(), 10)
		err = e
		if e == nil {
			reply = googletools.FormatEmailsForSpeech(emails)
		}
	case strings.Contains(lower, "send") || strings.Contains(lower, "write") || strings.Contains(lower, "draft"):
		reply = "To send an email, use the Email panel on the page and fill in the recipient, subject, and message."
	default:
		emails, e := h.google.ListUnread(r.Context(), 5)
		err = e
		if e == nil {
			reply = googletools.FormatEmailsForSpeech(emails)
		}
	}

	if err != nil {
		h.logger.Warn("gmail error", zap.Error(err))
		reply = "Sorry, I had trouble accessing your email. " + err.Error()
	}

	h.respondJSON(w, http.StatusOK, map[string]interface{}{
		"action":           "answered",
		"current_provider": "Gmail",
		"current_answer":   reply,
		"all_providers":    []string{"Gmail"},
	})
}

// ── helpers ───────────────────────────────────────────────────────────────────

type intentClass int

const (
	intentNextQuestion intentClass = iota
	intentNextModel
	intentSelect
	intentOther
)

// intentKeywords lists the trigger phrases per intent category. Matching uses
// word-boundary regexes (see intentPatterns below), not raw substring search —
// naive strings.Contains previously misfired on phrases like "programming"
// (contains "ram") or "my problem" (contains "my pr"), routing real research
// questions into the system-status / GitHub handlers instead of answering them.
var intentKeywords = map[string][]string{
	"reminder":      {"remind me", "set a reminder", "don't forget", "dont forget", "remind me to", "remind me about", "reminder for", "reminder on", "don't let me forget"},
	"calendar":      {"calendar", "schedule", "meeting", "appointment", "what do i have", "what's on", "what is on", "am i free", "am i busy", "events today", "events tomorrow", "events this week", "upcoming events"},
	"email":         {"email", "gmail", "inbox", "unread", "check my mail", "check mail", "send an email", "write an email", "any messages", "new messages"},
	"next_question": {"next question", "move on", "let's move on", "let me go", "skip", "i'm done", "save and continue", "continue", "go to next"},
	"next_model":    {"next model", "another model", "compare", "what does", "hear another", "other model", "different model", "show me another"},
	"select":        {"use this", "select this", "this one", "go with this", "i'll use this", "choose this"},
	"spotify":       {"spotify", "music", "song", "playlist", "next track", "pause music", "play music", "volume up", "volume down", "what's playing", "what is playing", "shuffle"},
	"github":        {"github", "pull request", "my pr", "open issue", "my issue", "my commits", "code review", "repository", "open source", "starred repo", "my stars"},
	"openproject":   {"ticket", "openproject", "work package", "my task", "my tasks", "due today", "sprint", "backlog", "create a task", "show tickets"},
	"gaming":        {"game", "gaming", "steam", "playing", "playtime", "game library", "gaming session", "how long have i played", "launch game"},
	"system":        {"cpu", "memory usage", "ram", "disk space", "system status", "computer slow", "top processes", "uptime", "how much memory", "what's my cpu"},
	"news":          {"news", "headlines", "top stories", "what's happening", "latest news", "hacker news", "tech news", "current events"},
}

// intentPatterns is intentKeywords compiled into word-boundary regexes, built once at startup.
var intentPatterns = compileIntentPatterns()

func compileIntentPatterns() map[string][]*regexp.Regexp {
	out := make(map[string][]*regexp.Regexp, len(intentKeywords))
	for kind, phrases := range intentKeywords {
		patterns := make([]*regexp.Regexp, len(phrases))
		for i, phrase := range phrases {
			patterns[i] = regexp.MustCompile(`\b` + regexp.QuoteMeta(phrase) + `\b`)
		}
		out[kind] = patterns
	}
	return out
}

func isIntent(text, kind string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	for _, re := range intentPatterns[kind] {
		if re.MatchString(lower) {
			return true
		}
	}
	return false
}

func (h *VoiceHandler) hasTurn(sessionID uuid.UUID) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, ok := h.active[sessionID]
	return ok
}

func nextProviders(providers []string, current int) string {
	var others []string
	for i, p := range providers {
		if i != current {
			others = append(others, p)
		}
	}
	if len(others) == 0 {
		return "no other models available"
	}
	return strings.Join(others, " and ")
}

func clamp(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

func b64(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	return base64.StdEncoding.EncodeToString(data)
}

func parseSessionID(r *http.Request) (uuid.UUID, error) {
	return uuid.Parse(chi.URLParam(r, "id"))
}

func (h *VoiceHandler) respondJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

func (h *VoiceHandler) respondError(w http.ResponseWriter, status int, message string) {
	h.respondJSON(w, status, map[string]string{"error": message})
}
