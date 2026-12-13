package spotify

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type Client struct {
	ClientID     string
	ClientSecret string
	RefreshToken string

	mu          sync.Mutex
	accessToken string
	tokenExpiry time.Time
	http        *http.Client
}

type Track struct {
	Name         string `json:"name"`
	Artist       string `json:"artist"`
	Album        string `json:"album"`
	AlbumImageURL string `json:"album_image_url"`
	IsPlaying    bool   `json:"is_playing"`
	ProgressMs   int    `json:"progress_ms"`
	DurationMs   int    `json:"duration_ms"`
}

type Playlist struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	TrackCount int    `json:"track_count"`
	DurationMs int    `json:"duration_ms"`
	ImageURL   string `json:"image_url"`
}

func New(clientID, clientSecret, refreshToken string) *Client {
	return &Client{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RefreshToken: refreshToken,
		http:         &http.Client{Timeout: 10 * time.Second},
	}
}

func (c *Client) IsConfigured() bool {
	return c.ClientID != "" && c.ClientSecret != "" && c.RefreshToken != ""
}

// CurrentlyPlaying returns the track currently playing, or nil if paused/nothing.
func (c *Client) CurrentlyPlaying(ctx context.Context) (*Track, error) {
	token, err := c.accessTokenFor(ctx)
	if err != nil {
		return nil, err
	}
	var raw struct {
		IsPlaying bool `json:"is_playing"`
		Progress  int  `json:"progress_ms"`
		Item      *struct {
			Name       string `json:"name"`
			DurationMs int    `json:"duration_ms"`
			Artists    []struct{ Name string `json:"name"` } `json:"artists"`
			Album      struct {
				Name   string `json:"name"`
				Images []struct{ URL string `json:"url"` } `json:"images"`
			} `json:"album"`
		} `json:"item"`
	}
	if err := c.spotifyGet(ctx, token, "https://api.spotify.com/v1/me/player/currently-playing", &raw); err != nil {
		return nil, err
	}
	if raw.Item == nil {
		return nil, nil
	}
	artist := ""
	if len(raw.Item.Artists) > 0 {
		names := make([]string, len(raw.Item.Artists))
		for i, a := range raw.Item.Artists {
			names[i] = a.Name
		}
		artist = strings.Join(names, ", ")
	}
	imgURL := ""
	if len(raw.Item.Album.Images) > 0 {
		imgURL = raw.Item.Album.Images[0].URL
	}
	return &Track{
		Name:          raw.Item.Name,
		Artist:        artist,
		Album:         raw.Item.Album.Name,
		AlbumImageURL: imgURL,
		IsPlaying:     raw.IsPlaying,
		ProgressMs:    raw.Progress,
		DurationMs:    raw.Item.DurationMs,
	}, nil
}

func (c *Client) Play(ctx context.Context) error {
	return c.spotifyPut(ctx, "https://api.spotify.com/v1/me/player/play", nil)
}

func (c *Client) Pause(ctx context.Context) error {
	return c.spotifyPut(ctx, "https://api.spotify.com/v1/me/player/pause", nil)
}

func (c *Client) Next(ctx context.Context) error {
	return c.spotifyPost(ctx, "https://api.spotify.com/v1/me/player/next", nil)
}

func (c *Client) Previous(ctx context.Context) error {
	return c.spotifyPost(ctx, "https://api.spotify.com/v1/me/player/previous", nil)
}

func (c *Client) SetVolume(ctx context.Context, pct int) error {
	return c.spotifyPut(ctx, fmt.Sprintf("https://api.spotify.com/v1/me/player/volume?volume_percent=%d", pct), nil)
}

func (c *Client) PlayPlaylist(ctx context.Context, playlistID string) error {
	body := map[string]string{"context_uri": "spotify:playlist:" + playlistID}
	return c.spotifyPut(ctx, "https://api.spotify.com/v1/me/player/play", body)
}

func (c *Client) SearchAndPlay(ctx context.Context, query string) error {
	token, err := c.accessTokenFor(ctx)
	if err != nil {
		return err
	}
	var result struct {
		Tracks struct {
			Items []struct{ URI string `json:"uri"` } `json:"items"`
		} `json:"tracks"`
	}
	searchURL := "https://api.spotify.com/v1/search?q=" + url.QueryEscape(query) + "&type=track&limit=1"
	if err := c.spotifyGet(ctx, token, searchURL, &result); err != nil {
		return err
	}
	if len(result.Tracks.Items) == 0 {
		return fmt.Errorf("no tracks found for %q", query)
	}
	body := map[string]interface{}{"uris": []string{result.Tracks.Items[0].URI}}
	return c.spotifyPut(ctx, "https://api.spotify.com/v1/me/player/play", body)
}

