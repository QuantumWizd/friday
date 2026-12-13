package google

import (
	"context"
	"fmt"
	"strings"
	"time"

	gcalendar "google.golang.org/api/calendar/v3"
)

// CalendarEvent is a simplified event for voice responses.
type CalendarEvent struct {
	ID          string
	Title       string
	Start       time.Time
	End         time.Time
	AllDay      bool
	Location    string
	Description string
}

// ListToday returns all events for the current calendar day (primary calendar).
func (c *Client) ListToday(ctx context.Context) ([]CalendarEvent, error) {
	now := time.Now()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	end := start.Add(24 * time.Hour)
	return c.ListRange(ctx, start, end)
}

// ListUpcoming returns events in the next `days` days.
func (c *Client) ListUpcoming(ctx context.Context, days int) ([]CalendarEvent, error) {
	now := time.Now()
	end := now.Add(time.Duration(days) * 24 * time.Hour)
	return c.ListRange(ctx, now, end)
}

// ListRange returns events between start and end times.
func (c *Client) ListRange(ctx context.Context, start, end time.Time) ([]CalendarEvent, error) {
	svc, err := c.CalendarService(ctx)
	if err != nil {
		return nil, err
	}

	events, err := svc.Events.List("primary").
		ShowDeleted(false).
		SingleEvents(true).
		TimeMin(start.Format(time.RFC3339)).
		TimeMax(end.Format(time.RFC3339)).
		OrderBy("startTime").
		MaxResults(20).
		Do()
	if err != nil {
		return nil, fmt.Errorf("calendar list: %w", err)
	}

	var result []CalendarEvent
	for _, item := range events.Items {
		e := CalendarEvent{
			ID:          item.Id,
			Title:       item.Summary,
			Location:    item.Location,
			Description: item.Description,
		}

		if item.Start.DateTime != "" {
			e.Start, _ = time.Parse(time.RFC3339, item.Start.DateTime)
			e.End, _ = time.Parse(time.RFC3339, item.End.DateTime)
		} else {
			// All-day event
			e.AllDay = true
			e.Start, _ = time.Parse("2006-01-02", item.Start.Date)
		}
		result = append(result, e)
	}
	return result, nil
}

// CreateEvent creates a new event on the primary calendar.
func (c *Client) CreateEvent(ctx context.Context, title string, start, end time.Time, description string) (*CalendarEvent, error) {
	svc, err := c.CalendarService(ctx)
	if err != nil {
		return nil, err
	}

	event := &gcalendar.Event{
		Summary:     title,
		Description: description,
		Start:       &gcalendar.EventDateTime{DateTime: start.Format(time.RFC3339), TimeZone: start.Location().String()},
		End:         &gcalendar.EventDateTime{DateTime: end.Format(time.RFC3339), TimeZone: end.Location().String()},
	}

	created, err := svc.Events.Insert("primary", event).Do()
	if err != nil {
		return nil, fmt.Errorf("calendar create: %w", err)
	}

	s, _ := time.Parse(time.RFC3339, created.Start.DateTime)
	e, _ := time.Parse(time.RFC3339, created.End.DateTime)
	return &CalendarEvent{ID: created.Id, Title: created.Summary, Start: s, End: e}, nil
}

// FormatForSpeech converts a list of events into a natural spoken string.
func FormatEventsForSpeech(events []CalendarEvent, label string) string {
	if len(events) == 0 {
		return fmt.Sprintf("You have nothing on your calendar %s.", label)
	}

	var parts []string
	for _, e := range events {
		if e.AllDay {
			parts = append(parts, e.Title+" (all day)")
		} else {
			parts = append(parts, fmt.Sprintf("%s at %s", e.Title, e.Start.Format("3:04 PM")))
		}
	}

	count := len(events)
	noun := "event"
	if count != 1 {
		noun = "events"
	}
	return fmt.Sprintf("You have %d %s %s: %s.", count, noun, label, strings.Join(parts, ", "))
}
