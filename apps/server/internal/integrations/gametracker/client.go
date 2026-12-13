package gametracker

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

type Client struct {
	SteamAPIKey string
	SteamUserID string
	sessionFile string
	http        *http.Client
}

type Game struct {
	AppID          int    `json:"app_id"`
	Name           string `json:"name"`
	ImageURL       string `json:"image_url"`
	TotalMinutes   int    `json:"total_minutes"`
	TodayMinutes   int    `json:"today_minutes"`
	SessionMinutes int    `json:"session_minutes,omitempty"`
	LastPlayed     string `json:"last_played,omitempty"`
	IsActive       bool   `json:"is_active,omitempty"`
}

type SessionEvent struct {
	Timestamp string `json:"ts"`
	Source    string `json:"source"`
	Event     string `json:"event"`
	GameName  string `json:"game_name"`
	AppID     int    `json:"app_id,omitempty"`
	Minutes   int    `json:"minutes,omitempty"`
}

func New(apiKey, userID string) *Client {
	home, _ := os.UserHomeDir()
	return &Client{
		SteamAPIKey: apiKey,
		SteamUserID: userID,
		sessionFile: filepath.Join(home, ".friday", "game_sessions.jsonl"),
		http:        &http.Client{Timeout: 10 * time.Second},
	}
}

func (c *Client) IsConfigured() bool {
	return c.SteamAPIKey != "" && c.SteamUserID != ""
}

// CurrentGame returns the game the user is currently playing via Steam presence.
func (c *Client) CurrentGame(ctx context.Context) (*Game, error) {
	if !c.IsConfigured() {
		return nil, nil
	}
	url := fmt.Sprintf("https://api.steampowered.com/ISteamUser/GetPlayerSummaries/v2/?key=%s&steamids=%s", c.SteamAPIKey, c.SteamUserID)
	var raw struct {
		Response struct {
			Players []struct {
				PersonaName  string `json:"personaname"`
				GameID       string `json:"gameid"`
				GameExtraInfo string `json:"gameextrainfo"`
			} `json:"players"`
		} `json:"response"`
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}
	if len(raw.Response.Players) == 0 || raw.Response.Players[0].GameExtraInfo == "" {
		return nil, nil
	}
	p := raw.Response.Players[0]
	return &Game{
		Name:     p.GameExtraInfo,
		IsActive: true,
	}, nil
}

// RecentGames fetches recently played games from Steam.
func (c *Client) RecentGames(ctx context.Context) ([]Game, error) {
	if !c.IsConfigured() {
		return nil, nil
	}
	url := fmt.Sprintf("https://api.steampowered.com/IPlayerService/GetRecentlyPlayedGames/v1/?key=%s&steamid=%s&count=10", c.SteamAPIKey, c.SteamUserID)
	var raw struct {
		Response struct {
			Games []struct {
				AppID           int    `json:"appid"`
				Name            string `json:"name"`
				Playtime2Weeks  int    `json:"playtime_2weeks"`
				PlaytimeForever int    `json:"playtime_forever"`
				ImgIconURL      string `json:"img_icon_url"`
			} `json:"games"`
		} `json:"response"`
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}
	games := make([]Game, 0, len(raw.Response.Games))
	for _, g := range raw.Response.Games {
		imgURL := ""
		if g.ImgIconURL != "" {
			imgURL = fmt.Sprintf("https://media.steampowered.com/steamcommunity/public/images/apps/%d/%s.jpg", g.AppID, g.ImgIconURL)
		}
		games = append(games, Game{
			AppID:        g.AppID,
			Name:         g.Name,
			TotalMinutes: g.PlaytimeForever,
			ImageURL:     imgURL,
		})
	}
	return games, nil
}

// LogSession appends a session event to the local JSONL log.
func (c *Client) LogSession(ctx context.Context, gameName string, durationMin int) error {
	if err := os.MkdirAll(filepath.Dir(c.sessionFile), 0755); err != nil {
		return err
	}
	f, err := os.OpenFile(c.sessionFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer f.Close()
	event := SessionEvent{
		Timestamp: time.Now().Format(time.RFC3339),
		Source:    "gaming",
		Event:     "session_end",
		GameName:  gameName,
		Minutes:   durationMin,
	}
	data, _ := json.Marshal(event)
	_, err = fmt.Fprintln(f, string(data))
	return err
}

// TodaysPlaytime sums gaming minutes for today from the local log.
func (c *Client) TodaysPlaytime(ctx context.Context) (map[string]int, error) {
	f, err := os.Open(c.sessionFile)
	if os.IsNotExist(err) {
		return map[string]int{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()

	today := time.Now().Format("2006-01-02")
	result := map[string]int{}
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		var ev SessionEvent
		if err := json.Unmarshal(scanner.Bytes(), &ev); err != nil {
			continue
		}
		ts, err := time.Parse(time.RFC3339, ev.Timestamp)
		if err != nil {
			continue
		}
		if ts.Format("2006-01-02") == today {
			result[ev.GameName] += ev.Minutes
		}
	}
	return result, nil
}

// ReadSessions returns all session events for insights analysis.
func (c *Client) ReadSessions() []SessionEvent {
	f, err := os.Open(c.sessionFile)
	if err != nil {
		return nil
	}
	defer f.Close()
	var events []SessionEvent
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		var ev SessionEvent
		if err := json.Unmarshal(scanner.Bytes(), &ev); err == nil {
			events = append(events, ev)
		}
	}
	return events
}
