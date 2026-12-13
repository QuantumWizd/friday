package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"
)

// ChatRoutes is the ChatGPT-style history API: list / open / rename / delete
// chats. Messages are sent through TextTurn, which saves them as they happen.
func (h *VoiceHandler) ChatRoutes(r chi.Router) {
	r.Get("/", h.ListChats)
	r.Post("/", h.CreateChat)
	r.Get("/{id}", h.GetChat)
	r.Patch("/{id}", h.RenameChat)
	r.Delete("/{id}", h.DeleteChat)
}

func chatID(r *http.Request) (uuid.UUID, error) { return uuid.Parse(chi.URLParam(r, "id")) }

// GET /v1/chats
func (h *VoiceHandler) ListChats(w http.ResponseWriter, r *http.Request) {
	chats, err := h.storage.ListChats(r.Context(), 300)
	if err != nil {
		h.logger.Error("list chats failed", zap.Error(err))
		h.respondError(w, http.StatusInternalServerError, "failed to load chats")
		return
	}
	h.respondJSON(w, http.StatusOK, map[string]interface{}{"chats": chats})
}

// POST /v1/chats {"folder"?: "/path"} — a new, empty chat.
func (h *VoiceHandler) CreateChat(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Folder string `json:"folder"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	c, err := h.storage.CreateChat(r.Context(), body.Folder)
	if err != nil {
		h.logger.Error("create chat failed", zap.Error(err))
		h.respondError(w, http.StatusInternalServerError, "failed to create chat")
		return
	}
	h.respondJSON(w, http.StatusCreated, c)
}

// GET /v1/chats/{id} — the chat and its messages. Also restores the chat's
// recent turns as conversation context, so follow-ups still work after a
// server restart.
func (h *VoiceHandler) GetChat(w http.ResponseWriter, r *http.Request) {
	id, err := chatID(r)
	if err != nil {
		h.respondError(w, http.StatusBadRequest, "invalid chat id")
		return
	}
	c, msgs, err := h.storage.GetChat(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		h.respondError(w, http.StatusNotFound, "chat not found")
		return
	}
	if err != nil {
		h.logger.Error("get chat failed", zap.Error(err))
		h.respondError(w, http.StatusInternalServerError, "failed to load chat")
		return
	}

	h.mu.Lock()
	if len(h.recentTurns[id]) == 0 {
		var turns []recentTurn
		for i := 0; i+1 < len(msgs); i++ {
			if msgs[i].Role == "user" && msgs[i+1].Role == "assistant" {
				turns = append(turns, recentTurn{Question: msgs[i].Content, Answer: msgs[i+1].Content})
				i++
			}
		}
		if len(turns) > 5 {
			turns = turns[len(turns)-5:]
		}
		h.recentTurns[id] = turns
		h.turns[id] = len(turns)
	}
	h.mu.Unlock()

	h.respondJSON(w, http.StatusOK, map[string]interface{}{"chat": c, "messages": msgs})
}

// PATCH /v1/chats/{id} {"title": "..."}
func (h *VoiceHandler) RenameChat(w http.ResponseWriter, r *http.Request) {
	id, err := chatID(r)
	var body struct {
		Title string `json:"title"`
	}
	if err != nil || json.NewDecoder(r.Body).Decode(&body) != nil || strings.TrimSpace(body.Title) == "" {
		h.respondError(w, http.StatusBadRequest, `body must be {"title": "..."}`)
		return
	}
	if err := h.storage.RenameChat(r.Context(), id, body.Title); err != nil {
		h.respondError(w, http.StatusInternalServerError, "failed to rename chat")
		return
	}
	h.respondJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// DELETE /v1/chats/{id}
func (h *VoiceHandler) DeleteChat(w http.ResponseWriter, r *http.Request) {
	id, err := chatID(r)
	if err != nil {
		h.respondError(w, http.StatusBadRequest, "invalid chat id")
		return
	}
	if err := h.storage.DeleteChat(r.Context(), id); err != nil {
		h.respondError(w, http.StatusInternalServerError, "failed to delete chat")
		return
	}
	h.mu.Lock()
	delete(h.recentTurns, id)
	delete(h.active, id)
	delete(h.turns, id)
	h.mu.Unlock()
	h.respondJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// POST /v1/voice/sessions/{id}/text-turn {"text": "..."}
//
// Runs the normal turn (intents, research agent, planning...) and then saves
// the question and Friday's reply to the chat history. The turn is also
// committed to voice_turns + long-term memory right away: previously that
// only happened when the *next* question arrived, so the last exchange of
// every chat was never saved.
func (h *VoiceHandler) TextTurn(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	r.Body = io.NopCloser(bytes.NewReader(body))
	var req struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(body, &req)

	cw := &captureWriter{ResponseWriter: w, status: http.StatusOK}
	h.textTurn(cw, r)

	sessionID, err := parseSessionID(r)
	question := strings.TrimSpace(req.Text)
	if err != nil || question == "" || cw.status >= 400 {
		return
	}
	var resp map[string]interface{}
	_ = json.Unmarshal(cw.buf.Bytes(), &resp)
	answer := firstString(resp, "current_answer", "answer", "message")

	// Save in the background so the reply reaches the browser immediately.
	// (flushActiveTurn takes the turn under a lock, so it can't double-save
	// if the next question's own flush gets there first.)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		h.flushActiveTurn(ctx, sessionID)
		if err := h.storage.AddChatMessage(ctx, sessionID, "user", question); err != nil {
			h.logger.Warn("failed to save chat message", zap.Error(err))
			return
		}
		if err := h.storage.AddChatMessage(ctx, sessionID, "assistant", answer); err != nil {
			h.logger.Warn("failed to save chat reply", zap.Error(err))
		}
	}()
}

// POST /v1/voice/transcribe (multipart "audio") → {"text": "..."}.
// Speech-to-text only; the UI then sends the text like a typed message.
func (h *VoiceHandler) Transcribe(w http.ResponseWriter, r *http.Request) {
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
	text, err := h.stt.Transcribe(r.Context(), file, header.Filename)
	if err != nil {
		h.logger.Info("transcription produced no text", zap.Error(err))
		h.respondJSON(w, http.StatusOK, map[string]string{"text": ""})
		return
	}
	h.respondJSON(w, http.StatusOK, map[string]string{"text": strings.TrimSpace(text)})
}

// captureWriter passes a response through while keeping a copy of it.
type captureWriter struct {
	http.ResponseWriter
	buf    bytes.Buffer
	status int
}

func (c *captureWriter) WriteHeader(code int) {
	c.status = code
	c.ResponseWriter.WriteHeader(code)
}

func (c *captureWriter) Write(b []byte) (int, error) {
	c.buf.Write(b)
	return c.ResponseWriter.Write(b)
}

func firstString(m map[string]interface{}, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}