func (c *Client) ListPlaylists(ctx context.Context) ([]Playlist, error) {
	token, err := c.accessTokenFor(ctx)
	if err != nil {
		return nil, err
	}
	var raw struct {
		Items []struct {
			ID     string `json:"id"`
			Name   string `json:"name"`
			Tracks struct{ Total int `json:"total"` } `json:"tracks"`
			Images []struct{ URL string `json:"url"` } `json:"images"`
		} `json:"items"`
	}
	if err := c.spotifyGet(ctx, token, "https://api.spotify.com/v1/me/playlists?limit=20", &raw); err != nil {
		return nil, err
	}
	playlists := make([]Playlist, 0, len(raw.Items))
	for _, item := range raw.Items {
		imgURL := ""
		if len(item.Images) > 0 {
			imgURL = item.Images[0].URL
		}
		playlists = append(playlists, Playlist{
			ID:         item.ID,
			Name:       item.Name,
			TrackCount: item.Tracks.Total,
			ImageURL:   imgURL,
		})
	}
	return playlists, nil
}

// ── token refresh ──

func (c *Client) accessTokenFor(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.accessToken != "" && time.Now().Before(c.tokenExpiry) {
		return c.accessToken, nil
	}
	return c.refreshAccessToken(ctx)
}

func (c *Client) refreshAccessToken(ctx context.Context) (string, error) {
	data := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {c.RefreshToken}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://accounts.spotify.com/api/token", strings.NewReader(data.Encode()))
	if err != nil {
		return "", err
	}
	creds := base64.StdEncoding.EncodeToString([]byte(c.ClientID + ":" + c.ClientSecret))
	req.Header.Set("Authorization", "Basic "+creds)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var tok struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tok); err != nil {
		return "", err
	}
	c.accessToken = tok.AccessToken
	c.tokenExpiry = time.Now().Add(time.Duration(tok.ExpiresIn-30) * time.Second)
	return c.accessToken, nil
}

// ── HTTP helpers ──

func (c *Client) spotifyGet(ctx context.Context, token, url string, out interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 204 {
		return nil // no content
	}
	if resp.StatusCode >= 400 {
		return spotifyAPIError(resp, "GET", url)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// spotifyAPIError reads Spotify's JSON error body (e.g. {"error":{"message":"..."}})
// so callers see the actual reason instead of just a bare status code.
func spotifyAPIError(resp *http.Response, method, url string) error {
	body, _ := io.ReadAll(resp.Body)
	var parsed struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &parsed) == nil && parsed.Error.Message != "" {
		return fmt.Errorf("spotify %s %s: status %d: %s", method, url, resp.StatusCode, parsed.Error.Message)
	}
	msg := strings.TrimSpace(string(body))
	if msg == "" {
		return fmt.Errorf("spotify %s %s: status %d", method, url, resp.StatusCode)
	}
	return fmt.Errorf("spotify %s %s: status %d: %s", method, url, resp.StatusCode, msg)
}

func (c *Client) spotifyPut(ctx context.Context, apiURL string, body interface{}) error {
	token, err := c.accessTokenFor(ctx)
	if err != nil {
		return err
	}
	var buf *bytes.Buffer
	if body != nil {
		data, _ := json.Marshal(body)
		buf = bytes.NewBuffer(data)
	} else {
		buf = bytes.NewBuffer(nil)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, apiURL, buf)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return spotifyAPIError(resp, "PUT", apiURL)
	}
	return nil
}

func (c *Client) spotifyPost(ctx context.Context, apiURL string, body interface{}) error {
	token, err := c.accessTokenFor(ctx)
	if err != nil {
		return err
	}
	var buf *bytes.Buffer
	if body != nil {
		data, _ := json.Marshal(body)
		buf = bytes.NewBuffer(data)
	} else {
		buf = bytes.NewBuffer(nil)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL, buf)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return spotifyAPIError(resp, "POST", apiURL)
	}
	return nil
}
