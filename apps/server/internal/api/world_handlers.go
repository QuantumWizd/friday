package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/raghulr/voice-research-assistant/internal/world"
)

// WorldHandler serves the World (countries, weather, news) and Sky (NASA)
// pages. API keys never leave the server.
type WorldHandler struct {
	c *world.Client
}

func NewWorldHandler(c *world.Client) *WorldHandler { return &WorldHandler{c: c} }

func (h *WorldHandler) WorldRoutes(r chi.Router) {
	r.Get("/status", h.Status)
	r.Get("/country/{code}", h.Country)
	r.Get("/weather", h.Weather)
	r.Get("/news", h.News)
}

func (h *WorldHandler) SkyRoutes(r chi.Router) {
	r.Get("/status", h.Status)
	r.Get("/apod", h.APOD)
	r.Get("/apods", h.APODs)
	r.Get("/asteroids", h.Asteroids)
	r.Get("/earth", h.Earth)
}

func (h *WorldHandler) reply(w http.ResponseWriter, v any, err error) {
	if err != nil {
		code := http.StatusBadGateway
		if errors.Is(err, world.ErrNoKey) {
			code = http.StatusServiceUnavailable
		}
		worldJSON(w, code, map[string]string{"error": err.Error()})
		return
	}
	worldJSON(w, http.StatusOK, v)
}

func (h *WorldHandler) Status(w http.ResponseWriter, r *http.Request) {
	worldJSON(w, http.StatusOK, h.c.Status())
}

func (h *WorldHandler) Country(w http.ResponseWriter, r *http.Request) {
	c, err := h.c.Country(r.Context(), chi.URLParam(r, "code"))
	h.reply(w, c, err)
}

func (h *WorldHandler) Weather(w http.ResponseWriter, r *http.Request) {
	lat, err1 := strconv.ParseFloat(r.URL.Query().Get("lat"), 64)
	lon, err2 := strconv.ParseFloat(r.URL.Query().Get("lon"), 64)
	if err1 != nil || err2 != nil {
		worldJSON(w, http.StatusBadRequest, map[string]string{"error": "lat and lon are required"})
		return
	}
	wx, err := h.c.Weather(r.Context(), lat, lon)
	h.reply(w, wx, err)
}

func (h *WorldHandler) News(w http.ResponseWriter, r *http.Request) {
	n, err := h.c.News(r.Context(), r.URL.Query().Get("country"), r.URL.Query().Get("name"))
	h.reply(w, n, err)
}

func (h *WorldHandler) APOD(w http.ResponseWriter, r *http.Request) {
	a, err := h.c.APOD(r.Context(), r.URL.Query().Get("date"))
	h.reply(w, a, err)
}

func (h *WorldHandler) APODs(w http.ResponseWriter, r *http.Request) {
	end := r.URL.Query().Get("end")
	if end == "" {
		end = world.ETToday()
	}
	start := r.URL.Query().Get("start")
	if start == "" {
		if e, err := time.Parse("2006-01-02", end); err == nil {
			start = e.AddDate(0, 0, -11).Format("2006-01-02")
		}
	}
	list, err := h.c.APODRange(r.Context(), start, end)
	h.reply(w, map[string]any{"items": list}, err)
}

func (h *WorldHandler) Asteroids(w http.ResponseWriter, r *http.Request) {
	start := time.Now().UTC()
	if s := r.URL.Query().Get("start"); s != "" {
		if t, err := time.Parse("2006-01-02", s); err == nil {
			start = t
		}
	}
	list, err := h.c.Asteroids(r.Context(), start)
	h.reply(w, map[string]any{"asteroids": list, "start": start.Format("2006-01-02")}, err)
}

func (h *WorldHandler) Earth(w http.ResponseWriter, r *http.Request) {
	list, err := h.c.Earth(r.Context())
	h.reply(w, map[string]any{"images": list}, err)
}

func worldJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
