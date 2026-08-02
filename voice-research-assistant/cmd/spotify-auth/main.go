// spotify-auth performs the one-time Spotify OAuth flow and prints your refresh token.
//
// Usage:
//
//	go run ./cmd/spotify-auth
//
// Then open the printed URL in your browser, log in to Spotify,
// and paste the refresh token into your .env file.
package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/joho/godotenv"
)

const (
	redirectURI = "http://127.0.0.1:8888/callback"
	scopes      = "user-read-playback-state user-modify-playback-state user-read-currently-playing playlist-read-private playlist-read-collaborative"
)

func main() {
	_ = godotenv.Load()

	clientID := os.Getenv("SPOTIFY_CLIENT_ID")
	clientSecret := os.Getenv("SPOTIFY_CLIENT_SECRET")

	if clientID == "" || clientSecret == "" {
		fmt.Println("❌  SPOTIFY_CLIENT_ID and SPOTIFY_CLIENT_SECRET must be set in .env")
		os.Exit(1)
	}

	// Build the Spotify authorisation URL
	authURL := "https://accounts.spotify.com/authorize?" + url.Values{
		"client_id":     {clientID},
		"response_type": {"code"},
		"redirect_uri":  {redirectURI},
		"scope":         {scopes},
	}.Encode()

	fmt.Println()
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println("  Friday — Spotify Auth")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println()
	fmt.Println("⚠️  Before continuing, add this Redirect URI in your")
	fmt.Println("   Spotify Developer Dashboard → Edit Settings:")
	fmt.Println()
	fmt.Println("   http://127.0.0.1:8888/callback")
	fmt.Println()
	fmt.Println("   (developer.spotify.com/dashboard → your app → Settings)")
	fmt.Println()
	fmt.Println("Opening browser for Spotify login...")
	fmt.Println()

	openBrowser(authURL)

	// Start a local server to catch the callback
	codeCh := make(chan string, 1)
	srv := &http.Server{Addr: ":8888"}

	http.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		code := r.URL.Query().Get("code")
		errMsg := r.URL.Query().Get("error")

		if errMsg != "" {
			fmt.Fprintf(w, "<h2>❌ Spotify auth error: %s</h2><p>Close this tab and try again.</p>", errMsg)
			codeCh <- ""
			return
		}
		fmt.Fprint(w, `<html><body style="font-family:sans-serif;padding:40px;background:#0a0a1a;color:#e0e0f8">
<h2 style="color:#1db954">✅ Authorisation successful!</h2>
<p>Close this tab and check your terminal for the refresh token.</p>
</body></html>`)
		codeCh <- code
	})

	go func() { _ = srv.ListenAndServe() }()

	code := <-codeCh
	_ = srv.Shutdown(context.Background())

	if code == "" {
		fmt.Println("❌  No authorisation code received.")
		os.Exit(1)
	}

	// Exchange code for tokens — requires Basic auth header with clientID:clientSecret
	tokenReq, err := http.NewRequest("POST", "https://accounts.spotify.com/api/token",
		strings.NewReader(url.Values{
			"grant_type":   {"authorization_code"},
			"code":         {code},
			"redirect_uri": {redirectURI},
		}.Encode()))
	if err != nil {
		fmt.Printf("❌  Token request failed: %v\n", err)
		os.Exit(1)
	}
	creds := base64.StdEncoding.EncodeToString([]byte(clientID + ":" + clientSecret))
	tokenReq.Header.Set("Authorization", "Basic "+creds)
	tokenReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := http.DefaultClient.Do(tokenReq)
	if err != nil {
		fmt.Printf("❌  Token exchange failed: %v\n", err)
		os.Exit(1)
	}
	defer resp.Body.Close()

	var result struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		Error        string `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		fmt.Printf("❌  Failed to parse token response: %v\n", err)
		os.Exit(1)
	}

	if result.Error != "" || result.RefreshToken == "" {
		fmt.Printf("❌  Spotify returned an error: %s\n", result.Error)
		fmt.Println("    Make sure http://localhost:8888/callback is in your Spotify app's Redirect URIs.")
		os.Exit(1)
	}

	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println("✅  Got your Spotify Refresh Token!")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println()
	fmt.Println("Add this to your .env file:")
	fmt.Println()
	fmt.Printf("SPOTIFY_REFRESH_TOKEN=%s\n", result.RefreshToken)
	fmt.Println()
	fmt.Println("Then restart your Friday server and Spotify will be live.")
	fmt.Println()

	// Optionally auto-write to .env
	if writeToEnv(result.RefreshToken) {
		fmt.Println("✅  Already written to .env for you!")
	}
}

// writeToEnv tries to update SPOTIFY_REFRESH_TOKEN= in .env automatically.
func writeToEnv(token string) bool {
	data, err := os.ReadFile(".env")
	if err != nil {
		return false
	}
	lines := strings.Split(string(data), "\n")
	updated := false
	for i, line := range lines {
		if strings.HasPrefix(line, "SPOTIFY_REFRESH_TOKEN=") {
			lines[i] = "SPOTIFY_REFRESH_TOKEN=" + token
			updated = true
			break
		}
	}
	if !updated {
		return false
	}
	return os.WriteFile(".env", []byte(strings.Join(lines, "\n")), 0600) == nil
}

func openBrowser(u string) {
	var cmd string
	var args []string
	switch runtime.GOOS {
	case "darwin":
		cmd, args = "open", []string{u}
	case "linux":
		cmd, args = "xdg-open", []string{u}
	default:
		fmt.Printf("Open this URL in your browser:\n%s\n", u)
		return
	}
	_ = exec.Command(cmd, args...).Start()
}
