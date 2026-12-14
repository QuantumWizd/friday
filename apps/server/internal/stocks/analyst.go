package stocks

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// HeadlineView is the AI's read on a single headline.
type HeadlineView struct {
	Index     int    `json:"index"`
	Sentiment string `json:"sentiment"` // positive | negative | neutral
	Impact    string `json:"impact"`    // high | medium | low
	Why       string `json:"why"`
}

// AIView is what the Groq model returns for a stock.
type AIView struct {
	NewsSentiment string         `json:"news_sentiment"` // bullish | bearish | neutral
	NewsScore     float64        `json:"news_score"`     // -1 .. 1
	NewsSummary   string         `json:"news_summary"`
	TechnicalView string         `json:"technical_view"`
	Verdict       string         `json:"verdict"` // BUY | SELL | HOLD
	Confidence    float64        `json:"confidence"`
	Entry         float64        `json:"entry"`
	StopLoss      float64        `json:"stop_loss"`
	Target        float64        `json:"target"`
	Horizon       string         `json:"horizon"`
	Reasons       []string       `json:"reasons"`
	Risks         []string       `json:"risks"`
	Headlines     []HeadlineView `json:"headlines"`

	// What the model was asked and what it said, kept for the trading journal
	// and training data. Not sent to the browser.
	Prompt string `json:"-"`
	Raw    string `json:"-"`
}

// Analyst calls Groq's OpenAI-compatible chat API.
type Analyst struct {
	apiKey string
	model  string
	http   *http.Client
}

func NewAnalyst(apiKey, model string) *Analyst {
	return &Analyst{apiKey: apiKey, model: model, http: &http.Client{Timeout: 90 * time.Second}}
}

func (a *Analyst) Configured() bool { return a != nil && a.apiKey != "" }
func (a *Analyst) Model() string    { return a.model }

const systemPrompt = `You are Friday's equity analyst for Indian (NSE) stocks.
You receive (1) exact technical indicator values computed by code and (2) recent news headlines.
Never invent prices or numbers: use only the values given. Base entry/stop-loss/target on the given
price, ATR, support and resistance (stop-loss typically 1-2 ATR away; target at least 1.5x the risk).
Judge each headline for its likely effect on the share price, not on the company's reputation in general.
Ignore headlines that are clearly about a different company. If news is thin or stale, say so and lean on technicals.
Be conservative: say HOLD when signals conflict. This output is for paper trading and education.
Reply with ONLY a JSON object, no markdown, matching exactly:
{"news_sentiment":"bullish|bearish|neutral","news_score":-1..1,"news_summary":"2-3 sentences",
"technical_view":"2-3 sentences on what the indicators say","verdict":"BUY|SELL|HOLD","confidence":0..1,
"entry":number,"stop_loss":number,"target":number,"horizon":"e.g. 2-6 weeks",
"reasons":["..."],"risks":["..."],
"headlines":[{"index":0,"sentiment":"positive|negative|neutral","impact":"high|medium|low","why":"short"}]}`

// Analyze asks the model for a verdict given indicators and headlines.
func (a *Analyst) Analyze(ctx context.Context, symbol, name string, t *Technical, news []Headline) (*AIView, error) {
	if !a.Configured() {
		return nil, fmt.Errorf("GROQ_API_KEY is not set")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Stock: %s (%s), NSE. Date: %s IST.\n\n", symbol, name, time.Now().In(time.FixedZone("IST", 19800)).Format("2 Jan 2006 15:04"))
	tj, _ := json.MarshalIndent(t, "", "  ")
	fmt.Fprintf(&b, "TECHNICAL INDICATORS (daily candles, computed exactly):\n%s\n\n", tj)
	if len(news) == 0 {
		b.WriteString("NEWS: no headlines found in the last 7 days.\n")
	} else {
		b.WriteString("NEWS HEADLINES (most recent first):\n")
		for i, h := range news {
			age := ""
			if !h.Published.IsZero() {
				age = fmt.Sprintf("%.0fh ago", time.Since(h.Published).Hours())
			}
			fmt.Fprintf(&b, "[%d] %s — %s (%s)\n", i, h.Title, h.Source, age)
		}
	}

	reqBody := map[string]any{
		"model": a.model,
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": b.String()},
		},
		"temperature":     0.2,
		"response_format": map[string]string{"type": "json_object"},
	}
	body, _ := json.Marshal(reqBody)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.groq.com/openai/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+a.apiKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("groq: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode != 200 {
		msg := string(raw)
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return nil, fmt.Errorf("groq HTTP %d: %s", resp.StatusCode, msg)
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Choices) == 0 {
		return nil, fmt.Errorf("groq: unexpected response")
	}
	content := strings.TrimSpace(out.Choices[0].Message.Content)
	if i := strings.Index(content, "{"); i > 0 {
		content = content[i:]
	}
	if j := strings.LastIndex(content, "}"); j >= 0 && j < len(content)-1 {
		content = content[:j+1]
	}
	var v AIView
	if err := json.Unmarshal([]byte(content), &v); err != nil {
		return nil, fmt.Errorf("groq: could not parse analysis: %w", err)
	}
	v.Prompt, v.Raw = systemPrompt+"\n\n"+b.String(), content
	v.Verdict = strings.ToUpper(strings.TrimSpace(v.Verdict))
	if v.Verdict != "BUY" && v.Verdict != "SELL" {
		v.Verdict = "HOLD"
	}
	v.NewsScore = clamp(v.NewsScore, -1, 1)
	v.Confidence = clamp(v.Confidence, 0, 1)
	return &v, nil
}

func clamp(x, lo, hi float64) float64 {
	if x < lo {
		return lo
	}
	if x > hi {
		return hi
	}
	return x
}
