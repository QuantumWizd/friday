package alerts

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"

	"go.uber.org/zap"
)

// WebhookHandler is Meta's WhatsApp webhook. It does two things:
//   - GET: answers Meta's verification handshake (WHATSAPP_VERIFY_TOKEN);
//   - POST: logs delivery statuses (sent / delivered / failed + the error), so a
//     message that Meta "accepted" but never delivered can be diagnosed, and
//     logs that an inbound message arrived (which opens the 24h window).
//
// If WHATSAPP_APP_SECRET is set, POST bodies must carry a valid
// X-Hub-Signature-256.
func WebhookHandler(log *zap.Logger) http.HandlerFunc {
	verify := os.Getenv("WHATSAPP_VERIFY_TOKEN")
	secret := os.Getenv("WHATSAPP_APP_SECRET")
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			q := r.URL.Query()
			if verify != "" && q.Get("hub.mode") == "subscribe" &&
				subtle.ConstantTimeCompare([]byte(q.Get("hub.verify_token")), []byte(verify)) == 1 {
				w.Write([]byte(q.Get("hub.challenge")))
				return
			}
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if secret != "" {
			mac := hmac.New(sha256.New, []byte(secret))
			mac.Write(body)
			want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
			if !hmac.Equal([]byte(want), []byte(strings.TrimSpace(r.Header.Get("X-Hub-Signature-256")))) {
				http.Error(w, "bad signature", http.StatusUnauthorized)
				return
			}
		}
		logWebhook(log, body)
		w.WriteHeader(http.StatusOK)
	}
}

func logWebhook(log *zap.Logger, body []byte) {
	var p struct {
		Entry []struct {
			Changes []struct {
				Value struct {
					Statuses []struct {
						ID, Status, RecipientID string
						Errors                  []struct {
							Code    int    `json:"code"`
							Title   string `json:"title"`
							Message string `json:"message"`
						} `json:"errors"`
					} `json:"statuses"`
					Messages []struct {
						From string `json:"from"`
						Type string `json:"type"`
					} `json:"messages"`
				} `json:"value"`
			} `json:"changes"`
		} `json:"entry"`
	}
	if json.Unmarshal(body, &p) != nil {
		return
	}
	for _, e := range p.Entry {
		for _, c := range e.Changes {
			for _, s := range c.Value.Statuses {
				fields := []zap.Field{zap.String("status", s.Status), zap.String("to", s.RecipientID), zap.String("id", s.ID)}
				for _, er := range s.Errors {
					fields = append(fields, zap.Int("err_code", er.Code), zap.String("err_title", er.Title), zap.String("err_message", er.Message))
				}
				log.Info("whatsapp: delivery status", fields...)
			}
			for _, m := range c.Value.Messages {
				log.Info("whatsapp: inbound message (24h window opened)", zap.String("from", m.From), zap.String("type", m.Type))
			}
		}
	}
}
