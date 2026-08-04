package api

import (
	"context"
	"encoding/json"
	"net/http"

	ghclient "github.com/raghulr/voice-research-assistant/internal/integrations/github"
	"github.com/raghulr/voice-research-assistant/internal/integrations/gametracker"
	"github.com/raghulr/voice-research-assistant/internal/integrations/news"
	"github.com/raghulr/voice-research-assistant/internal/integrations/openproject"
	"github.com/raghulr/voice-research-assistant/internal/integrations/spotify"
	"github.com/raghulr/voice-research-assistant/internal/integrations/sysmonitor"
	"github.com/raghulr/voice-research-assistant/internal/insights"
	"go.uber.org/zap"
)

// IntegrationHandler serves all /v1/integrations/* and /v1/insights endpoints.
type IntegrationHandler struct {
	sys     *sysmonitor.Monitor
	github  *ghclient.Client
	spotify *spotify.Client
	gaming  *gametracker.Client
	op      *openproject.Client
	news    *news.Client
	engine  *insights.Engine
	logger  *zap.Logger
}

func NewIntegrationHandler(
	sys *sysmonitor.Monitor,
	gh *ghclient.Client,
	sp *spotify.Client,
	gm *gametracker.Client,
	op *openproject.Client,
	nc *news.Client,
	eng *insights.Engine,
	logger *zap.Logger,
) *IntegrationHandler {
	return &IntegrationHandler{sys: sys, github: gh, spotify: sp, gaming: gm, op: op, news: nc, engine: eng, logger: logger}
}

func (h *IntegrationHandler) writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func (h *IntegrationHandler) writeErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// ── System ──

