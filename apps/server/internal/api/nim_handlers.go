package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"go.uber.org/zap"

	"github.com/raghulr/voice-research-assistant/internal/nim"
)

// NIMHandler exposes NVIDIA's hosted models (build.nvidia.com) — chat,
// embeddings, biology/drug discovery, speech, and any other NIM endpoint — and
// the archive of everything they returned, for training our own model.
type NIMHandler struct {
	client       *nim.Client
	speech       *nim.Speech // nil when speech isn't configured
	archive      *nim.Archive
	defaultModel string
	embedModel   string
	logger       *zap.Logger
}

func NewNIMHandler(client *nim.Client, speech *nim.Speech, archive *nim.Archive, defaultModel, embedModel string, logger *zap.Logger) *NIMHandler {
	return &NIMHandler{client: client, speech: speech, archive: archive, defaultModel: defaultModel, embedModel: embedModel, logger: logger}
}

func (h *NIMHandler) Routes(r chi.Router) {
	r.Get("/models", h.Models)
	r.Post("/chat", h.Chat)
	r.Post("/embeddings", h.Embeddings)
	r.Post("/invoke", h.Invoke)
	r.Post("/biology/*", h.Biology)
	r.Post("/tts", h.TTS)
	r.Get("/voices", h.Voices)
	r.Get("/stats", h.Stats)
	r.Get("/export", h.Export)
}

func (h *NIMHandler) writeJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func (h *NIMHandler) writeErr(w http.ResponseWriter, code int, msg string) {
	h.writeJSON(w, code, map[string]string{"error": msg})
}

// writeResult relays a NIM response to the caller as-is.
func (h *NIMHandler) writeResult(w http.ResponseWriter, res *nim.Result, err error) {
	if res == nil {
		h.writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if len(res.Media) > 0 {
		w.Header().Set("Content-Type", res.ContentType)
		w.WriteHeader(res.Status)
		w.Write(res.Media)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(res.Status)
	w.Write(res.Body)
}

func (h *NIMHandler) readBody(w http.ResponseWriter, r *http.Request) (json.RawMessage, bool) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 20<<20))
	if err != nil || !json.Valid(body) {
		h.writeErr(w, http.StatusBadRequest, "request body must be JSON")
		return nil, false
	}
	return body, true
}

// GET /v1/nim/models
func (h *NIMHandler) Models(w http.ResponseWriter, r *http.Request) {
	models, err := h.client.Models(r.Context())
	if err != nil {
		h.writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]interface{}{"models": models, "count": len(models)})
}

// POST /v1/nim/chat — an OpenAI chat-completions body; "model" defaults to NVIDIA_MODEL.
func (h *NIMHandler) Chat(w http.ResponseWriter, r *http.Request) {
	body, ok := h.readBody(w, r)
	if !ok {
		return
	}
	var req map[string]any
	if err := json.Unmarshal(body, &req); err != nil {
		h.writeErr(w, http.StatusBadRequest, "request body must be a JSON object")
		return
	}
	if m, _ := req["model"].(string); m == "" {
		req["model"] = h.defaultModel
	}
	req["stream"] = false // the response is relayed (and archived) whole
	body, _ = json.Marshal(req)
	res, err := h.client.Chat(r.Context(), body)
	h.writeResult(w, res, err)
}

// POST /v1/nim/embeddings — {"input": [...], "model"?: "...", "input_type"?: "query"|"passage"}
func (h *NIMHandler) Embeddings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model     string   `json:"model"`
		Input     []string `json:"input"`
		InputType string   `json:"input_type"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Input) == 0 {
		h.writeErr(w, http.StatusBadRequest, `body must be {"input": ["..."]}`)
		return
	}
	if req.Model == "" {
		req.Model = h.embedModel
	}
	if req.InputType == "" && strings.Contains(req.Model, "embed") {
		req.InputType = "query"
	}
	vecs, err := h.client.Embed(r.Context(), req.Model, req.Input, req.InputType)
	if err != nil {
		h.writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]interface{}{"model": req.Model, "embeddings": vecs})
}

// POST /v1/nim/invoke — {"endpoint": "...", "payload": {...}} for any NIM
// model. endpoint is a path such as "biology/nvidia/molmim/generate" or
// "chat/completions", or a full https://*.nvidia.com URL copied from the
// model's build.nvidia.com API tab.
func (h *NIMHandler) Invoke(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Endpoint string          `json:"endpoint"`
		Payload  json.RawMessage `json:"payload"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 20<<20)).Decode(&req); err != nil || req.Endpoint == "" || len(req.Payload) == 0 {
		h.writeErr(w, http.StatusBadRequest, `body must be {"endpoint": "...", "payload": {...}}`)
		return
	}
	res, err := h.client.Invoke(r.Context(), req.Endpoint, req.Payload)
	h.writeResult(w, res, err)
}

