// Package reminders manages Friday's reminder system.
//
// Reminders are stored in Postgres with a remind_at timestamp.
// A background goroutine polls every 30 seconds for due reminders and
// pushes them to all connected browsers via the SSE Hub.
package reminders

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/olebedev/when"
	"github.com/olebedev/when/rules/common"
	"github.com/olebedev/when/rules/en"
	"go.uber.org/zap"
)

// Reminder is one stored reminder.
type Reminder struct {
	ID          uuid.UUID  `json:"id"`
	Message     string     `json:"message"`
	RemindAt    time.Time  `json:"remind_at"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	TriggeredAt *time.Time `json:"triggered_at,omitempty"`
}

// Service manages reminder storage and firing.
type Service struct {
	pool   *pgxpool.Pool
	hub    *Hub
	logger *zap.Logger
	parser *when.Parser
}

func New(pool *pgxpool.Pool, hub *Hub, logger *zap.Logger) *Service {
	w := when.New(nil)
	w.Add(en.All...)
	w.Add(common.All...)

	return &Service{pool: pool, hub: hub, logger: logger, parser: w}
}

// ParseTime extracts a time.Time from natural language text.
// e.g. "on 20th April", "tomorrow at 3pm", "in 2 hours", "next Monday at 9am"
func (s *Service) ParseTime(text string) (time.Time, string, error) {
	now := time.Now()

	// when library parses relative/absolute dates from free text
	result, err := s.parser.Parse(text, now)
	if err != nil || result == nil {
		return time.Time{}, "", fmt.Errorf("could not understand the date/time in: %q", text)
	}

	t := result.Time

	// If no time-of-day was specified and the date is today or future,
	// default to 9:00 AM so reminders fire at a sensible hour.
	hour, min, sec := t.Clock()
	if hour == 0 && min == 0 && sec == 0 {
		t = time.Date(t.Year(), t.Month(), t.Day(), 9, 0, 0, 0, t.Location())
	}

	if t.Before(now) {
		return time.Time{}, "", fmt.Errorf("that time (%s) is in the past", t.Format("Jan 2 at 3:04 PM"))
	}

	// Extract the message part: everything after common "remind me [to/about/that/on]" preamble
	msg := extractMessage(text, result.Index)
	if msg == "" {
		msg = text
	}

	return t, msg, nil
}

// Store saves a new reminder.
func (s *Service) Store(ctx context.Context, message string, remindAt time.Time) (*Reminder, error) {
	r := &Reminder{
		ID:        uuid.New(),
		Message:   message,
		RemindAt:  remindAt,
		Status:    "pending",
		CreatedAt: time.Now(),
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO reminders (id, message, remind_at, status, created_at)
		VALUES ($1, $2, $3, 'pending', $4)
	`, r.ID, r.Message, r.RemindAt, r.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("store reminder: %w", err)
	}
	return r, nil
}

// ListUpcoming returns pending reminders ordered by soonest first.
func (s *Service) ListUpcoming(ctx context.Context) ([]Reminder, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, message, remind_at, status, created_at, triggered_at
		FROM reminders WHERE status = 'pending'
		ORDER BY remind_at ASC LIMIT 50
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var reminders []Reminder
	for rows.Next() {
		var r Reminder
		if err := rows.Scan(&r.ID, &r.Message, &r.RemindAt, &r.Status, &r.CreatedAt, &r.TriggeredAt); err != nil {
			return nil, err
		}
		reminders = append(reminders, r)
	}
	return reminders, rows.Err()
}

// Dismiss marks a reminder as dismissed.
func (s *Service) Dismiss(ctx context.Context, id uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE reminders SET status='dismissed', dismissed_at=NOW() WHERE id=$1
	`, id)
	return err
}

// StartPoller runs a goroutine that checks for due reminders every 30 seconds
// and pushes them to the SSE hub.
func (s *Service) StartPoller(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()

		// Check immediately on start too
		s.fireDue(ctx)

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.fireDue(ctx)
			}
		}
	}()
	s.logger.Info("reminder poller started (checking every 30s)")
}

func (s *Service) fireDue(ctx context.Context) {
	rows, err := s.pool.Query(ctx, `
		UPDATE reminders
		SET status='triggered', triggered_at=NOW()
		WHERE status='pending' AND remind_at <= NOW()
		RETURNING id, message, remind_at
	`)
	if err != nil {
		s.logger.Warn("reminder poll error", zap.Error(err))
		return
	}
	defer rows.Close()

	for rows.Next() {
		var id uuid.UUID
		var message string
		var remindAt time.Time
		if err := rows.Scan(&id, &message, &remindAt); err != nil {
			continue
		}
		s.logger.Info("reminder fired", zap.String("message", message))
		s.hub.Broadcast(Event{
			Type:    "reminder",
			ID:      id.String(),
			Message: message,
			Time:    remindAt.Format("Jan 2 at 3:04 PM"),
		})
	}
}

// FormatConfirmation returns a spoken confirmation for a newly set reminder.
func FormatConfirmation(message string, remindAt time.Time) string {
	now := time.Now()
	var when string
	diff := remindAt.Sub(now)

	switch {
	case diff < 2*time.Hour:
		mins := int(diff.Minutes())
		if mins < 2 {
			when = "in about a minute"
		} else {
			when = fmt.Sprintf("in %d minutes", mins)
		}
	case remindAt.YearDay() == now.YearDay():
		when = "today at " + remindAt.Format("3:04 PM")
	case remindAt.YearDay() == now.Add(24*time.Hour).YearDay():
		when = "tomorrow at " + remindAt.Format("3:04 PM")
	default:
		when = remindAt.Format("Monday, January 2") + " at " + remindAt.Format("3:04 PM")
	}

	return fmt.Sprintf("Got it. I'll remind you %s: %s.", when, message)
}

// extractMessage strips date/time tokens from the text to get just the reminder message.
func extractMessage(text string, dateIndex int) string {
	// Remove common "remind me [to/about/on/at] ..." preamble
	lower := strings.ToLower(text)
	for _, prefix := range []string{
		"remind me to ", "remind me about ", "remind me that ", "remind me ",
		"set a reminder to ", "set a reminder for ", "set a reminder ",
		"don't let me forget ", "don't forget ",
	} {
		if idx := strings.Index(lower, prefix); idx != -1 {
			after := text[idx+len(prefix):]
			// Also strip the date part if it appears at the start
			afterLower := strings.ToLower(after)
			for _, datePre := range []string{"on ", "at ", "for ", "that "} {
				if strings.HasPrefix(afterLower, datePre) {
					// Only strip if the remainder isn't just the date
					remaining := after[len(datePre):]
					if len(remaining) > 10 {
						after = remaining
						afterLower = strings.ToLower(after)
					}
					break
				}
			}
			msg := strings.TrimSpace(after)
			if len(msg) > 4 {
				return capitalise(msg)
			}
		}
	}
	return capitalise(strings.TrimSpace(text))
}

func capitalise(s string) string {
	if len(s) == 0 {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
