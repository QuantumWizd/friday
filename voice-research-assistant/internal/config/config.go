package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	Server       ServerConfig
	Database     DatabaseConfig
	Security     SecurityConfig
	Search       SearchConfig
	LLM          LLMConfig
	Gemma        GemmaConfig
	Groq         GroqConfig
	Google       GoogleConfig
	Digest       DigestConfig
	Logging      LoggingConfig
	Integrations IntegrationsConfig
}

// IntegrationsConfig holds API credentials for the 5 dashboard integrations.
type IntegrationsConfig struct {
	// GitHub
	GitHubToken    string
	GitHubUsername string
	// Spotify
	SpotifyClientID     string
	SpotifyClientSecret string
	SpotifyRefreshToken string
	// Steam / Gaming
	SteamAPIKey  string
	SteamUserID  string
	// OpenProject
	OpenProjectURL    string
	OpenProjectAPIKey string
	// ntfy.sh push notifications (e.g. BRD-ready alerts)
	NtfyTopic string
}

type ServerConfig struct {
	Port string
	Host string
}

type DatabaseConfig struct {
	URL string
}

type SecurityConfig struct {
	MaxFetchSizeMB  int
	MaxFetchCount   int
	HTTPTimeout     time.Duration
	AllowedDomains  []string
}

type SearchConfig struct {
	GoogleAPIKey    string
	GoogleSearchID  string
}

type LLMConfig struct {
	Provider      string
	Model         string
	EnableLogging bool
}

type GemmaConfig struct {
	BaseURL string // OpenAI-compatible local server, e.g. http://localhost:8080/v1/
	APIKey  string // empty for local servers
	Model   string
}

type GroqConfig struct {
	APIKey string
}

type GoogleConfig struct {
	ClientID     string
	ClientSecret string
	RedirectURL  string
}

type DigestConfig struct {
	CronSchedule string
	Sources      []string
}

type LoggingConfig struct {
	Level string
}

func Load() (*Config, error) {
	_ = godotenv.Load()

	maxFetchSize, err := strconv.Atoi(getEnv("MAX_FETCH_SIZE_MB", "2"))
	if err != nil {
		return nil, fmt.Errorf("invalid MAX_FETCH_SIZE_MB: %w", err)
	}

	maxFetchCount, err := strconv.Atoi(getEnv("MAX_FETCH_COUNT", "5"))
	if err != nil {
		return nil, fmt.Errorf("invalid MAX_FETCH_COUNT: %w", err)
	}

	timeoutSeconds, err := strconv.Atoi(getEnv("HTTP_TIMEOUT_SECONDS", "30"))
	if err != nil {
		return nil, fmt.Errorf("invalid HTTP_TIMEOUT_SECONDS: %w", err)
	}

	allowedDomains := []string{}
	if domains := getEnv("ALLOWED_DOMAINS", ""); domains != "" {
		allowedDomains = strings.Split(domains, ",")
		for i := range allowedDomains {
			allowedDomains[i] = strings.TrimSpace(allowedDomains[i])
		}
	}

	digestSources := []string{}
	if sources := getEnv("DIGEST_SOURCES", ""); sources != "" {
		digestSources = strings.Split(sources, ",")
		for i := range digestSources {
			digestSources[i] = strings.TrimSpace(digestSources[i])
		}
	}

	// Parse LLM logging flag
	enableLLMLogging := getEnv("LLM_ENABLE_LOGGING", "true") == "true"

	cfg := &Config{
		Server: ServerConfig{
			Port: getEnv("SERVER_PORT", "8080"),
			Host: getEnv("SERVER_HOST", "0.0.0.0"),
		},
		Database: DatabaseConfig{
			URL: getEnv("DATABASE_URL", ""),
		},
		Security: SecurityConfig{
			MaxFetchSizeMB: maxFetchSize,
			MaxFetchCount:  maxFetchCount,
			HTTPTimeout:    time.Duration(timeoutSeconds) * time.Second,
			AllowedDomains: allowedDomains,
		},
		Search: SearchConfig{
			GoogleAPIKey:   getEnv("GOOGLE_API_KEY", ""),
			GoogleSearchID: getEnv("GOOGLE_SEARCH_ID", ""),
		},
		LLM: LLMConfig{
			Provider:      getEnv("LLM_PROVIDER", "gemma"),
			Model:         getEnv("LLM_MODEL", "gemma-3-4b-it"),
			EnableLogging: enableLLMLogging,
		},
		Gemma: GemmaConfig{
			BaseURL: getEnv("GEMMA_BASE_URL", "http://localhost:8080/v1/"),
			APIKey:  getEnv("GEMMA_API_KEY", "none"),
			Model:   getEnv("LLM_MODEL", "gemma3"),
		},
		Groq: GroqConfig{
			APIKey: getEnv("GROQ_API_KEY", ""),
		},
		Google: GoogleConfig{
			ClientID:     getEnv("GOOGLE_CLIENT_ID", ""),
			ClientSecret: getEnv("GOOGLE_CLIENT_SECRET", ""),
			RedirectURL:  getEnv("GOOGLE_REDIRECT_URL", "http://localhost:8080/auth/google/callback"),
		},
		Digest: DigestConfig{
			CronSchedule: getEnv("DIGEST_CRON_SCHEDULE", "0 9 * * *"),
			Sources:      digestSources,
		},
		Logging: LoggingConfig{
			Level: getEnv("LOG_LEVEL", "info"),
		},
		Integrations: IntegrationsConfig{
			GitHubToken:         getEnv("GITHUB_TOKEN", ""),
			GitHubUsername:      getEnv("GITHUB_USERNAME", ""),
			SpotifyClientID:     getEnv("SPOTIFY_CLIENT_ID", ""),
			SpotifyClientSecret: getEnv("SPOTIFY_CLIENT_SECRET", ""),
			SpotifyRefreshToken: getEnv("SPOTIFY_REFRESH_TOKEN", ""),
			SteamAPIKey:         getEnv("STEAM_API_KEY", ""),
			SteamUserID:         getEnv("STEAM_USER_ID", ""),
			OpenProjectURL:      getEnv("OPENPROJECT_URL", ""),
			OpenProjectAPIKey:   getEnv("OPENPROJECT_API_KEY", ""),
			NtfyTopic:           getEnv("NTFY_TOPIC", ""),
		},
	}

	if cfg.Database.URL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}

	return cfg, nil
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}
