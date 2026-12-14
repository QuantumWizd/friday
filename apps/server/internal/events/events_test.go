package events

import (
	"sync"
	"testing"
	"time"
)

func TestPublishReachesAllSubscribers(t *testing.T) {
	b := New()
	var wg sync.WaitGroup
	var mu sync.Mutex
	got := 0
	for i := 0; i < 3; i++ {
		wg.Add(1)
		b.Subscribe(func(e Event) {
			defer wg.Done()
			mu.Lock()
			got++
			mu.Unlock()
			if e.Title != "hi" || e.At.IsZero() {
				t.Errorf("bad event %+v", e)
			}
		})
	}
	b.Publish(Event{Title: "hi"})
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("subscribers not called")
	}
}

func TestPanickingSubscriberAndNilBusAreSafe(t *testing.T) {
	var nilBus *Bus
	nilBus.Publish(Event{Title: "x"}) // must not panic
	b := New()
	b.Subscribe(func(Event) { panic("boom") })
	b.Publish(Event{Title: "x"})
	time.Sleep(50 * time.Millisecond)
}
