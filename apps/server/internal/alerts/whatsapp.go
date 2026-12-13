// Package alerts watches paper positions and real holdings against their
// AI-suggested stop-loss / target and pushes a WhatsApp message (with a link
// back to Friday) when a level is hit.
package alerts

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

// WhatsApp sends messages through Meta's WhatsApp Cloud API.
//
// Business-initiated messages outside the 24h customer-service window must use
// an approved template. Set WHATSAPP_TEMPLATE to the template name; its body
// must take exactly two variables: {{1}} = the alert text, {{2}} = the link,
// e.g.  "Friday alert: {{1}} — open {{2}} to review and act."
// Create it with numbered ({{1}}, {{2}}) variables, not named ones.
// Without WHATSAPP_TEMPLATE a plain text message is sent, which WhatsApp only
// delivers if you messaged the business number in the last 24 hours (handy
// for first-time testing).
type WhatsApp struct {
	Token, PhoneNumberID, To string
	Template, Lang           string
	APIVersion               string
	http                     *http.Client
}

func NewWhatsAppFromEnv() *WhatsApp {
	lang := os.Getenv("WHATSAPP_TEMPLATE_LANG")
	if lang == "" {
		lang = "en"
	}
	ver := os.Getenv("WHATSAPP_API_VERSION")
	if ver == "" {
		ver = "v23.0"
	}
	return &WhatsApp{
		APIVersion:    ver,
		Token:         os.Getenv("WHATSAPP_TOKEN"),
		PhoneNumberID: os.Getenv("WHATSAPP_PHONE_NUMBER_ID"),
		To:            strings.TrimPrefix(strings.TrimSpace(os.Getenv("WHATSAPP_TO")), "+"),
		Template:      os.Getenv("WHATSAPP_TEMPLATE"),
		Lang:          lang,
		http:          &http.Client{Timeout: 15 * time.Second},
	}
}

func (w *WhatsApp) Configured() bool {
	return w != nil && w.Token != "" && w.PhoneNumberID != "" && w.To != ""
}

var spaces = regexp.MustCompile(`\s{2,}`)

// param makes text safe for a template variable (no newlines/tabs, no runs of
// spaces — WhatsApp rejects those).
func param(s string) string {
	s = strings.NewReplacer("\n", " · ", "\r", " ", "\t", " ").Replace(s)
	return strings.TrimSpace(spaces.ReplaceAllString(s, " "))
}

func (w *WhatsApp) payload(text, link string) map[string]any {
	base := map[string]any{"messaging_product": "whatsapp", "to": w.To}
	if w.Template != "" {
		base["type"] = "template"
		base["template"] = map[string]any{
			"name":     w.Template,
			"language": map[string]string{"code": w.Lang},
			"components": []any{map[string]any{
				"type": "body",
				"parameters": []any{
					map[string]string{"type": "text", "text": param(text)},
					map[string]string{"type": "text", "text": link},
				},
			}},
		}
		return base
	}
	base["type"] = "text"
	body := text
	if link != "" {
		body += "\n" + link
	}
	base["text"] = map[string]any{"body": body, "preview_url": true}
	return base
}

func (w *WhatsApp) Send(ctx context.Context, text, link string) error {
	if !w.Configured() {
		return fmt.Errorf("whatsapp not configured")
	}
	b, _ := json.Marshal(w.payload(text, link))
	url := "https://graph.facebook.com/" + w.APIVersion + "/" + w.PhoneNumberID + "/messages"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+w.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := w.http.Do(req)
	if err != nil {
		return fmt.Errorf("whatsapp: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("whatsapp HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}
