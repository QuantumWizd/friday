package storage

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Chat is one conversation in the history sidebar (backed by voice_sessions).
type Chat struct {
	ID        uuid.UUID `json:"id"`
	Title     string    `json:"title"`
	Folder    *string   `json:"folder,omitempty"` // set for coding chats
	UpdatedAt time.Time `json:"updated_at"`
}

type ChatMessage struct {
	Role      string    `json:"role"` // user | assistant
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}

// CreateChat starts a new, empty chat. folder is "" for normal chats.
func (s *Storage) CreateChat(ctx context.Context, folder string) (*Chat, error) {
	c := &Chat{}
	var f *string
	if folder != "" {
		f = &folder
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO voice_sessions (status, folder) VALUES ('active', $1)
		RETURNING id, title, folder, updated_at`, f,
	).Scan(&c.ID, &c.Title, &c.Folder, &c.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("create chat: %w", err)
	}
	return c, nil
}

// ListChats returns chats that have at least one message, newest first.
func (s *Storage) ListChats(ctx context.Context, limit int) ([]Chat, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT s.id, s.title, s.folder, s.updated_at
		FROM voice_sessions s
		WHERE EXISTS (SELECT 1 FROM chat_messages m WHERE m.session_id = s.id)
		ORDER BY s.updated_at DESC
		LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("list chats: %w", err)
	}
	defer rows.Close()
	chats := []Chat{}
	for rows.Next() {
		var c Chat
		if err := rows.Scan(&c.ID, &c.Title, &c.Folder, &c.UpdatedAt); err != nil {
			return nil, err
		}
		chats = append(chats, c)
	}
	return chats, rows.Err()
}

// GetChat returns a chat and all its messages, oldest first.
func (s *Storage) GetChat(ctx context.Context, id uuid.UUID) (*Chat, []ChatMessage, error) {
	c := &Chat{}
	if err := s.pool.QueryRow(ctx,
		`SELECT id, title, folder, updated_at FROM voice_sessions WHERE id = $1`, id,
	).Scan(&c.ID, &c.Title, &c.Folder, &c.UpdatedAt); err != nil {
		return nil, nil, fmt.Errorf("get chat: %w", err)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT role, content, created_at FROM chat_messages
		WHERE session_id = $1 ORDER BY created_at, id`, id)
	if err != nil {
		return nil, nil, fmt.Errorf("get chat messages: %w", err)
	}
	defer rows.Close()
	msgs := []ChatMessage{}
	for rows.Next() {
		var m ChatMessage
		if err := rows.Scan(&m.Role, &m.Content, &m.CreatedAt); err != nil {
			return nil, nil, err
		}
		msgs = append(msgs, m)
	}
	return c, msgs, rows.Err()
}

// AddChatMessage saves one message, bumps the chat to the top of the list,
// and titles the chat after its first user message.
func (s *Storage) AddChatMessage(ctx context.Context, chatID uuid.UUID, role, content string) error {
	content = sanitizeUTF8(content)
	if strings.TrimSpace(content) == "" {
		return nil
	}
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO chat_messages (session_id, role, content) VALUES ($1, $2, $3)`,
		chatID, role, content); err != nil {
		return fmt.Errorf("add chat message: %w", err)
	}
	title := ""
	if role == "user" {
		title = chatTitle(content)
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE voice_sessions
		SET updated_at = NOW(), title = CASE WHEN title = '' THEN $2 ELSE title END
		WHERE id = $1`, chatID, title)
	return err
}

func (s *Storage) RenameChat(ctx context.Context, id uuid.UUID, title string) error {
	_, err := s.pool.Exec(ctx, `UPDATE voice_sessions SET title = $2 WHERE id = $1`, id, chatTitle(title))
	return err
}

// DeleteChat removes a chat and its messages. Long-term memories that came
// from it are kept (their session link is cleared by the FK).
func (s *Storage) DeleteChat(ctx context.Context, id uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM voice_sessions WHERE id = $1`, id)
	return err
}

func chatTitle(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 80 {
		s = string(r[:80]) + "…"
	}
	return s
}