// POST /v1/nim/biology/{org}/{model}/... — forwards the body to
// health.api.nvidia.com/v1/biology/..., e.g.
//
//	/v1/nim/biology/nvidia/molmim/generate
//	/v1/nim/biology/mit/diffdock
//	/v1/nim/biology/nvidia/esmfold
func (h *NIMHandler) Biology(w http.ResponseWriter, r *http.Request) {
	body, ok := h.readBody(w, r)
	if !ok {
		return
	}
	path := chi.URLParam(r, "*")
	if path == "" || strings.Contains(path, "..") {
		h.writeErr(w, http.StatusBadRequest, "missing biology model path")
		return
	}
	res, err := h.client.Invoke(r.Context(), "biology/"+path, body)
	h.writeResult(w, res, err)
}

// POST /v1/nim/tts — {"text": "..."} → audio/wav from NVIDIA Riva.
func (h *NIMHandler) TTS(w http.ResponseWriter, r *http.Request) {
	if h.speech == nil {
		h.writeErr(w, http.StatusServiceUnavailable, "NVIDIA speech not configured")
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Text) == "" {
		h.writeErr(w, http.StatusBadRequest, `body must be {"text": "..."}`)
		return
	}
	wav, err := h.speech.Synthesize(r.Context(), req.Text)
	if err != nil {
		h.writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Write(wav)
}

// GET /v1/nim/voices — voices offered by the configured TTS function.
func (h *NIMHandler) Voices(w http.ResponseWriter, r *http.Request) {
	if h.speech == nil {
		h.writeErr(w, http.StatusServiceUnavailable, "NVIDIA speech not configured")
		return
	}
	voices, err := h.speech.Voices(r.Context())
	if err != nil {
		h.writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]interface{}{"voices": voices})
}

// GET /v1/nim/stats — how much has been collected, by kind and model.
func (h *NIMHandler) Stats(w http.ResponseWriter, r *http.Request) {
	stats, err := h.archive.Stats(r.Context())
	if err != nil {
		h.logger.Error("nim stats failed", zap.Error(err))
		h.writeErr(w, http.StatusInternalServerError, "failed to load stats")
		return
	}
	h.writeJSON(w, http.StatusOK, stats)
}

// GET /v1/nim/export?format=chat|raw&kind=biology&since=2026-01-01
//
// format=chat (default): successful chat calls as fine-tuning JSONL ({"messages": [...]}).
// format=raw: every archived call of `kind` (or all kinds) verbatim, as JSONL.
func (h *NIMHandler) Export(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var since time.Time
	if s := q.Get("since"); s != "" {
		t, err := time.Parse("2006-01-02", s)
		if err != nil {
			h.writeErr(w, http.StatusBadRequest, "since must be YYYY-MM-DD")
			return
		}
		since = t
	}

	format := q.Get("format")
	if format == "" {
		format = "chat"
	}
	if format != "chat" && format != "raw" {
		h.writeErr(w, http.StatusBadRequest, "format must be chat or raw")
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Content-Disposition", `attachment; filename="nim-`+format+`.jsonl"`)

	var n int
	var err error
	if format == "chat" {
		n, err = h.archive.ExportChatJSONL(r.Context(), w, since)
	} else {
		n, err = h.archive.ExportRawJSONL(r.Context(), w, q.Get("kind"), since)
	}
	if err != nil {
		// Headers are already sent; all we can do is log it.
		h.logger.Error("nim export failed", zap.String("format", format), zap.Int("written", n), zap.Error(err))
	}
}
