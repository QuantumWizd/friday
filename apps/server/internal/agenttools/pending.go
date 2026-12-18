package agenttools

import (
	"strings"
	"sync"
	"time"
)

// Action is a drafted write waiting for the user's yes.
type Action struct {
	Tool    string
	Args    map[string]any
	Draft   string
	Seq     int64
	Expires time.Time
}

// Pending keeps at most one draft per conversation, for ten minutes.
type Pending struct {
	mu  sync.Mutex
	m   map[string]Action
	seq int64
	ttl time.Duration
	now func() time.Time
}

func NewPending() *Pending {
	return &Pending{m: map[string]Action{}, ttl: 10 * time.Minute, now: time.Now}
}

func (p *Pending) Put(key string, a Action) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.seq++
	a.Seq, a.Expires = p.seq, p.now().Add(p.ttl)
	p.m[key] = a
}

func (p *Pending) Peek(key string) (Action, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	a, ok := p.m[key]
	if ok && p.now().After(a.Expires) {
		delete(p.m, key)
		return Action{}, false
	}
	return a, ok
}

func (p *Pending) Clear(key string) {
	p.mu.Lock()
	delete(p.m, key)
	p.mu.Unlock()
}

// List returns the drafts still waiting (expired ones are dropped), keyed by session.
func (p *Pending) List() map[string]Action {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := map[string]Action{}
	for k, a := range p.m {
		if p.now().After(a.Expires) {
			delete(p.m, k)
			continue
		}
		out[k] = a
	}
	return out
}

func (p *Pending) Seq() int64 { p.mu.Lock(); defer p.mu.Unlock(); return p.seq }

// Verdict is how a message answers a draft.
type Verdict int

const (
	Other Verdict = iota
	Yes
	No
)

var yes = map[string]bool{"yes": true, "y": true, "yeah": true, "yep": true, "yup": true, "confirm": true, "confirmed": true,
	"do it": true, "go ahead": true, "send it": true, "sure": true, "ok do it": true, "yes please": true, "yes do it": true, "approve": true, "approved": true}
var no = map[string]bool{"no": true, "n": true, "nope": true, "cancel": true, "stop": true, "don't": true, "dont": true, "never mind": true, "nevermind": true, "no thanks": true, "no don't": true}

// Classify is deliberately strict: the whole message must be a plain yes or
// no. A long message that merely contains "yes" never confirms anything.
func Classify(text string) Verdict {
	t := strings.ToLower(strings.TrimSpace(text))
	t = strings.Trim(t, " .!?,")
	switch {
	case yes[t]:
		return Yes
	case no[t]:
		return No
	}
	return Other
}
