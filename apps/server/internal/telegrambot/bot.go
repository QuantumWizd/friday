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
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"
)

const maxIncoming = 2000 // characters of a user message we'll handle

type Bot struct {
	Token   string
	OwnerID string // TELEGRAM_CHAT_ID — the numeric id of the owner; the only private chat that may talk to Friday
	// Answer produces Friday's reply to the owner's message.
	Answer func(ctx context.Context, text string) (string, error)
	// Commands are slash commands (name without the slash, lower case), e.g.
	// "portfolio". They run instead of the model; args is the rest of the line.
	Commands map[string]CommandFunc
	// StatePath keeps the last handled update id across restarts, so Telegram
	// re-delivering an old update can never run an action twice.
	StatePath string
	Log       *zap.Logger

	apiBase string
	http    *http.Client
	mu      sync.Mutex
	handled map[int64]bool
}

// CommandFunc answers one slash command.
type CommandFunc func(ctx context.Context, args string) (string, error)

func New(token, ownerID string, answer func(context.Context, string) (string, error), log *zap.Logger) *Bot {
	return &Bot{Token: token, OwnerID: ownerID, Answer: answer, Log: log, apiBase: "https://api.telegram.org", http: &http.Client{Timeout: 45 * time.Second},
		handled: map[int64]bool{}}
}

// Valid reports whether the bot is configured safely: a token and a numeric
// owner id. A missing or non-numeric owner id means nobody may talk to it.
func (b *Bot) Valid() error {
	if strings.TrimSpace(b.Token) == "" {
		return fmt.Errorf("no bot token")
	}
	if n, err := strconv.ParseInt(strings.TrimSpace(b.OwnerID), 10, 64); err != nil || n <= 0 {
		return fmt.Errorf("TELEGRAM_CHAT_ID must be the owner's numeric id")
	}
	return nil
}

type update struct {
	UpdateID int64 `json:"update_id"`
	Message  *struct {
		Chat struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		} `json:"chat"`
		From struct {
			ID    int64 `json:"id"`
			IsBot bool  `json:"is_bot"`
		} `json:"from"`
		Text string `json:"text"`
	} `json:"message"`
}

// fromOwner reports whether the update is a text message from the owner, in
// their private chat. Groups and channels (even ones the owner is in), other
// users, bots, and a missing or non-numeric owner id are all rejected before
// any model, tool or data is touched.
func (b *Bot) fromOwner(u update) (string, bool) {
	if u.Message == nil || u.Message.From.IsBot || strings.TrimSpace(u.Message.Text) == "" {
		return "", false
	}
	owner, err := strconv.ParseInt(strings.TrimSpace(b.OwnerID), 10, 64)
	if err != nil || owner <= 0 {
		return "", false
	}
	m := u.Message
	if m.Chat.Type != "private" || m.Chat.ID != owner || m.From.ID != owner {
		return "", false
	}
	return strings.TrimSpace(m.Text), true
}

func (b *Bot) loadOffset() int64 {
	if b.StatePath == "" {
		return 0
	}
	raw, err := os.ReadFile(b.StatePath)
	if err != nil {
		return 0
	}
	n, _ := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	return n
}

func (b *Bot) saveOffset(n int64) {
	if b.StatePath == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(b.StatePath), 0o755)
	_ = os.WriteFile(b.StatePath, []byte(strconv.FormatInt(n, 10)), 0o600)
}

// Run polls until ctx ends.
func (b *Bot) Run(ctx context.Context) {
	if err := b.Valid(); err != nil {
		b.Log.Warn("telegram: two-way chat NOT started", zap.Error(err))
		return
	}
	b.Log.Info("telegram: two-way chat started")
	offset := b.loadOffset()
	if b.handled == nil {
		b.handled = map[int64]bool{}
	}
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
			// At most once: the update is marked handled (and saved) BEFORE it is
			// acted on, so a crash or a redelivery can never repeat an action.
			if u.UpdateID < offset || b.handled[u.UpdateID] {
				continue
			}
			b.handled[u.UpdateID] = true
			if len(b.handled) > 2000 {
				b.handled = map[int64]bool{u.UpdateID: true}
			}
			offset = u.UpdateID + 1
			b.saveOffset(offset)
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
	var reply string
	var err error
	if cmd, args, ok := parseCommand(text); ok {
		reply, err = b.command(actx, cmd, args)
	} else {
		reply, err = b.Answer(actx, text)
	}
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

// parseCommand splits "/learn@FridayBot black holes" into ("learn", "black holes").
func parseCommand(text string) (cmd, args string, ok bool) {
	if !strings.HasPrefix(text, "/") {
		return "", "", false
	}
	first, rest, _ := strings.Cut(text, " ")
	first = strings.TrimPrefix(first, "/")
	if i := strings.Index(first, "@"); i >= 0 {
		first = first[:i]
	}
	return strings.ToLower(first), strings.TrimSpace(rest), first != ""
}

func (b *Bot) command(ctx context.Context, cmd, args string) (string, error) {
	if f, ok := b.Commands[cmd]; ok {
		return f(ctx, args)
	}
	names := make([]string, 0, len(b.Commands))
	for n := range b.Commands {
		names = append(names, "/"+n)
	}
	sort.Strings(names)
	return "I don't know /" + cmd + ". Commands: " + strings.Join(names, ", ") + ". Or just talk to me.", nil
}

// send splits long replies to fit Telegram's 4096-character limit.
func (b *Bot) send(ctx context.Context, chatID int64, text string) error {
	for _, part := range chunks(text, 3900) {
		var err error
		for attempt := 0; attempt < 3; attempt++ { // bounded retries
			if err = b.call(ctx, "sendMessage", map[string]any{"chat_id": chatID, "text": part, "disable_web_page_preview": true}, nil); err == nil {
				break
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt+1) * 300 * time.Millisecond):
			}
		}
		if err != nil {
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
