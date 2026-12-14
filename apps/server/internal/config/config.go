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
	Nvidia       NvidiaConfig
	Google       GoogleConfig
	Digest       DigestConfig
	Logging      LoggingConfig
	Integrations IntegrationsConfig
	Stocks       StocksConfig
}

// StocksConfig configures the Friday Stock Analyzer (/stocks).
type StocksConfig struct {
	// UpstoxAccessToken is optional for chart data; sent when set.
	UpstoxAccessToken string
	// GroqModel is the Groq model used for the AI news/technical analysis.
	GroqModel string
	// Upstox developer app (developer.upstox.com) for the demat login.
	UpstoxAPIKey      string
	UpstoxAPISecret   string
	UpstoxRedirectURL string
	// DataDir holds the Upstox session and the paper-trading book.
	DataDir string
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
	// LLMModel is the backup LLM used when the primary (NVIDIA) stalls.
	LLMModel string
	// FallbackAfter is how long to wait on the primary LLM before retrying on Groq.
	FallbackAfter time.Duration
}

// NvidiaConfig configures NVIDIA's hosted NIM APIs (build.nvidia.com). With
// APIKey set, the assistant's LLM, speech-to-text and text-to-speech all go
// through NVIDIA, and every call is archived to nim_calls for training.
type NvidiaConfig struct {
	APIKey         string
	BaseURL        string
	Model          string // chat model, e.g. nvidia/nemotron-3.5-lightning-30b-a3b
	Thinking       bool   // false sends chat_template_kwargs.enable_thinking=false (much faster replies)
	EmbedModel     string
	SpeechEnabled  bool // NVIDIA_SPEECH_ENABLED=false keeps STT/TTS on Groq/ElevenLabs
	SpeechServer   string
	ASRFunctionID  string
	ASROffline     bool
	TTSFunctionID  string
	TTSVoice       string
	SpeechLanguage string
	CodeModel      string // coding agent model (needs native tool calling)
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

	fallbackSeconds, err := strconv.Atoi(getEnv("LLM_FALLBACK_AFTER_SECONDS", "10"))
	if err != nil {
		return nil, fmt.Errorf("invalid LLM_FALLBACK_AFTER_SECONDS: %w", err)
	}

	// Parse LLM logging flag
	enableLLMLogging := getEnv("LLM_ENABLE_LOGGING", "true") == "true"

	cfg := &Config{
		Server: ServerConfig{
			Port: getEnv("SERVER_PORT", "7080"),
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
			APIKey:        getEnv("GROQ_API_KEY", ""),
			LLMModel:      getEnv("GROQ_LLM_MODEL", "openai/gpt-oss-120b"),
			FallbackAfter: time.Duration(fallbackSeconds) * time.Second,
		},
		Nvidia: NvidiaConfig{
			APIKey:         getEnv("NVIDIA_API_KEY", ""),
			BaseURL:        getEnv("NVIDIA_BASE_URL", "https://integrate.api.nvidia.com/v1"),
			// Benchmarked 2026-09-28 on the free tier: ~1s per reply with thinking
			// off. Many listed models 404 per-account or take 40s+ (cold starts).
			Model:          getEnv("NVIDIA_MODEL", "nvidia/nemotron-3.5-lightning-30b-a3b"),
			Thinking:       getEnv("NVIDIA_THINKING", "false") == "true",
			EmbedModel:     getEnv("NVIDIA_EMBED_MODEL", "nvidia/nemotron-3.5-embed-1b"),
			SpeechEnabled:  getEnv("NVIDIA_SPEECH_ENABLED", "true") == "true",
			// Empty speech server / function IDs fall back to nim.Default*.
			SpeechServer:   getEnv("NVIDIA_SPEECH_SERVER", ""),
			ASRFunctionID:  getEnv("NVIDIA_ASR_FUNCTION_ID", ""),
			ASROffline:     getEnv("NVIDIA_ASR_OFFLINE", "false") == "true",
			TTSFunctionID:  getEnv("NVIDIA_TTS_FUNCTION_ID", ""),
			TTSVoice:       getEnv("NVIDIA_TTS_VOICE", ""),
			SpeechLanguage: getEnv("NVIDIA_SPEECH_LANGUAGE", "en-US"),
			CodeModel:      getEnv("CODE_AGENT_MODEL", "nvidia/nemotron-3.5-lightning-30b-a3b"),
		},
		Google: GoogleConfig{
			ClientID:     getEnv("GOOGLE_CLIENT_ID", ""),
			ClientSecret: getEnv("GOOGLE_CLIENT_SECRET", ""),
			RedirectURL:  getEnv("GOOGLE_REDIRECT_URL", "http://localhost:"+getEnv("SERVER_PORT", "7080")+"/auth/google/callback"),
		},
		Digest: DigestConfig{
			CronSchedule: getEnv("DIGEST_CRON_SCHEDULE", "0 9 * * *"),
			Sources:      digestSources,
		},
		Logging: LoggingConfig{
			Level: getEnv("LOG_LEVEL", "info"),
		},
		Stocks: StocksConfig{
			UpstoxAccessToken: getEnv("UPSTOX_ACCESS_TOKEN", ""),
			GroqModel:         getEnv("GROQ_STOCK_MODEL", getEnv("GROQ_LLM_MODEL", "openai/gpt-oss-120b")),
			UpstoxAPIKey:      getEnv("UPSTOX_API_KEY", ""),
			UpstoxAPISecret:   getEnv("UPSTOX_API_SECRET", ""),
			UpstoxRedirectURL: getEnv("UPSTOX_REDIRECT_URL", "http://localhost:"+getEnv("SERVER_PORT", "7080")+"/auth/upstox/callback"),
			DataDir:           getEnv("STOCKS_DATA_DIR", "data"),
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
