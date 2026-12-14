// Package telegrambot lets the owner talk to Friday from Telegram. It long-polls
// the Bot API (no public webhook needed) and answers only messages from the
// owner's chat; everyone else is ignored. Replies come from the same agent,
// tools and confirmations as the web chat.
package telegrambot

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"
)

const maxIncoming = 2000 // characters of a user message we'll handle

type Bot struct {
	Token   string
	OwnerID string // TELEGRAM_CHAT_ID — the only chat that may talk to Friday
	// Answer produces Friday's reply to the owner's message.
	Answer func(ctx context.Context, text string) (string, error)
	Log    *zap.Logger

	apiBase string
	http    *http.Client
}

func New(token, ownerID string, answer func(context.Context, string) (string, error), log *zap.Logger) *Bot {
	return &Bot{Token: token, OwnerID: ownerID, Answer: answer, Log: log, apiBase: "https://api.telegram.org", http: &http.Client{Timeout: 45 * time.Second}}
}

type update struct {
	UpdateID int64 `json:"update_id"`
	Message  *struct {
		Chat struct {
			ID int64 `json:"id"`
		} `json:"chat"`
		From struct {
			IsBot bool `json:"is_bot"`
		} `json:"from"`
		Text string `json:"text"`
	} `json:"message"`
}

// fromOwner reports whether the update is a text message from the owner's chat.
func (b *Bot) fromOwner(u update) (string, bool) {
	if u.Message == nil || u.Message.From.IsBot || strings.TrimSpace(u.Message.Text) == "" {
		return "", false
	}
	if strconv.FormatInt(u.Message.Chat.ID, 10) != strings.TrimSpace(b.OwnerID) {
		return "", false
	}
	return strings.TrimSpace(u.Message.Text), true
}

// Run polls until ctx ends.
func (b *Bot) Run(ctx context.Context) {
	b.Log.Info("telegram: two-way chat started")
	var offset int64
	backoff := 2 * time.Second
	for ctx.Err() == nil {
		ups, err := b.getUpdates(ctx, offset)
		if err != nil {
			b.Log.Warn("telegram: polling failed", zap.Error(err))
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			if backoff < time.Minute {
				backoff *= 2
			}
			continue
		}
		backoff = 2 * time.Second
		for _, u := range ups {
			if u.UpdateID >= offset {
				offset = u.UpdateID + 1
			}
			text, ok := b.fromOwner(u)
			if !ok {
				if u.Message != nil {
					b.Log.Warn("telegram: ignored a message from another chat")
				}
				continue
			}
			b.handle(ctx, u.Message.Chat.ID, text)
		}
	}
}

func (b *Bot) handle(ctx context.Context, chatID int64, text string) {
	if len(text) > maxIncoming {
		text = text[:maxIncoming]
	}
	actx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	b.typing(actx, chatID)
	reply, err := b.Answer(actx, text)
	if err != nil {
		b.Log.Warn("telegram: answer failed", zap.Error(err))
		reply = "Sorry, I hit a problem answering that. Try again in a moment."
	}
	if err := b.send(ctx, chatID, reply); err != nil {
		b.Log.Warn("telegram: reply failed", zap.Error(err))
	}
}

func (b *Bot) call(ctx context.Context, method string, body any, out any) error {
	raw, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.apiBase+"/bot"+b.Token+"/"+method, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := b.http.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %w", method, scrub(err, b.Token))
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s: HTTP %d: %s", method, resp.StatusCode, truncate(string(data), 200))
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

func (b *Bot) getUpdates(ctx context.Context, offset int64) ([]update, error) {
	var res struct {
		OK     bool     `json:"ok"`
		Result []update `json:"result"`
	}
	err := b.call(ctx, "getUpdates", map[string]any{"offset": offset, "timeout": 25, "allowed_updates": []string{"message"}}, &res)
	return res.Result, err
}

func (b *Bot) typing(ctx context.Context, chatID int64) {
	_ = b.call(ctx, "sendChatAction", map[string]any{"chat_id": chatID, "action": "typing"}, nil)
}

// send splits long replies to fit Telegram's 4096-character limit.
func (b *Bot) send(ctx context.Context, chatID int64, text string) error {
	for _, part := range chunks(text, 3900) {
		if err := b.call(ctx, "sendMessage", map[string]any{"chat_id": chatID, "text": part, "disable_web_page_preview": true}, nil); err != nil {
			return err
		}
	}
	return nil
}

func chunks(s string, n int) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return []string{"(no reply)"}
	}
	var out []string
	for len(s) > n {
		cut := strings.LastIndex(s[:n], "\n")
		if cut < n/2 {
			cut = n
		}
		out = append(out, strings.TrimSpace(s[:cut]))
		s = strings.TrimSpace(s[cut:])
	}
	return append(out, s)
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// scrub removes the bot token from errors (Go puts the URL in them).
func scrub(err error, token string) error {
	if token == "" {
		return err
	}
	return fmt.Errorf("%s", strings.ReplaceAll(err.Error(), token, "<token>"))
}
