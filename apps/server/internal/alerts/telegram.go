package alerts

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// Telegram sends alerts through a Telegram bot. Unlike WhatsApp it needs no
// business verification and has no 24-hour window; errors come back
// synchronously, so a failed send can fall back to ntfy.
//
// Setup: create a bot with @BotFather, message it once, then set
// TELEGRAM_BOT_TOKEN and TELEGRAM_CHAT_ID (your chat with the bot).
type Telegram struct {
	Token, ChatID string
	apiBase       string
	http          *http.Client
}

func NewTelegramFromEnv() *Telegram {
	return &Telegram{
		Token:   strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN")),
		ChatID:  strings.TrimSpace(os.Getenv("TELEGRAM_CHAT_ID")),
		apiBase: "https://api.telegram.org",
		http:    &http.Client{Timeout: 15 * time.Second},
	}
}

func (t *Telegram) Configured() bool { return t != nil && t.Token != "" && t.ChatID != "" }

func (t *Telegram) payload(text, link string) map[string]any {
	p := map[string]any{"chat_id": t.ChatID, "text": text, "disable_web_page_preview": true}
	if strings.HasPrefix(link, "https://") {
		// Inline buttons only accept public https URLs.
		p["reply_markup"] = map[string]any{"inline_keyboard": [][]map[string]string{{{"text": "Open in Friday", "url": link}}}}
	} else if link != "" {
		p["text"] = text + "\n" + link
	}
	return p
}

func (t *Telegram) Send(ctx context.Context, text, link string) error {
	if !t.Configured() {
		return fmt.Errorf("telegram not configured")
	}
	b, _ := json.Marshal(t.payload(text, link))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.apiBase+"/bot"+t.Token+"/sendMessage", bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := t.http.Do(req)
	if err != nil {
		// The URL contains the bot token; don't leak it through the error.
		return fmt.Errorf("telegram: request failed")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("telegram HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}
