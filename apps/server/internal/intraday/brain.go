package intraday

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// LLM is the chat model (satisfied by *stocks.Analyst plus Model()).
type LLM interface {
	Complete(ctx context.Context, system, user string) (string, error)
	Model() string
	Configured() bool
}

// Decision is the model's answer, in the operating rules' JSON format.
type Decision struct {
	Timestamp string `json:"timestamp"`
	Symbol    string `json:"symbol"`
	Action    string `json:"action"` // BUY | SELL_SHORT | EXIT | MODIFY_STOP | NO_TRADE
	Setup     string `json:"setup"`
	Regime    string `json:"regime"`
	Entry     *struct {
		Type  string  `json:"type"`
		Price float64 `json:"price"`
	} `json:"entry"`
	StopLoss     float64  `json:"stop_loss"`
	Target       float64  `json:"target"`
	Quantity     int      `json:"quantity"`
	RiskRupees   float64  `json:"risk_rupees"`
	RewardRisk   float64  `json:"reward_to_risk_after_costs"`
	EstCosts     float64  `json:"estimated_costs_rupees"`
	Confidence   float64  `json:"confidence"`
	ChecksPassed []string `json:"checks_passed"`
	ChecksFailed []string `json:"checks_failed"`
	Reason       string   `json:"reason"`
	Invalidation string   `json:"invalidation"`
}

const systemPrompt = `You are an intraday trading agent for Indian equities (paper trading). Your first job is to protect capital; profit comes second.
No trade is a valid decision: most of the time the right answer is NO_TRADE. Costs are real. Follow the rules, not the narrative.
When in doubt, stay flat. Never trade on rumours. Never widen a stop. Never average down. Every position is closed by 15:10 IST.

Code has already found a candidate setup and computed entry, stop-loss, target, size and costs from market data. You decide only whether
to take it. You may answer BUY (long setups) or SELL_SHORT (short setups) to confirm exactly the proposed trade, or NO_TRADE to veto it.
Veto if anything looks wrong: signals conflict, the move looks exhausted or news-driven, the setup does not fit the stated regime, or
you do not understand it. Do not change the numbers; code ignores any prices or quantity you return.

Reply with ONLY one JSON object:
{"timestamp":"ISO-8601","symbol":"NSE:SYMBOL","action":"BUY|SELL_SHORT|NO_TRADE","setup":"...","regime":"trending|range_bound|high_volatility|event_driven",
"entry":{"type":"LIMIT","price":0},"stop_loss":0,"target":0,"quantity":0,"risk_rupees":0,"reward_to_risk_after_costs":0,"estimated_costs_rupees":0,
"confidence":0..1,"checks_passed":["window","limits","filters","regime","confirmation","rr","costs"],"checks_failed":[],
"reason":"one or two sentences","invalidation":"what would prove this trade wrong"}
For NO_TRADE fill checks_failed and reason. confidence is for logging only and never changes size.`

// Proposal facts shown to the model.
type brief struct {
	Now          string        `json:"now_ist"`
	Symbol       string        `json:"symbol"`
	Setup        *Setup        `json:"setup"`
	Qty          int           `json:"quantity_code_computed"`
	RiskRupees   float64       `json:"risk_rupees"`
	RewardRisk   float64       `json:"reward_to_risk_after_costs"`
	EstCosts     float64       `json:"estimated_costs_rupees"`
	Regime       RegimeReading `json:"market_regime"`
	LastBars     []barView     `json:"last_5min_bars"`
	DayHigh      float64       `json:"day_high"`
	DayLow       float64       `json:"day_low"`
	OpenPositons []string      `json:"open_positions"`
	TradesToday  int           `json:"entries_today"`
	DayPnL       float64       `json:"day_pnl_rupees"`
}

type barView struct {
	T string  `json:"t"`
	O float64 `json:"o"`
	H float64 `json:"h"`
	L float64 `json:"l"`
	C float64 `json:"c"`
	V float64 `json:"v"`
}

func barViews(c []Candle, n int) []barView {
	if len(c) > n {
		c = c[len(c)-n:]
	}
	out := make([]barView, 0, len(c))
	for _, k := range c {
		out = append(out, barView{k.Time.In(IST).Format("15:04"), k.Open, k.High, k.Low, k.Close, k.Volume})
	}
	return out
}

// Ask sends the candidate to the model and parses its decision. A model that
// is down, slow or returns junk yields an error: the caller treats that as
// NO_TRADE (when in doubt, stay flat).
func Ask(ctx context.Context, m LLM, b brief) (dec *Decision, prompt, raw string, err error) {
	if m == nil || !m.Configured() {
		return nil, "", "", fmt.Errorf("the AI model is not configured")
	}
	j, _ := json.MarshalIndent(b, "", " ")
	user := "Decide on this candidate trade. Facts (computed by code):\n" + string(j)
	prompt = systemPrompt + "\n\n" + user
	cctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	raw, err = m.Complete(cctx, systemPrompt, user)
	if err != nil {
		return nil, prompt, raw, err
	}
	d, err := ParseDecision(raw)
	return d, prompt, raw, err
}

// ParseDecision validates the model's JSON: anything malformed is rejected.
func ParseDecision(raw string) (*Decision, error) {
	var d Decision
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &d); err != nil {
		return nil, fmt.Errorf("decision is not valid JSON: %w", err)
	}
	d.Action = strings.ToUpper(strings.TrimSpace(d.Action))
	switch d.Action {
	case "BUY", "SELL_SHORT", "EXIT", "MODIFY_STOP", "NO_TRADE":
	default:
		return nil, fmt.Errorf("unknown action %q", d.Action)
	}
	if strings.TrimSpace(d.Reason) == "" {
		return nil, fmt.Errorf("decision has no reason")
	}
	if d.Confidence < 0 || d.Confidence > 1 {
		d.Confidence = 0
	}
	return &d, nil
}