func (h *IntegrationHandler) SystemSnapshot(w http.ResponseWriter, r *http.Request) {
	snap, err := h.sys.Snapshot(r.Context())
	if err != nil {
		h.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.writeJSON(w, snap)
}

func (h *IntegrationHandler) SystemProcesses(w http.ResponseWriter, r *http.Request) {
	procs, err := h.sys.TopProcesses(r.Context(), 12)
	if err != nil {
		h.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.writeJSON(w, map[string]interface{}{"processes": procs})
}

// ── GitHub ──

func (h *IntegrationHandler) GitHubPRs(w http.ResponseWriter, r *http.Request) {
	if h.github == nil || h.github.Token == "" {
		h.writeJSON(w, map[string]interface{}{"pull_requests": []interface{}{}, "total_stars": 0})
		return
	}
	prs, err := h.github.ListMyPRs(r.Context())
	if err != nil {
		h.logger.Warn("github PRs failed", zap.Error(err))
		h.writeJSON(w, map[string]interface{}{"pull_requests": []interface{}{}})
		return
	}
	stars, _ := h.github.TotalStars(r.Context())
	h.writeJSON(w, map[string]interface{}{"pull_requests": prs, "total_stars": stars})
}

func (h *IntegrationHandler) GitHubIssues(w http.ResponseWriter, r *http.Request) {
	if h.github == nil || h.github.Token == "" {
		h.writeJSON(w, map[string]interface{}{"issues": []interface{}{}})
		return
	}
	issues, err := h.github.ListMyIssues(r.Context())
	if err != nil {
		h.logger.Warn("github issues failed", zap.Error(err))
		h.writeJSON(w, map[string]interface{}{"issues": []interface{}{}})
		return
	}
	h.writeJSON(w, map[string]interface{}{"issues": issues})
}

func (h *IntegrationHandler) GitHubActivity(w http.ResponseWriter, r *http.Request) {
	if h.github == nil || h.github.Token == "" {
		h.writeJSON(w, map[string]interface{}{"events": []interface{}{}})
		return
	}
	events, err := h.github.RecentActivity(r.Context())
	if err != nil {
		h.writeJSON(w, map[string]interface{}{"events": []interface{}{}})
		return
	}
	h.writeJSON(w, map[string]interface{}{"events": events})
}

// ── Spotify ──

func (h *IntegrationHandler) SpotifyNowPlaying(w http.ResponseWriter, r *http.Request) {
	if h.spotify == nil || !h.spotify.IsConfigured() {
		h.writeJSON(w, map[string]interface{}{"track": nil})
		return
	}
	track, err := h.spotify.CurrentlyPlaying(r.Context())
	if err != nil {
		h.logger.Warn("spotify now-playing failed", zap.Error(err))
		h.writeJSON(w, map[string]interface{}{"track": nil})
		return
	}
	h.writeJSON(w, map[string]interface{}{"track": track})
}

func (h *IntegrationHandler) SpotifyPlay(w http.ResponseWriter, r *http.Request) {
	if h.spotify == nil || !h.spotify.IsConfigured() {
		h.writeErr(w, http.StatusServiceUnavailable, "spotify not configured")
		return
	}
	// Support playing a specific playlist
	var body struct {
		PlaylistID string `json:"playlist_id"`
		Query      string `json:"query"`
	}
	json.NewDecoder(r.Body).Decode(&body)

	var err error
	switch {
	case body.PlaylistID != "":
		err = h.spotify.PlayPlaylist(r.Context(), body.PlaylistID)
	case body.Query != "":
		err = h.spotify.SearchAndPlay(r.Context(), body.Query)
	default:
		err = h.spotify.Play(r.Context())
	}
	if err != nil {
		h.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.writeJSON(w, map[string]bool{"ok": true})
}

func (h *IntegrationHandler) SpotifyPause(w http.ResponseWriter, r *http.Request) {
	if h.spotify == nil || !h.spotify.IsConfigured() {
		h.writeErr(w, http.StatusServiceUnavailable, "spotify not configured")
		return
	}
	if err := h.spotify.Pause(r.Context()); err != nil {
		h.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.writeJSON(w, map[string]bool{"ok": true})
}

func (h *IntegrationHandler) SpotifyNext(w http.ResponseWriter, r *http.Request) {
	if h.spotify == nil || !h.spotify.IsConfigured() {
		h.writeErr(w, http.StatusServiceUnavailable, "spotify not configured")
		return
	}
	if err := h.spotify.Next(r.Context()); err != nil {
		h.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.writeJSON(w, map[string]bool{"ok": true})
}

func (h *IntegrationHandler) SpotifyPrevious(w http.ResponseWriter, r *http.Request) {
	if h.spotify == nil || !h.spotify.IsConfigured() {
		h.writeErr(w, http.StatusServiceUnavailable, "spotify not configured")
		return
	}
	if err := h.spotify.Previous(r.Context()); err != nil {
		h.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.writeJSON(w, map[string]bool{"ok": true})
}

func (h *IntegrationHandler) SpotifyPlaylists(w http.ResponseWriter, r *http.Request) {
	if h.spotify == nil || !h.spotify.IsConfigured() {
		h.writeJSON(w, map[string]interface{}{"playlists": []interface{}{}})
		return
	}
	playlists, err := h.spotify.ListPlaylists(r.Context())
	if err != nil {
		h.writeJSON(w, map[string]interface{}{"playlists": []interface{}{}})
		return
	}
	h.writeJSON(w, map[string]interface{}{"playlists": playlists})
}

// ── Gaming ──

func (h *IntegrationHandler) GamingCurrent(w http.ResponseWriter, r *http.Request) {
	if h.gaming == nil || !h.gaming.IsConfigured() {
		h.writeJSON(w, map[string]interface{}{"game": nil})
		return
	}
	game, err := h.gaming.CurrentGame(r.Context())
	if err != nil {
		h.writeJSON(w, map[string]interface{}{"game": nil})
		return
	}
	h.writeJSON(w, map[string]interface{}{"game": game})
}

func (h *IntegrationHandler) GamingRecent(w http.ResponseWriter, r *http.Request) {
	if h.gaming == nil || !h.gaming.IsConfigured() {
		h.writeJSON(w, map[string]interface{}{"games": []interface{}{}})
		return
	}
	games, err := h.gaming.RecentGames(r.Context())
	if err != nil {
		h.writeJSON(w, map[string]interface{}{"games": []interface{}{}})
		return
	}
	h.writeJSON(w, map[string]interface{}{"games": games})
}

func (h *IntegrationHandler) GamingLog(w http.ResponseWriter, r *http.Request) {
	var body struct {
		GameName string `json:"game_name"`
		Minutes  int    `json:"minutes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.GameName == "" {
		h.writeErr(w, http.StatusBadRequest, "game_name and minutes required")
		return
	}
	if err := h.gaming.LogSession(r.Context(), body.GameName, body.Minutes); err != nil {
		h.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.writeJSON(w, map[string]bool{"ok": true})
}

// ── OpenProject ──

func (h *IntegrationHandler) OPTasks(w http.ResponseWriter, r *http.Request) {
	if h.op == nil || !h.op.IsConfigured() {
		h.writeJSON(w, map[string]interface{}{"work_packages": []interface{}{}})
		return
	}
	tasks, err := h.op.ListMyWorkPackages(r.Context())
	if err != nil {
		h.logger.Warn("openproject tasks failed", zap.Error(err))
		h.writeJSON(w, map[string]interface{}{"work_packages": []interface{}{}})
		return
	}
	h.writeJSON(w, map[string]interface{}{"work_packages": tasks})
}

func (h *IntegrationHandler) OPCreateTask(w http.ResponseWriter, r *http.Request) {
	if h.op == nil || !h.op.IsConfigured() {
		h.writeErr(w, http.StatusServiceUnavailable, "openproject not configured")
		return
	}
	var body struct {
		ProjectID   int    `json:"project_id"`
		Subject     string `json:"subject"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Subject == "" {
		h.writeErr(w, http.StatusBadRequest, "subject required")
		return
	}
	wp, err := h.op.CreateWorkPackage(r.Context(), body.ProjectID, body.Subject, body.Description)
	if err != nil {
		h.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.writeJSON(w, wp)
}

// ── News ──

func (h *IntegrationHandler) NewsTop(w http.ResponseWriter, r *http.Request) {
	if h.news == nil {
		h.writeJSON(w, map[string]interface{}{"stories": []interface{}{}})
		return
	}
	stories, err := h.news.TopStories(r.Context(), 8)
	if err != nil {
		h.writeJSON(w, map[string]interface{}{"stories": []interface{}{}})
		return
	}
	h.writeJSON(w, map[string]interface{}{"stories": stories})
}

// ── Insights ──

func (h *IntegrationHandler) Insights(w http.ResponseWriter, r *http.Request) {
	ins, err := h.engine.Generate(r.Context())
	if err != nil {
		h.writeJSON(w, map[string]interface{}{"insights": []interface{}{}})
		return
	}
	h.writeJSON(w, map[string]interface{}{"insights": ins})
}

// TopInsight exposes the engine's highest-scoring current insight so callers
// like session greetings can volunteer it proactively, not just serve it to
// whoever happens to click the insights strip.
func (h *IntegrationHandler) TopInsight(ctx context.Context) *insights.Insight {
	return h.engine.TopInsight(ctx)
}
