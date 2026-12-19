package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"
)

// IntelligenceHandler serves GET /v1/intelligence: one read-only page of
// evidence on whether Friday is actually getting better (memory, learning,
// training data, answer quality, models, research, self-improvement ideas,
// service health and what it is allowed to do). Every section is computed
// independently: if one query fails, that section says so and the rest still
// load. Nothing here changes anything.
type IntelligenceHandler struct {
	Pool *pgxpool.Pool
	Log  *zap.Logger
	// System reports live service/job status (set by main; nil = none).
	System func(ctx context.Context) []Check
	// Autonomy reports what Friday may do and what waits for approval.
	Autonomy func() AutonomyInfo
	// Auto reports the automatic feed learner's progress (nil = not enabled).
	Auto func(ctx context.Context) any
}

// Check is one line of the system-health section.
type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// AutonomyInfo describes permissions and pending approvals.
type AutonomyInfo struct {
	ReadTools    []string      `json:"read_tools"`
	WriteTools   []string      `json:"write_tools"` // need your plain yes
	Pending      []PendingInfo `json:"pending_approvals"`
	Restrictions []string      `json:"restrictions"`
}

// PendingInfo is a drafted action waiting for a yes.
type PendingInfo struct {
	Tool    string `json:"tool"`
	Draft   string `json:"draft"`
	Channel string `json:"channel"`
	Expires string `json:"expires"`
}

type section struct {
	Data  any    `json:"data,omitempty"`
	Error string `json:"error,omitempty"`
}

type row map[string]any

func (h *IntelligenceHandler) query(ctx context.Context, sql string, args ...any) ([]row, error) {
	rs, err := h.Pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	cols := rs.FieldDescriptions()
	var out []row
	for rs.Next() {
		vals, err := rs.Values()
		if err != nil {
			return nil, err
		}
		r := row{}
		for i, c := range cols {
			switch v := vals[i].(type) {
			case time.Time:
				r[c.Name] = v.Format(time.RFC3339)
			case []byte:
				r[c.Name] = string(v)
			default:
				r[c.Name] = v
			}
		}
		out = append(out, r)
	}
	if out == nil {
		out = []row{}
	}
	return out, rs.Err()
}

func (h *IntelligenceHandler) one(ctx context.Context, sql string, args ...any) (row, error) {
	rs, err := h.query(ctx, sql, args...)
	if err != nil || len(rs) == 0 {
		return row{}, err
	}
	return rs[0], nil
}

