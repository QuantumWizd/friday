package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/robfig/cron/v3"
	"go.uber.org/zap"

	"github.com/raghulr/voice-research-assistant/internal/api"
	"github.com/raghulr/voice-research-assistant/internal/config"
	"github.com/raghulr/voice-research-assistant/internal/memory"
	"github.com/raghulr/voice-research-assistant/internal/orchestrator"
	"github.com/raghulr/voice-research-assistant/internal/persona"
	"github.com/raghulr/voice-research-assistant/internal/planning"
	"github.com/raghulr/voice-research-assistant/internal/reminders"
	"github.com/raghulr/voice-research-assistant/internal/storage"
	"github.com/raghulr/voice-research-assistant/internal/tools"
	googletools "github.com/raghulr/voice-research-assistant/internal/tools/google"
	"github.com/raghulr/voice-research-assistant/internal/voice"
	ghclient "github.com/raghulr/voice-research-assistant/internal/integrations/github"
	"github.com/raghulr/voice-research-assistant/internal/integrations/gametracker"
	"github.com/raghulr/voice-research-assistant/internal/integrations/news"
	"github.com/raghulr/voice-research-assistant/internal/integrations/ntfy"
	"github.com/raghulr/voice-research-assistant/internal/integrations/openproject"
	"github.com/raghulr/voice-research-assistant/internal/integrations/spotify"
	"github.com/raghulr/voice-research-assistant/internal/integrations/sysmonitor"
	"github.com/raghulr/voice-research-assistant/internal/insights"
	rtcpkg "github.com/raghulr/voice-research-assistant/internal/webrtc"
	"github.com/raghulr/voice-research-assistant/pkg/logger"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	log, err := logger.New(cfg.Logging.Level)
	if err != nil {
		return fmt.Errorf("failed to create logger: %w", err)
	}
	defer log.Sync()

	ctx := context.Background()
	store, err := storage.New(ctx, cfg.Database.URL)
	if err != nil {
		return fmt.Errorf("failed to create storage: %w", err)
	}
	defer store.Close()

	log.Info("database connection established")

	// Initialize Google Custom Search (free tier: 100 queries/day)
	searchTool := tools.NewPlaceholderSearch()
	searchTool.SetGoogleCredentials(cfg.Search.GoogleAPIKey, cfg.Search.GoogleSearchID)

	if cfg.Search.GoogleAPIKey != "" && cfg.Search.GoogleSearchID != "" {
		log.Info("initialized Google Custom Search API (free: 100 queries/day)")
	} else {
		log.Warn("Google Custom Search not configured - will show setup instructions when you try to search")
	}

	fetchTool := tools.NewHTTPFetcher(&cfg.Security)

	// Initialize LLM — Gemma running locally via llama.cpp / LM Studio
	llmTool := tools.NewGemmaLLM(cfg.Gemma.BaseURL, cfg.Gemma.APIKey, cfg.Gemma.Model, store, cfg.LLM.EnableLogging)
	log.Info("initialized Gemma LLM (local)", zap.String("base_url", cfg.Gemma.BaseURL), zap.String("model", cfg.Gemma.Model))

	mem := memory.New(store.Pool())
	log.Info("memory system initialized")

	orch := orchestrator.New(searchTool, fetchTool, llmTool, mem, store, &cfg.Security, log)
	handler := api.NewHandler(orch, store, log)

	// ── Voice API setup ───────────────────────────────────────────────────────
	// STT: use Groq Whisper (free, fast)
	sttKey := cfg.Groq.APIKey
	if sttKey == "" {
		log.Warn("GROQ_API_KEY not set — voice transcription will be unavailable")
	} else {
		log.Info("voice STT: using Groq Whisper (free tier)")
	}
	stt := voice.NewSTT(sttKey)
	// LLM_API_KEY (per tts.go's provider doc) wires up the OpenAI TTS fallback —
	// previously hardcoded to "" here, silently disabling it regardless of any
	// key being set, leaving no real fallback if ElevenLabs ever fails.
	tts := voice.NewTTS(os.Getenv("LLM_API_KEY"))
	log.Info("voice TTS provider", zap.String("provider", tts.Provider()))

	// LLM pool — Gemma via Google AI Studio (free)
	var namedLLMs []orchestrator.NamedLLM

	gemmaLLM := tools.NewGemmaLLM(cfg.Gemma.BaseURL, cfg.Gemma.APIKey, cfg.Gemma.Model, store, cfg.LLM.EnableLogging)
	namedLLMs = append(namedLLMs, orchestrator.NamedLLM{Provider: "gemma", Model: cfg.Gemma.Model, Tool: gemmaLLM})
	log.Info("voice: LLM pool ready", zap.String("provider", "gemma"), zap.String("model", cfg.Gemma.Model))

	reminderHub := reminders.NewHub()
	reminderSvc := reminders.New(store.Pool(), reminderHub, log)
	reminderSvc.StartPoller(ctx)
	log.Info("reminder system initialized")

	p, err := persona.Load("persona.json")
	if err != nil {
		log.Warn("failed to load persona.json, personal questions will not be answered", zap.Error(err))
		p = &persona.Persona{AIName: "Friday"}
	} else {
		p.SetGemma(cfg.Gemma.BaseURL, cfg.Gemma.APIKey, cfg.Gemma.Model)
		log.Info("persona loaded", zap.String("ai_name", p.AIName), zap.Int("personal_qa", len(p.PersonalQA)))
	}
	// Inject persona into every AgentAnswer call, not just questions
	// classified as "personal" — otherwise research answers stay generic.
	orch.SetPersonaVoice(p.VoicePrompt())

	// Google Calendar + Gmail (optional — only active when GOOGLE_CLIENT_ID is set)
	var googleClient *googletools.Client
	if cfg.Google.ClientID != "" && cfg.Google.ClientSecret != "" {
		googleClient = googletools.NewClient(store.Pool(), cfg.Google.ClientID, cfg.Google.ClientSecret, cfg.Google.RedirectURL)
		if googleClient.IsAuthorised(ctx) {
			log.Info("google oauth: already authorised — calendar and gmail ready")
		} else {
			log.Info("google oauth: not yet authorised — visit /auth/google to connect", zap.String("redirect_url", cfg.Google.RedirectURL))
		}
	} else {
		log.Info("google tools disabled — set GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET to enable")
	}

	ntfyClient := ntfy.New(cfg.Integrations.NtfyTopic)
	if ntfyClient.IsConfigured() {
		log.Info("ntfy push notifications enabled")
	} else {
		log.Info("ntfy push notifications disabled — set NTFY_TOPIC to enable BRD-ready alerts")
	}

	// Shared across the HTTP and WebRTC turn-handling paths so a "planning mode"
	// session behaves identically regardless of which one the browser is using.
	planningMgr := planning.NewManager(store, ntfyClient, log)

	voiceHandler := api.NewVoiceHandler(stt, tts, orch, namedLLMs, store, mem, p, planningMgr, googleClient, reminderSvc, log)
	googleHandler := api.NewGoogleHandler(googleClient, log)
	reminderHandler := api.NewReminderHandler(reminderSvc, reminderHub, log)

	peerFactory := rtcpkg.NewPeerFactory(stt, tts, orch, mem, store, planningMgr, log)
	signalingHandler := rtcpkg.NewSignalingHandler(peerFactory, log)
	log.Info("webrtc: signaling handler registered", zap.String("path", "/ws/voice"))

	// ── Integration clients ──
	sysMon := sysmonitor.New()

	ghClient := ghclient.New(cfg.Integrations.GitHubToken, cfg.Integrations.GitHubUsername)
	if cfg.Integrations.GitHubToken != "" {
		log.Info("github integration enabled", zap.String("username", cfg.Integrations.GitHubUsername))
	}

	spClient := spotify.New(cfg.Integrations.SpotifyClientID, cfg.Integrations.SpotifyClientSecret, cfg.Integrations.SpotifyRefreshToken)
	if spClient.IsConfigured() {
		log.Info("spotify integration enabled")
	}

	gmClient := gametracker.New(cfg.Integrations.SteamAPIKey, cfg.Integrations.SteamUserID)
	if gmClient.IsConfigured() {
		log.Info("gaming integration enabled", zap.String("steam_user", cfg.Integrations.SteamUserID))
	}

	opClient := openproject.New(cfg.Integrations.OpenProjectURL, cfg.Integrations.OpenProjectAPIKey)
	if opClient.IsConfigured() {
		log.Info("openproject integration enabled", zap.String("url", cfg.Integrations.OpenProjectURL))
	}

	newsClient := news.New()
	log.Info("news integration enabled")

	insightsEngine := insights.New(spClient, ghClient, gmClient, opClient, sysMon)
	intHandler := api.NewIntegrationHandler(sysMon, ghClient, spClient, gmClient, opClient, newsClient, insightsEngine, log)
	voiceHandler.SetIntegrationHandler(intHandler)
	peerFactory.SetInsightsEngine(insightsEngine)

	router := api.SetupRouter(handler, voiceHandler, googleHandler, reminderHandler, signalingHandler, intHandler, store, log)

	if cfg.Digest.CronSchedule != "" && len(cfg.Digest.Sources) > 0 {
		c := cron.New()
		_, err := c.AddFunc(cfg.Digest.CronSchedule, func() {
			log.Info("running daily digest job")
			drafts, err := orch.DigestSources(context.Background(), cfg.Digest.Sources)
			if err != nil {
				log.Error("daily digest job failed", zap.Error(err))
				return
			}
			log.Info("daily digest job completed", zap.Int("drafts_created", len(drafts)))
		})
		if err != nil {
			log.Warn("failed to schedule daily digest", zap.Error(err))
		} else {
			c.Start()
			defer c.Stop()
			log.Info("daily digest job scheduled", zap.String("schedule", cfg.Digest.CronSchedule))
		}
	}	

	server := &http.Server{
		Addr:         fmt.Sprintf("%s:%s", cfg.Server.Host, cfg.Server.Port),
		Handler:      router,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 360 * time.Second, // LLM calls can take 4-5+ minutes with local models
		IdleTimeout:  120 * time.Second,
	}

	serverErrors := make(chan error, 1)
	go func() {
		log.Info("starting server", zap.String("addr", server.Addr))
		serverErrors <- server.ListenAndServe()
	}()

	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, os.Interrupt, syscall.SIGTERM)

	select {
	case err := <-serverErrors:
		return fmt.Errorf("server error: %w", err)
	case sig := <-shutdown:
		log.Info("shutting down", zap.String("signal", sig.String()))

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		if err := server.Shutdown(ctx); err != nil {
			server.Close()
			return fmt.Errorf("graceful shutdown failed: %w", err)
		}

		log.Info("shutdown complete")
	}

	return nil
}
