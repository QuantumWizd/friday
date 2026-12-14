// Package events is a tiny in-process bus. Parts of Friday that do something
// worth remembering (a trade, a stop-loss hit, the morning brief, a new
// self-improvement idea) publish an Event; subscribers decide what to do — for
// example write it into memory so the chat agent can later explain it.
package events

import (
	"sync"
	"time"
)

type Event struct {
	Title string
	Text  string
	At    time.Time
}

type Bus struct {
	mu   sync.RWMutex
	subs []func(Event)
}

func New() *Bus { return &Bus{} }

// Subscribe registers a handler. Handlers run on their own goroutine, so a
// slow or failing one never holds up the publisher.
func (b *Bus) Subscribe(fn func(Event)) {
	b.mu.Lock()
	b.subs = append(b.subs, fn)
	b.mu.Unlock()
}

// Publish delivers e to every subscriber. A nil bus is a no-op.
func (b *Bus) Publish(e Event) {
	if b == nil {
		return
	}
	if e.At.IsZero() {
		e.At = time.Now()
	}
	b.mu.RLock()
	subs := append([]func(Event){}, b.subs...)
	b.mu.RUnlock()
	for _, fn := range subs {
		go func(fn func(Event)) {
			defer func() { _ = recover() }()
			fn(e)
		}(fn)
	}
}
