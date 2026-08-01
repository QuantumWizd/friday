package google

import (
	"context"
	"encoding/base64"
	"fmt"
	"mime"
	"strings"
	"time"

	"google.golang.org/api/gmail/v1"
)

// Email is a simplified email for voice responses.
type Email struct {
	ID        string
	ThreadID  string
	From      string
	To        string
	Subject   string
	Snippet   string
	Body      string
	Date      time.Time
	Unread    bool
}

// ListUnread returns the most recent unread emails (max limit).
func (c *Client) ListUnread(ctx context.Context, limit int) ([]Email, error) {
	svc, err := c.GmailService(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 10
	}

	list, err := svc.Users.Messages.List("me").
		Q("is:unread in:inbox").
		MaxResults(int64(limit)).
		Do()
	if err != nil {
		return nil, fmt.Errorf("gmail list: %w", err)
	}

	var emails []Email
	for _, m := range list.Messages {
		email, err := c.fetchEmail(ctx, svc, m.Id, false)
		if err != nil {
			continue
		}
		emails = append(emails, *email)
	}
	return emails, nil
}

// ReadEmail fetches the full body of one email by ID.
func (c *Client) ReadEmail(ctx context.Context, id string) (*Email, error) {
	svc, err := c.GmailService(ctx)
	if err != nil {
		return nil, err
	}
	return c.fetchEmail(ctx, svc, id, true)
}

// SendEmail sends a plain-text email.
func (c *Client) SendEmail(ctx context.Context, to, subject, body string) error {
	svc, err := c.GmailService(ctx)
	if err != nil {
		return err
	}

	raw := fmt.Sprintf("To: %s\r\nSubject: %s\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n%s",
		to, subject, body)
	encoded := base64.URLEncoding.EncodeToString([]byte(raw))

	_, err = svc.Users.Messages.Send("me", &gmail.Message{Raw: encoded}).Do()
	if err != nil {
		return fmt.Errorf("gmail send: %w", err)
	}
	return nil
}

// MarkRead marks an email as read.
func (c *Client) MarkRead(ctx context.Context, id string) error {
	svc, err := c.GmailService(ctx)
	if err != nil {
		return err
	}
	_, err = svc.Users.Messages.Modify("me", id, &gmail.ModifyMessageRequest{
		RemoveLabelIds: []string{"UNREAD"},
	}).Do()
	return err
}

// fetchEmail retrieves one message from the API.
// If fullBody is false, only headers + snippet are fetched (faster for list views).
func (c *Client) fetchEmail(ctx context.Context, svc *gmail.Service, id string, fullBody bool) (*Email, error) {
	format := "metadata"
	if fullBody {
		format = "full"
	}
	msg, err := svc.Users.Messages.Get("me", id).Format(format).Do()
	if err != nil {
		return nil, err
	}

	email := &Email{
		ID:       msg.Id,
		ThreadID: msg.ThreadId,
		Snippet:  msg.Snippet,
	}

	for _, lbl := range msg.LabelIds {
		if lbl == "UNREAD" {
			email.Unread = true
		}
	}

	for _, h := range msg.Payload.Headers {
		switch h.Name {
		case "From":
			email.From = decodeMIMEHeader(h.Value)
		case "To":
			email.To = h.Value
		case "Subject":
			email.Subject = decodeMIMEHeader(h.Value)
		case "Date":
			email.Date, _ = time.Parse("Mon, 2 Jan 2006 15:04:05 -0700", h.Value)
			if email.Date.IsZero() {
				email.Date, _ = time.Parse("Mon, 2 Jan 2006 15:04:05 MST", h.Value)
			}
		}
	}

	if fullBody {
		email.Body = extractBody(msg.Payload)
	}
	return email, nil
}

// extractBody walks the MIME tree to find plain-text content.
func extractBody(part *gmail.MessagePart) string {
	if part == nil {
		return ""
	}
	if part.MimeType == "text/plain" && part.Body != nil && part.Body.Data != "" {
		data, err := base64.URLEncoding.DecodeString(part.Body.Data)
		if err == nil {
			return string(data)
		}
	}
	for _, p := range part.Parts {
		if body := extractBody(p); body != "" {
			return body
		}
	}
	return ""
}

func decodeMIMEHeader(v string) string {
	dec := new(mime.WordDecoder)
	decoded, err := dec.DecodeHeader(v)
	if err != nil {
		return v
	}
	return decoded
}

// FormatEmailsForSpeech turns a list of emails into a natural spoken summary.
func FormatEmailsForSpeech(emails []Email) string {
	if len(emails) == 0 {
		return "You have no unread emails."
	}
	count := len(emails)
	noun := "unread email"
	if count != 1 {
		noun = "unread emails"
	}

	var parts []string
	for i, e := range emails {
		if i >= 5 {
			break // cap voice summary at 5
		}
		from := e.From
		if idx := strings.Index(from, "<"); idx > 0 {
			from = strings.TrimSpace(from[:idx])
		}
		parts = append(parts, fmt.Sprintf("one from %s about %s", from, e.Subject))
	}

	msg := fmt.Sprintf("You have %d %s. ", count, noun)
	if len(parts) == 1 {
		msg += "It is " + parts[0] + "."
	} else {
		msg += "The most recent are: " + strings.Join(parts, "; ") + "."
	}
	return msg
}
