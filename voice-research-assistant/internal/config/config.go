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
	Server   ServerConfig
	Database DatabaseConfig
	Security SecurityConfig
	Search   SearchConfig
	LLM      LLMConfig
	Digest   DigestConfig
	Logging  LoggingConfig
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
	APIKey        string
	Model         string
	OllamaBaseURL string // For Ollama provider
	EnableLogging bool   // Enable training data collection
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
			Provider:      getEnv("LLM_PROVIDER", "openai"),
			APIKey:        getEnv("LLM_API_KEY", ""),
			Model:         getEnv("LLM_MODEL", "gpt-4-turbo-preview"),
			OllamaBaseURL: getEnv("OLLAMA_BASE_URL", "http://localhost:11434"),
			EnableLogging: enableLLMLogging,
		},
		Digest: DigestConfig{
			CronSchedule: getEnv("DIGEST_CRON_SCHEDULE", "0 9 * * *"),
			Sources:      digestSources,
		},
		Logging: LoggingConfig{
			Level: getEnv("LOG_LEVEL", "info"),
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