// Get handles GET /v1/intelligence.
func (h *IntelligenceHandler) Get(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	sec := func(f func() (any, error)) section {
		d, err := f()
		if err != nil {
			if h.Log != nil {
				h.Log.Warn("intelligence: section failed", zap.Error(err))
			}
			return section{Error: "this section could not be loaded right now"} // no raw DB errors to the browser
		}
		return section{Data: d}
	}
	out := map[string]any{
		"generated_at": time.Now().UTC().Format(time.RFC3339),
		"brain":        sec(func() (any, error) { return h.brain(ctx) }),
		"learning":     sec(func() (any, error) { return h.learning(ctx) }),
		"training":     sec(func() (any, error) { return h.training(ctx) }),
		"intelligence": sec(func() (any, error) { return h.intelligence(ctx) }),
		"models":       sec(func() (any, error) { return h.models(ctx) }),
		"research":     sec(func() (any, error) { return h.research(ctx) }),
		"evolution":    sec(func() (any, error) { return h.evolution(ctx) }),
		"system": sec(func() (any, error) {
			if h.System == nil {
				return []Check{}, nil
			}
			return h.System(ctx), nil
		}),
		"autonomy": sec(func() (any, error) { return h.autonomy(ctx) }),
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(out)
}

const istDay = `(created_at AT TIME ZONE 'Asia/Kolkata')::date`

func (h *IntelligenceHandler) brain(ctx context.Context) (any, error) {
	byType, err := h.query(ctx, `SELECT type, count(*)::int AS n FROM memory_entries GROUP BY type ORDER BY n DESC`)
	if err != nil {
		return nil, err
	}
	facts, err := h.one(ctx, `SELECT count(*) FILTER (WHERE status='active')::int AS active,
		count(*) FILTER (WHERE status='disputed')::int AS disputed,
		count(*) FILTER (WHERE use_count>0)::int AS used,
		coalesce(avg(confidence),0)::float8 AS avg_confidence,
		count(DISTINCT topic)::int AS topics FROM memory_entries WHERE type='fact'`)
	if err != nil {
		return nil, err
	}
	byOrigin, _ := h.query(ctx, `SELECT origin, count(*)::int AS n FROM memory_entries WHERE type='fact' GROUP BY origin ORDER BY n DESC`)
	emb, _ := h.one(ctx, `SELECT count(*)::int AS total, count(embedding)::int AS embedded FROM memory_entries`)
	growth, _ := h.query(ctx, `SELECT date_trunc('week', created_at AT TIME ZONE 'Asia/Kolkata')::date AS week, count(*)::int AS n
		FROM memory_entries WHERE type='fact' AND created_at > now() - interval '8 weeks' GROUP BY 1 ORDER BY 1`)
	topUsed, _ := h.query(ctx, `SELECT left(summary, 140) AS fact, use_count FROM memory_entries WHERE type='fact' AND use_count>0 ORDER BY use_count DESC LIMIT 5`)
	topics, _ := h.one(ctx, `SELECT count(*)::int AS n FROM knowledge_topics`)
	return row{"by_type": byType, "facts": facts, "facts_by_origin": byOrigin, "embeddings": emb, "facts_per_week": growth, "most_used_facts": topUsed, "learned_topics": topics["n"]}, nil
}

func (h *IntelligenceHandler) learning(ctx context.Context) (any, error) {
	today, err := h.query(ctx, `SELECT topic, origin, facts_added, learned_at FROM knowledge_topics
		WHERE (learned_at AT TIME ZONE 'Asia/Kolkata')::date = (now() AT TIME ZONE 'Asia/Kolkata')::date AND origin NOT IN ('tech','code','machines','news','war') ORDER BY learned_at DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	days, _ := h.query(ctx, `SELECT (learned_at AT TIME ZONE 'Asia/Kolkata')::date AS day, count(*)::int AS topics, coalesce(sum(facts_added),0)::int AS facts
		FROM knowledge_topics WHERE learned_at > now() - interval '14 days' GROUP BY 1 ORDER BY 1`)
	budget := 20
	if n, err := strconv.Atoi(os.Getenv("FRIDAY_LEARN_MAX_PER_DAY")); err == nil && n > 0 {
		budget = n
	}
	webToday := 0
	for _, t := range today {
		if t["origin"] == "web" {
			webToday++
		}
	}
	out := row{"today": today, "per_day": days, "daily_web_budget": budget, "web_topics_today": webToday}
	if h.Auto != nil {
		out["auto"] = h.Auto(ctx)
	}
	return out, nil
}

func (h *IntelligenceHandler) training(ctx context.Context) (any, error) {
	byType, err := h.query(ctx, `SELECT task_type, count(*)::int AS n, count(*) FILTER (WHERE validated)::int AS validated,
		count(rating)::int AS rated, coalesce(avg(rating),0)::float8 AS avg_rating FROM training_data GROUP BY task_type ORDER BY n DESC`)
	if err != nil {
		return nil, err
	}
	tot, _ := h.one(ctx, `SELECT count(*)::int AS total, count(*) FILTER (WHERE validated)::int AS validated, count(rating)::int AS rated,
		(SELECT count(*)::int FROM training_data_feedback WHERE feedback_type='correction') AS corrections,
		coalesce(avg(length(output)),0)::float8 AS avg_output_chars,
		count(*) FILTER (WHERE length(output) < 20)::int AS very_short_outputs FROM training_data`)
	perWeek, _ := h.query(ctx, `SELECT date_trunc('week', created_at AT TIME ZONE 'Asia/Kolkata')::date AS week, count(*)::int AS n
		FROM training_data WHERE created_at > now() - interval '8 weeks' GROUP BY 1 ORDER BY 1`)
	models, _ := h.query(ctx, `SELECT model_used AS model, count(*)::int AS n FROM training_data GROUP BY 1 ORDER BY n DESC LIMIT 6`)
	trading, _ := h.query(ctx, `SELECT task_type, count(*)::int AS n FROM training_data WHERE task_type IN ('trading_decision','intraday_decision') GROUP BY 1`)
	return row{"by_type": byType, "totals": tot, "per_week": perWeek, "by_model": models, "trading_rows": trading,
		"note": "Quality here means: rated, validated, not trivially short. Trading rows only become useful once their outcome is labelled."}, nil
}

func (h *IntelligenceHandler) intelligence(ctx context.Context) (any, error) {
	ratings, err := h.query(ctx, `SELECT date_trunc('week', created_at AT TIME ZONE 'Asia/Kolkata')::date AS week, count(rating)::int AS rated,
		coalesce(avg(rating),0)::float8 AS avg_rating, count(*) FILTER (WHERE rating<=2)::int AS poor
		FROM training_data WHERE created_at > now() - interval '8 weeks' AND rating IS NOT NULL GROUP BY 1 ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	tools, err := h.query(ctx, `SELECT date_trunc('week', created_at AT TIME ZONE 'Asia/Kolkata')::date AS week, count(*)::int AS calls,
		count(*) FILTER (WHERE ok)::int AS ok, coalesce(avg(duration_ms),0)::float8 AS avg_ms
		FROM agent_tool_calls WHERE created_at > now() - interval '8 weeks' GROUP BY 1 ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	perTool, _ := h.query(ctx, `SELECT tool, count(*)::int AS calls, count(*) FILTER (WHERE NOT ok)::int AS errors, coalesce(avg(duration_ms),0)::float8 AS avg_ms
		FROM agent_tool_calls WHERE created_at > now() - interval '30 days' GROUP BY tool ORDER BY calls DESC LIMIT 12`)
	corr, _ := h.query(ctx, `SELECT date_trunc('week', created_at AT TIME ZONE 'Asia/Kolkata')::date AS week, count(*)::int AS n
		FROM training_data_feedback WHERE feedback_type='correction' AND created_at > now() - interval '8 weeks' GROUP BY 1 ORDER BY 1`)
	return row{"ratings_per_week": ratings, "tool_calls_per_week": tools, "per_tool_30d": perTool, "corrections_per_week": corr,
		"note": "Task success is measured as tool calls that completed without error, and answer quality as your own 1–5 ratings and corrections. Few ratings means the trend is not yet meaningful."}, nil
}

func (h *IntelligenceHandler) models(ctx context.Context) (any, error) {
	nim, err := h.query(ctx, `SELECT kind, model, count(*)::int AS calls, count(*) FILTER (WHERE status NOT BETWEEN 200 AND 299 AND status<>0 OR error IS NOT NULL AND error<>'')::int AS errors,
		coalesce(avg(latency_ms),0)::float8 AS avg_ms, coalesce(percentile_cont(0.95) WITHIN GROUP (ORDER BY latency_ms),0)::float8 AS p95_ms,
		coalesce(sum((response->'usage'->>'total_tokens')::bigint),0)::bigint AS tokens
		FROM nim_calls WHERE created_at > now() - interval '30 days' GROUP BY kind, model ORDER BY calls DESC LIMIT 12`)
	if err != nil {
		return nil, err
	}
	agent, _ := h.query(ctx, `SELECT provider, model, count(*)::int AS calls, coalesce(avg(duration_ms),0)::float8 AS avg_ms,
		coalesce(sum(coalesce(prompt_tokens,0)+coalesce(response_tokens,0)),0)::bigint AS tokens
		FROM agent_llm_interactions WHERE created_at > now() - interval '30 days' GROUP BY provider, model ORDER BY calls DESC LIMIT 8`)
	return row{"nvidia_30d": nim, "coding_agent_30d": agent,
		"note": "Cost is not tracked: no per-call price is stored, and Groq calls (analyst, traders, BRD) are not logged at all. Tokens are shown only where the provider returned them."}, nil
}

func (h *IntelligenceHandler) research(ctx context.Context) (any, error) {
	recent, err := h.query(ctx, `SELECT topic, origin, facts_added, learned_at FROM knowledge_topics ORDER BY learned_at DESC LIMIT 15`)
	if err != nil {
		return nil, err
	}
	empty, _ := h.one(ctx, `SELECT count(*)::int AS n FROM knowledge_topics WHERE facts_added = 0`)
	return row{"current": []row{}, "completed": recent, "topics_with_no_facts": empty["n"],
		"note": "Research runs inline when Friday learns a topic; there is no background queue, so nothing is ever 'in progress' for long."}, nil
}

func (h *IntelligenceHandler) evolution(ctx context.Context) (any, error) {
	counts, err := h.query(ctx, `SELECT status, count(*)::int AS n FROM learning_proposals GROUP BY status`)
	if err != nil {
		return nil, err
	}
	pending, _ := h.query(ctx, `SELECT id, kind, text, evidence, created_at FROM learning_proposals WHERE status='pending' ORDER BY created_at DESC LIMIT 10`)
	recent, _ := h.query(ctx, `SELECT id, kind, text, status, decided_at FROM learning_proposals WHERE status<>'pending' ORDER BY decided_at DESC NULLS LAST LIMIT 8`)
	return row{"counts": counts, "pending": pending, "recently_decided": recent}, nil
}

func (h *IntelligenceHandler) autonomy(ctx context.Context) (any, error) {
	a := AutonomyInfo{ReadTools: []string{}, WriteTools: []string{}, Pending: []PendingInfo{}}
	if h.Autonomy != nil {
		a = h.Autonomy()
	}
	events, err := h.query(ctx, `SELECT left(summary, 200) AS what, created_at FROM memory_entries WHERE type='event' ORDER BY created_at DESC LIMIT 12`)
	if err != nil {
		return nil, err
	}
	calls, _ := h.query(ctx, `SELECT tool, ok, duration_ms, created_at FROM agent_tool_calls ORDER BY created_at DESC LIMIT 12`)
	return row{"permissions": a, "recent_events": events, "recent_tool_calls": calls}, nil
}
