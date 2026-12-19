package learning

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"
)

// Feed is one RSS/Atom source and the category its facts are filed under.
type Feed struct {
	Name, URL, Category string
}

// Categories and their share of the daily target.
var autoQuota = map[string]float64{"tech": 0.25, "code": 0.25, "machines": 0.15, "news": 0.20, "war": 0.15}

// AutoCategories lists the origins the auto-learner writes.
func AutoCategories() []string {
	out := make([]string, 0, len(autoQuota))
	for c := range autoQuota {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// DefaultFeeds are public feeds read by the auto-learner. A feed that is down
// or changes shape is just skipped.
func DefaultFeeds() []Feed {
	return []Feed{
		{"Hacker News", "https://hnrss.org/frontpage", "tech"},
		{"Ars Technica", "https://feeds.arstechnica.com/arstechnica/index", "tech"},
		{"The Verge", "https://www.theverge.com/rss/index.xml", "tech"},
		{"TechCrunch", "https://techcrunch.com/feed/", "tech"},
		{"Wired", "https://www.wired.com/feed/rss", "tech"},
		{"BBC Technology", "https://feeds.bbci.co.uk/news/technology/rss.xml", "tech"},
		{"Hacker News (popular)", "https://hnrss.org/newest?points=100", "code"},
		{"DEV Community", "https://dev.to/feed", "code"},
		{"Go blog", "https://go.dev/blog/feed.atom", "code"},
		{"Rust blog", "https://blog.rust-lang.org/feed.xml", "code"},
		{"GitHub blog", "https://github.blog/feed/", "code"},
		{"Cloudflare blog", "https://blog.cloudflare.com/rss/", "code"},
		{"LWN", "https://lwn.net/headlines/rss", "code"},
		{"IEEE Spectrum", "https://spectrum.ieee.org/feeds/feed.rss", "machines"},
		{"MIT Technology Review", "https://www.technologyreview.com/feed/", "machines"},
		{"NASA", "https://www.nasa.gov/feed/", "machines"},
		{"BBC Science", "https://feeds.bbci.co.uk/news/science_and_environment/rss.xml", "machines"},
		{"BBC World", "https://feeds.bbci.co.uk/news/world/rss.xml", "news"},
		{"Al Jazeera", "https://www.aljazeera.com/xml/rss/all.xml", "news"},
		{"DW", "https://rss.dw.com/rdf/rss-en-all", "news"},
		{"NPR World", "https://feeds.npr.org/1004/rss.xml", "news"},
		{"The Guardian World", "https://www.theguardian.com/world/rss", "news"},
		{"BBC Middle East", "https://feeds.bbci.co.uk/news/world/middle_east/rss.xml", "war"},
		{"BBC Europe", "https://feeds.bbci.co.uk/news/world/europe/rss.xml", "war"},
		{"BBC Africa", "https://feeds.bbci.co.uk/news/world/africa/rss.xml", "war"},
		{"BBC Asia", "https://feeds.bbci.co.uk/news/world/asia/rss.xml", "war"},
	}
}

// Item is one entry read from a feed.
type Item struct {
	Title, Link, Summary string
	Feed                 Feed
}

type xmlItem struct {
	Title       string `xml:"title"`
	Description string `xml:"description"`
	Summary     string `xml:"summary"`
	Content     string `xml:"content"`
	Links       []struct {
		Href string `xml:"href,attr"`
		Rel  string `xml:"rel,attr"`
		Text string `xml:",chardata"`
	} `xml:"link"`
}

type xmlDoc struct {
	Channel struct {
		Items []xmlItem `xml:"item"`
	} `xml:"channel"`
	Items   []xmlItem `xml:"item"` // RSS 1.0 / RDF
	Entries []xmlItem `xml:"entry"`
}

// junkTitle skips shopping guides, coupon pages and weekly digests that hold
// no durable facts.
var junkTitle = regexp.MustCompile(`(?i)promo code|coupon|discount|\bdeals?\b|best .* of 20\d\d|\bbest\b.*\(20\d\d\)|weekly edition|gift guide|horoscope|sponsored|podcast:`)

var tagRe = regexp.MustCompile(`(?s)<[^>]*>`)

func plain(s string) string {
	s = tagRe.ReplaceAllString(s, " ")
	for old, n := range map[string]string{"&amp;": "&", "&lt;": "<", "&gt;": ">", "&quot;": `"`, "&#39;": "'", "&nbsp;": " "} {
		s = strings.ReplaceAll(s, old, n)
	}
	return strings.Join(strings.Fields(s), " ")
}

// ParseFeed reads RSS 2.0, RSS 1.0 (RDF) or Atom, leniently.
func ParseFeed(data []byte, feed Feed) ([]Item, error) {
	var doc xmlDoc
	d := xml.NewDecoder(strings.NewReader(string(data)))
	d.Strict = false
	d.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	if err := d.Decode(&doc); err != nil && len(doc.Channel.Items)+len(doc.Items)+len(doc.Entries) == 0 {
		return nil, fmt.Errorf("parse feed: %w", err)
	}
	raw := append(append(doc.Channel.Items, doc.Items...), doc.Entries...)
	var out []Item
	for _, x := range raw {
		link := ""
		for _, l := range x.Links {
			if l.Href != "" && (l.Rel == "" || l.Rel == "alternate") {
				link = l.Href
				break
			}
			if t := strings.TrimSpace(l.Text); link == "" && t != "" {
				link = t
			}
		}
		title := plain(x.Title)
		if !strings.HasPrefix(link, "http") || title == "" {
			continue
		}
		sum := x.Description
		if sum == "" {
			sum = x.Summary
		}
		if sum == "" {
			sum = x.Content
		}
		out = append(out, Item{Title: title, Link: link, Summary: plain(sum), Feed: feed})
	}
	return out, nil
}

// AutoStore is what the auto-learner needs from the database.
type AutoStore interface {
	MarkSeen(ctx context.Context, url, origin string) (bool, error)
	FactsSince(ctx context.Context, since time.Time, origins []string) (map[string]int, error)
	PruneFacts(ctx context.Context, origins []string, cutoff time.Time) (int64, error)
}

// AutoLearner reads news/tech/coding feeds all day and distils facts from the
// articles, paced towards Target facts per (IST) day.
type AutoLearner struct {
	Learner *Learner
	// Chat, when set, distils articles instead of Learner.Chat so bulk reading
	// doesn't use the chat model's rate limit.
	Chat   ChatFunc
	Store  AutoStore
	Feeds  []Feed
	HTTP   *http.Client
	Log    *zap.Logger
	Notify func(ctx context.Context, text string) // optional daily summary

	Target      int           // facts per day (default 1500)
	BatchSize   int           // articles per tick (default 8)
	Concurrency int           // parallel articles (default 3)
	NewsTTLDays int           // volatile news/war facts are pruned after this (default 30)
	Interval    time.Duration // tick spacing (default 5 min)

	mu        sync.Mutex
	paused    bool
	backoff   time.Time
	cache     map[string]cachedFeed
	st        AutoStats
	summaryOn string // IST day the summary was sent
	pruneOn   string
}

type cachedFeed struct {
	at    time.Time
	items []Item
}

// AutoStats is what the status endpoint reports.
type AutoStats struct {
	Enabled      bool           `json:"enabled"`
	Paused       bool           `json:"paused"`
	Target       int            `json:"target"`
	FactsToday   int            `json:"facts_today"`
	ByCategory   map[string]int `json:"by_category"`
	Quota        map[string]int `json:"quota"`
	ArticlesRead int            `json:"articles_read_today"`
	Failures     int            `json:"failures_today"`
	Day          string         `json:"day"`
	LastRun      *time.Time     `json:"last_run,omitempty"`
	LastError    string         `json:"last_error,omitempty"`
	BackoffUntil *time.Time     `json:"backoff_until,omitempty"`
	Feeds        int            `json:"feeds"`
}

var ist = time.FixedZone("IST", 5*3600+1800)

func (a *AutoLearner) defaults() {
	if a.Target == 0 {
		a.Target = 1500
	}
	if a.BatchSize == 0 {
		a.BatchSize = 8
	}
	if a.Concurrency == 0 {
		a.Concurrency = 3
	}
	if a.NewsTTLDays == 0 {
		a.NewsTTLDays = 30
	}
	if a.Interval == 0 {
		a.Interval = 5 * time.Minute
	}
	if a.Feeds == nil {
		a.Feeds = DefaultFeeds()
	}
	if a.HTTP == nil {
		a.HTTP = &http.Client{Timeout: 20 * time.Second}
	}
	if a.Log == nil {
		a.Log = zap.NewNop()
	}
	if a.cache == nil {
		a.cache = map[string]cachedFeed{}
	}
}

func (a *AutoLearner) Pause()  { a.mu.Lock(); a.paused = true; a.mu.Unlock() }
func (a *AutoLearner) Resume() { a.mu.Lock(); a.paused = false; a.mu.Unlock() }

func dayStart(now time.Time) time.Time {
	n := now.In(ist)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, ist)
}

// allowed is how many facts should exist by now: a straight line through the
// day plus one batch of headroom, so the target is reached evenly instead of
// burning the LLM budget in the first hour.
func allowed(target int, now time.Time, headroom int) int {
	frac := now.Sub(dayStart(now)).Seconds() / 86400
	return int(float64(target)*frac) + headroom
}

// Status reports today's progress.
func (a *AutoLearner) Status(ctx context.Context) AutoStats {
	a.defaults()
	a.mu.Lock()
	st := a.st
	st.Paused = a.paused
	if a.backoff.After(time.Now()) {
		b := a.backoff
		st.BackoffUntil = &b
	}
	a.mu.Unlock()
	st.Enabled = true
	st.Target = a.Target
	st.Feeds = len(a.Feeds)
	st.Day = dayStart(time.Now()).Format("2006-01-02")
	st.Quota = map[string]int{}
	for c, q := range autoQuota {
		st.Quota[c] = int(q * float64(a.Target))
	}
	st.ByCategory = map[string]int{}
	if by, err := a.Store.FactsSince(ctx, dayStart(time.Now()), AutoCategories()); err == nil {
		for c, n := range by {
			st.ByCategory[c] = n
			st.FactsToday += n
		}
	}
	return st
}

// Run ticks until ctx ends.
func (a *AutoLearner) Run(ctx context.Context) {
	a.defaults()
	a.Log.Info("autolearn: started", zap.Int("target_facts_per_day", a.Target), zap.Int("feeds", len(a.Feeds)))
	t := time.NewTicker(a.Interval)
	defer t.Stop()
	for {
		a.housekeeping(ctx)
		if err := a.Tick(ctx, false); err != nil && !errors.Is(err, errNothing) {
			a.Log.Warn("autolearn: tick", zap.Error(err))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

var errNothing = errors.New("nothing to do")

// housekeeping prunes stale news (once a day) and sends the evening summary.
func (a *AutoLearner) housekeeping(ctx context.Context) {
	now := time.Now().In(ist)
	day := now.Format("2006-01-02")
	a.mu.Lock()
	doPrune := a.pruneOn != day && now.Hour() >= 3
	doSummary := a.summaryOn != day && now.Hour() >= 22 && a.Notify != nil
	if doPrune {
		a.pruneOn = day
	}
	if doSummary {
		a.summaryOn = day
	}
	a.mu.Unlock()
	if doPrune {
		cut := time.Now().Add(-time.Duration(a.NewsTTLDays) * 24 * time.Hour)
		if n, err := a.Store.PruneFacts(ctx, []string{"news", "war"}, cut); err != nil {
			a.Log.Warn("autolearn: prune", zap.Error(err))
		} else if n > 0 {
			a.Log.Info("autolearn: pruned stale news facts", zap.Int64("removed", n))
		}
	}
	if doSummary {
		st := a.Status(ctx)
		var parts []string
		for _, c := range AutoCategories() {
			parts = append(parts, fmt.Sprintf("%s %d", c, st.ByCategory[c]))
		}
		a.Notify(ctx, fmt.Sprintf("Friday learned %d facts today (target %d): %s. Articles read %d, failures %d.", st.FactsToday, st.Target, strings.Join(parts, ", "), st.ArticlesRead, st.Failures))
	}
}

// Tick reads one batch of articles. force ignores pausing, pacing and backoff
// (used by "run now").
func (a *AutoLearner) Tick(ctx context.Context, force bool) error {
	a.defaults()
	a.mu.Lock()
	if !force && (a.paused || time.Now().Before(a.backoff)) {
		a.mu.Unlock()
		return errNothing
	}
	a.mu.Unlock()

	now := time.Now()
	by, err := a.Store.FactsSince(ctx, dayStart(now), AutoCategories())
	if err != nil {
		return fmt.Errorf("count facts: %w", err)
	}
	total := 0
	for _, n := range by {
		total += n
	}
	if !force && total >= allowed(a.Target, now, 40) {
		return errNothing
	}

	// Work on the category furthest behind its share.
	best, bestDef := "", -1e9
	for c, q := range autoQuota {
		def := q*float64(a.Target) - float64(by[c])
		if def > bestDef {
			best, bestDef = c, def
		}
	}
	items := a.candidates(ctx, best)
	if len(items) == 0 {
		return errNothing
	}
	rand.Shuffle(len(items), func(i, j int) { items[i], items[j] = items[j], items[i] })

	var picked []Item
	for _, it := range items {
		if len(picked) >= a.BatchSize {
			break
		}
		fresh, err := a.Store.MarkSeen(ctx, it.Link, best)
		if err != nil {
			return fmt.Errorf("mark seen: %w", err)
		}
		if fresh { // marked before reading: a broken article is never retried in a loop
			picked = append(picked, it)
		}
	}

	var wg sync.WaitGroup
	sem := make(chan struct{}, a.Concurrency)
	for _, it := range picked {
		wg.Add(1)
		sem <- struct{}{}
		go func(it Item) {
			defer wg.Done()
			defer func() { <-sem }()
			a.learnOne(ctx, it)
		}(it)
	}
	wg.Wait()
	a.mu.Lock()
	t := time.Now()
	a.st.LastRun = &t
	a.mu.Unlock()
	return nil
}

func (a *AutoLearner) learnOne(ctx context.Context, it Item) {
	a.rollDay()
	if junkTitle.MatchString(it.Title) {
		return
	}
	text := ""
	fctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	fr, err := a.Learner.Fetch.Fetch(fctx, it.Link)
	cancel()
	if err == nil && fr != nil {
		text = strings.TrimSpace(fr.Content)
	}
	if len(text) < 400 {
		text = it.Summary
	}
	if len(text) < 120 {
		a.fail("")
		return
	}
	title := fmt.Sprintf("%s (%s)", it.Title, it.Feed.Name)
	l := a.Learner
	if a.Chat != nil {
		c := *a.Learner // copy: same stores, different model
		c.Chat = a.Chat
		l = &c
	}
	_, err = l.LearnFromPages(ctx, title, it.Feed.Category, []Page{{URL: it.Link, Title: title, Text: text}})
	a.mu.Lock()
	a.st.ArticlesRead++
	a.mu.Unlock()
	switch {
	case err == nil, errors.Is(err, ErrCooldown):
	default:
		a.fail(err.Error())
		low := strings.ToLower(err.Error())
		if strings.Contains(low, "429") || strings.Contains(low, "rate") || strings.Contains(low, "quota") || strings.Contains(low, "budget") {
			a.mu.Lock()
			a.backoff = time.Now().Add(10 * time.Minute)
			a.mu.Unlock()
			a.Log.Warn("autolearn: LLM limit hit, backing off 10 minutes", zap.String("error", clip(err.Error(), 200)))
		}
	}
}

func (a *AutoLearner) fail(msg string) {
	a.mu.Lock()
	a.st.Failures++
	if msg != "" {
		a.st.LastError = clip(msg, 200)
	}
	a.mu.Unlock()
}

// rollDay resets the per-day counters when the IST date changes.
func (a *AutoLearner) rollDay() {
	day := dayStart(time.Now()).Format("2006-01-02")
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.st.Day != day {
		a.st = AutoStats{Day: day}
	}
}

// candidates returns the (cached) items of every feed in a category.
func (a *AutoLearner) candidates(ctx context.Context, category string) []Item {
	var all []Item
	for _, f := range a.Feeds {
		if f.Category != category {
			continue
		}
		a.mu.Lock()
		c, ok := a.cache[f.URL]
		a.mu.Unlock()
		if !ok || time.Since(c.at) > 15*time.Minute {
			items, err := a.fetchFeed(ctx, f)
			if err != nil {
				a.Log.Debug("autolearn: feed failed", zap.String("feed", f.Name), zap.Error(err))
				a.fail("")
			}
			c = cachedFeed{at: time.Now(), items: items}
			a.mu.Lock()
			a.cache[f.URL] = c
			a.mu.Unlock()
		}
		all = append(all, c.items...)
	}
	return all
}

func (a *AutoLearner) fetchFeed(ctx context.Context, f Feed) ([]Item, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "FridayBot/1.0 (personal knowledge assistant)")
	req.Header.Set("Accept", "application/rss+xml, application/atom+xml, application/xml, text/xml, */*")
	resp, err := a.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	return ParseFeed(body, f)
}
