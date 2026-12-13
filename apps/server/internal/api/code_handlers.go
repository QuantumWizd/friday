package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/raghulr/voice-research-assistant/internal/codeagent"
	customMiddleware "github.com/raghulr/voice-research-assistant/internal/middleware"
	"github.com/raghulr/voice-research-assistant/internal/storage"
)

// CodeHandler exposes the folder-based coding agent. Every route is
// localhost-only: it reads/writes files and runs (user-approved) commands.
type CodeHandler struct {
	agent  *codeagent.Manager
	store  *storage.Storage
	logger *zap.Logger
}

func NewCodeHandler(agent *codeagent.Manager, store *storage.Storage, logger *zap.Logger) *CodeHandler {
	return &CodeHandler{agent: agent, store: store, logger: logger}
}

func (h *CodeHandler) Routes(r chi.Router) {
	r.Use(customMiddleware.LocalOnly)
	r.Get("/browse", h.Browse)
	r.Post("/sessions", h.CreateSession)
	r.Post("/sessions/{id}/messages", h.Message)
	r.Post("/sessions/{id}/approve", h.Approve)
}

func (h *CodeHandler) writeJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

// GET /v1/code/browse?path=/Users/me/projects — subfolders, for the folder picker.
func (h *CodeHandler) Browse(w http.ResponseWriter, r *http.Request) {
	abs, dirs, err := codeagent.BrowseDirs(r.URL.Query().Get("path"))
	if err != nil {
		h.writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]interface{}{
		"path": abs, "parent": filepath.Dir(abs), "dirs": dirs,
	})
}

// POST /v1/code/sessions {"folder": "/abs/path"} starts a new coding chat;
// {"chat_id": "..."} resumes a saved one (after a restart, say), giving the
// agent the chat's earlier messages as context.
func (h *CodeHandler) CreateSession(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Folder string `json:"folder"`
		ChatID string `json:"chat_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || (req.Folder == "" && req.ChatID == "") {
		h.writeJSON(w, http.StatusBadRequest, map[string]string{"error": `body must be {"folder": "/path/to/project"} or {"chat_id": "..."}`})
		return
	}

	var history []codeagent.Message
	if req.ChatID != "" {
		id, err := uuid.Parse(req.ChatID)
		if err != nil {
			h.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid chat_id"})
			return
		}
		chat, msgs, err := h.store.GetChat(r.Context(), id)
		if err != nil || chat.Folder == nil {
			h.writeJSON(w, http.StatusNotFound, map[string]string{"error": "coding chat not found"})
			return
		}
		req.Folder = *chat.Folder
		for _, m := range msgs {
			history = append(history, codeagent.Message{Role: m.Role, Content: m.Content})
		}
	}

	// Validate the folder before creating a chat record for it.
	if _, err := codeagent.NewWorkspace(req.Folder); err != nil {
		h.writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if req.ChatID == "" {
		chat, err := h.store.CreateChat(r.Context(), req.Folder)
		if err != nil {
			h.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to create chat"})
			return
		}
		req.ChatID = chat.ID.String()
	}

	s, err := h.agent.NewSession(req.Folder, req.ChatID, history)
	if err != nil {
		h.writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	h.logger.Info("code session started", zap.String("session", s.ID), zap.String("chat", req.ChatID), zap.String("folder", s.WS.Root))
	h.writeJSON(w, http.StatusCreated, map[string]string{
		"session_id": s.ID, "chat_id": req.ChatID, "folder": s.WS.Root, "name": filepath.Base(s.WS.Root), "model": h.agent.Model(),
	})
}

// saveMessage records a coding-chat message in the history.
func (h *CodeHandler) saveMessage(s *codeagent.Session, role, content string) {
	id, err := uuid.Parse(s.ChatID)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := h.store.AddChatMessage(ctx, id, role, content); err != nil {
		h.logger.Warn("failed to save coding chat message", zap.Error(err))
	}
}

// POST /v1/code/sessions/{id}/messages {"text": "..."} — streams the agent's
// progress as server-sent events until it replies.
func (h *CodeHandler) Message(w http.ResponseWriter, r *http.Request) {
	s, ok := h.agent.Get(chi.URLParam(r, "id"))
	if !ok {
		h.writeJSON(w, http.StatusNotFound, map[string]string{"error": "session not found — pick the folder again"})
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Text == "" {
		h.writeJSON(w, http.StatusBadRequest, map[string]string{"error": `body must be {"text": "..."}`})
		return
	}
	if s.Busy() {
		h.writeJSON(w, http.StatusConflict, map[string]string{"error": "Friday is still working on the previous message"})
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	rc := http.NewResponseController(w)
	// A run can take far longer than the server's WriteTimeout (waiting on
	// the LLM, or on the user to approve a command).
	_ = rc.SetWriteDeadline(time.Time{})
	w.WriteHeader(http.StatusOK)

	h.saveMessage(s, "user", req.Text)
	emit := func(ev codeagent.Event) {
		if ev.Type == "message" {
			h.saveMessage(s, "assistant", ev.Text)
		}
		data, _ := json.Marshal(ev)
		fmt.Fprintf(w, "data: %s\n\n", data)
		_ = rc.Flush()
	}
	if err := h.agent.Run(r.Context(), s, req.Text, emit); err != nil {
		h.logger.Warn("code agent run failed", zap.String("session", s.ID), zap.Error(err))
		emit(codeagent.Event{Type: "error", Text: err.Error()})
	}
	emit(codeagent.Event{Type: "done"})
}

// POST /v1/code/sessions/{id}/approve {"id": "<tool call id>", "approve": true}
func (h *CodeHandler) Approve(w http.ResponseWriter, r *http.Request) {
	s, ok := h.agent.Get(chi.URLParam(r, "id"))
	if !ok {
		h.writeJSON(w, http.StatusNotFound, map[string]string{"error": "session not found"})
		return
	}
	var req struct {
		ID      string `json:"id"`
		Approve bool   `json:"approve"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID == "" {
		h.writeJSON(w, http.StatusBadRequest, map[string]string{"error": `body must be {"id": "...", "approve": true|false}`})
		return
	}
	if err := s.Approve(req.ID, req.Approve); err != nil {
		h.writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	h.logger.Info("code command decision", zap.String("session", s.ID), zap.Bool("approved", req.Approve))
	h.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
