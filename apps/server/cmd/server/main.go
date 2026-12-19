package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/robfig/cron/v3"
	"go.uber.org/zap"

	"github.com/raghulr/voice-research-assistant/internal/agenttools"
	"github.com/raghulr/voice-research-assistant/internal/alerts"
	"github.com/raghulr/voice-research-assistant/internal/api"
	"github.com/raghulr/voice-research-assistant/internal/codeagent"
	"github.com/raghulr/voice-research-assistant/internal/config"
	"github.com/raghulr/voice-research-assistant/internal/events"
	"github.com/raghulr/voice-research-assistant/internal/evolve"
	"github.com/raghulr/voice-research-assistant/internal/insights"
	"github.com/raghulr/voice-research-assistant/internal/integrations/gametracker"
	ghclient "github.com/raghulr/voice-research-assistant/internal/integrations/github"
	"github.com/raghulr/voice-research-assistant/internal/integrations/news"
	"github.com/raghulr/voice-research-assistant/internal/integrations/ntfy"
	"github.com/raghulr/voice-research-assistant/internal/integrations/openproject"
	"github.com/raghulr/voice-research-assistant/internal/integrations/spotify"
	"github.com/raghulr/voice-research-assistant/internal/integrations/sysmonitor"
	"github.com/raghulr/voice-research-assistant/internal/intraday"
	"github.com/raghulr/voice-research-assistant/internal/learning"
	"github.com/raghulr/voice-research-assistant/internal/memory"
	"github.com/raghulr/voice-research-assistant/internal/models"
	"github.com/raghulr/voice-research-assistant/internal/nim"
	"github.com/raghulr/voice-research-assistant/internal/orchestrator"
	"github.com/raghulr/voice-research-assistant/internal/persona"
	"github.com/raghulr/voice-research-assistant/internal/planning"
	"github.com/raghulr/voice-research-assistant/internal/reminders"
	"github.com/raghulr/voice-research-assistant/internal/stocks"
	"github.com/raghulr/voice-research-assistant/internal/storage"
	"github.com/raghulr/voice-research-assistant/internal/telegrambot"
	"github.com/raghulr/voice-research-assistant/internal/tools"
	googletools "github.com/raghulr/voice-research-assistant/internal/tools/google"
	"github.com/raghulr/voice-research-assistant/internal/trader"
	"github.com/raghulr/voice-research-assistant/internal/voice"
	rtcpkg "github.com/raghulr/voice-research-assistant/internal/webrtc"
	"github.com/raghulr/voice-research-assistant/internal/world"
	"github.com/raghulr/voice-research-assistant/internal/worldtools"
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

	// Every call to NVIDIA's hosted models is archived here (nim_calls) as
	// training data for our own model.
	nimArchive := nim.NewArchive(store.Pool(), log)

	// LLM — NVIDIA's hosted models (build.nvidia.com, free) when NVIDIA_API_KEY
	// is set, otherwise Gemma running locally via llama.cpp / LM Studio. Both
	// speak the OpenAI chat API, so the same client serves either.
	llmProvider, llmBaseURL, llmAPIKey, llmModel := "gemma", cfg.Gemma.BaseURL, cfg.Gemma.APIKey, cfg.Gemma.Model
	var llmHTTP *http.Client
	var llmTemplateKwargs map[string]any
	if cfg.Nvidia.APIKey != "" {
		llmProvider, llmBaseURL, llmAPIKey, llmModel = "nvidia", cfg.Nvidia.BaseURL, cfg.Nvidia.APIKey, cfg.Nvidia.Model
		llmHTTP = nim.NewHTTPClient(nimArchive, 300*time.Second)
		if !cfg.Nvidia.Thinking {
			llmTemplateKwargs = map[string]any{"enable_thinking": false}
		}
	}
	// Groq's free tier backs up NVIDIA's when it stalls under load. Its traffic
	// goes through the same archiving client, so fallback answers are saved too.
	var groqLLM *tools.GemmaLLM
	if llmProvider == "nvidia" && cfg.Groq.APIKey != "" && cfg.Groq.FallbackAfter > 0 {
		groqLLM = tools.NewGemmaLLM("https://api.groq.com/openai/v1", cfg.Groq.APIKey, cfg.Groq.LLMModel, store, false)
		groqLLM.SetHTTPClient(llmHTTP)
		log.Info("LLM fallback enabled", zap.String("model", cfg.Groq.LLMModel), zap.Duration("after", cfg.Groq.FallbackAfter))
	}
	newLLM := func() *tools.GemmaLLM {
		l := tools.NewGemmaLLM(llmBaseURL, llmAPIKey, llmModel, store, cfg.LLM.EnableLogging)
		if llmHTTP != nil {
			l.SetHTTPClient(llmHTTP)
		}
		l.SetChatTemplateKwargs(llmTemplateKwargs)
		if groqLLM != nil {
			l.SetFallback(groqLLM, cfg.Groq.FallbackAfter)
		}
		return l
	}
	llmTool := newLLM()
	log.Info("initialized LLM", zap.String("provider", llmProvider), zap.String("base_url", llmBaseURL), zap.String("model", llmModel))

	mem := memory.New(store.Pool())
	log.Info("memory system initialized")

	orch := orchestrator.New(searchTool, fetchTool, llmTool, mem, store, &cfg.Security, log)

	// Self-learning: Friday researches topics on the web, distils facts and saves
	// them (memory_entries type 'fact') plus a training example for later fine-tuning.
	if err := store.EnsureKnowledgeTables(ctx); err != nil {
		log.Warn("learning: could not prepare knowledge tables — learned facts won't be saved", zap.Error(err))
	}
	learnMax, _ := strconv.Atoi(os.Getenv("FRIDAY_LEARN_MAX_PER_DAY"))
	learner := &learning.Learner{
		Search: searchTool, Fetch: fetchTool, Chat: orch.Complete,
		Facts: mem, Ledger: mem, Model: llmModel, Log: log, MaxPerDay: learnMax,
		Sink: func(ctx context.Context, input, output, model string) error {
			return store.StoreTrainingData(ctx, &models.TrainingDataRecord{
				ID: uuid.New(), CreatedAt: time.Now(), TaskType: models.TrainingDataTypeKnowledge,
				Input: input, Output: output, ModelUsed: model,
			})
		},
	}
	orch.SetLearner(learner)
	knowledgeHandler := api.NewKnowledgeHandler(mem, learner, log)
	handler := api.NewHandler(orch, store, log)

	// ── Voice API setup ───────────────────────────────────────────────────────
	// STT: NVIDIA Riva (wav/ogg) with Groq Whisper as fallback and for webm.
	stt := voice.NewSTT(cfg.Groq.APIKey)
	// LLM_API_KEY (per tts.go's provider doc) wires up the OpenAI TTS fallback —
	// previously hardcoded to "" here, silently disabling it regardless of any
	// key being set, leaving no real fallback if ElevenLabs ever fails.
	tts := voice.NewTTS(os.Getenv("LLM_API_KEY"))

	var nimSpeech *nim.Speech
	if cfg.Nvidia.APIKey != "" && cfg.Nvidia.SpeechEnabled {
		nimSpeech, err = nim.NewSpeech(cfg.Nvidia.APIKey, nim.SpeechConfig{
			Server:        cfg.Nvidia.SpeechServer,
			ASRFunctionID: cfg.Nvidia.ASRFunctionID,
			ASROffline:    cfg.Nvidia.ASROffline,
			TTSFunctionID: cfg.Nvidia.TTSFunctionID,
			Language:      cfg.Nvidia.SpeechLanguage,
			Voice:         cfg.Nvidia.TTSVoice,
		}, nimArchive)
		if err != nil {
			log.Warn("nvidia speech unavailable", zap.Error(err))
		} else {
			defer nimSpeech.Close()
			stt.SetNVIDIA(nimSpeech)
			tts.SetNVIDIA(nimSpeech)
		}
	}
	log.Info("voice STT provider", zap.String("provider", stt.Provider()))
	log.Info("voice TTS provider", zap.String("provider", tts.Provider()))

	nimClient := nim.NewClient(cfg.Nvidia.APIKey, cfg.Nvidia.BaseURL, nimArchive)
	nimHandler := api.NewNIMHandler(nimClient, nimSpeech, nimArchive, cfg.Nvidia.Model, cfg.Nvidia.EmbedModel, log)
	if nimClient.Configured() {
		log.Info("nvidia NIM enabled — all calls archived to nim_calls", zap.String("model", cfg.Nvidia.Model))
	} else {
		log.Info("nvidia NIM disabled — set NVIDIA_API_KEY (free at build.nvidia.com) to enable")
	}

	// Coding agent — NVIDIA model with native tool calling, Groq as backup.
	// Both go through the archiving client, so every run becomes training data.
	codeLLM := &codeagent.LLM{
		BaseURL: cfg.Nvidia.BaseURL, APIKey: cfg.Nvidia.APIKey, Model: cfg.Nvidia.CodeModel,
		HTTP: nim.NewHTTPClient(nimArchive, 5*time.Minute),
	}
	if !cfg.Nvidia.Thinking {
		codeLLM.TemplateKwargs = map[string]any{"enable_thinking": false}
	}
	if cfg.Groq.APIKey != "" {
		codeLLM.Fallback = &codeagent.LLM{
			BaseURL: "https://api.groq.com/openai/v1", APIKey: cfg.Groq.APIKey, Model: cfg.Groq.LLMModel,
			HTTP: codeLLM.HTTP,
		}
		codeLLM.FallbackAfter = 3 * cfg.Groq.FallbackAfter // tool-call replies carry whole files
	}
	codeHandler := api.NewCodeHandler(codeagent.NewManager(codeLLM), store, log)

	// Semantic memory: NVIDIA embeddings + pgvector (migration 00014), on top
	// of the keyword search. Older memories get embedded in the background.
	if nimClient.Configured() {
		embedModel := cfg.Nvidia.EmbedModel
		mem.SetEmbedder(func(ctx context.Context, inputs []string, inputType string) ([][]float32, error) {
			return nimClient.Embed(ctx, embedModel, inputs, inputType)
		}, func(format string, args ...any) { log.Warn(fmt.Sprintf(format, args...)) })
		go func() {
			bctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
			defer cancel()
			if cleared, err := mem.UseEmbedModel(bctx, embedModel); err != nil {
				log.Warn("memory: could not record the embedding model", zap.Error(err))
			} else if cleared > 0 {
				log.Info("memory: embedding model changed — re-embedding", zap.String("model", embedModel), zap.Int64("cleared", cleared))
			}
			n, err := mem.Backfill(bctx)
			if err != nil {
				log.Warn("memory: embedding backfill stopped (will resume next start)", zap.Int("embedded", n), zap.Error(err))
			} else if n > 0 {
				log.Info("memory: embedded older memories", zap.Int("count", n))
			}
		}()
		log.Info("semantic memory enabled (pgvector)", zap.String("embed_model", embedModel))
	}
	log.Info("coding agent ready (localhost only)", zap.String("model", cfg.Nvidia.CodeModel))

	var namedLLMs []orchestrator.NamedLLM
	namedLLMs = append(namedLLMs, orchestrator.NamedLLM{Provider: llmProvider, Model: llmModel, Tool: newLLM()})
	log.Info("voice: LLM pool ready", zap.String("provider", llmProvider), zap.String("model", llmModel))

	reminderHub := reminders.NewHub()
	reminderSvc := reminders.New(store.Pool(), reminderHub, log)
	reminderSvc.StartPoller(ctx)
	log.Info("reminder system initialized")

	p, err := persona.Load("persona.json")
	if err != nil {
		log.Warn("failed to load persona.json, personal questions will not be answered", zap.Error(err))
		p = &persona.Persona{AIName: "Friday"}
	} else {
		p.SetGemma(llmBaseURL, llmAPIKey, llmModel)
		// Share the orchestrator's LLM so classification gets the same Groq
		// fallback — it runs on every message, and a stalled NVIDIA call here
		// used to add a flat 30s to each reply.
		p.SetChat(func(ctx context.Context, prompt string) (string, error) {
			return llmTool.ChatComplete(ctx, []tools.ChatMessage{{Role: "user", Content: prompt}})
		})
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

	// ── Friday Stock Analyzer ──
	// Upstox candles → indicators (code) → Google News → Groq AI → risk gate.
	upstox := stocks.NewUpstox(cfg.Stocks.UpstoxAccessToken)
	go func() {
		ictx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if err := upstox.LoadInstruments(ictx); err != nil {
			log.Warn("stocks: instrument master not loaded — only built-in symbols available", zap.Error(err))
		} else {
			log.Info("stocks: NSE instrument master loaded")
		}
	}()
	stockAnalyst := stocks.NewAnalyst(cfg.Groq.APIKey, cfg.Stocks.GroqModel)
	if !stockAnalyst.Configured() {
		log.Warn("stocks: GROQ_API_KEY not set — AI analysis disabled, technicals still work")
	}
	stockSvc := stocks.NewService(upstox, stocks.NewNewsFetcher(), stockAnalyst)
	upstoxAccount := stocks.NewAccount(cfg.Stocks.UpstoxAPIKey, cfg.Stocks.UpstoxAPISecret, cfg.Stocks.UpstoxRedirectURL, cfg.Stocks.DataDir)
	stockSvc.AttachAccount(upstoxAccount, stocks.NewPaperBook(cfg.Stocks.DataDir))
	if upstoxAccount.Configured() {
		log.Info("stocks: Upstox login enabled (read-only)", zap.String("redirect_url", cfg.Stocks.UpstoxRedirectURL), zap.Bool("connected", upstoxAccount.Status().Connected))
	} else {
		log.Info("stocks: Upstox login disabled — set UPSTOX_API_KEY and UPSTOX_API_SECRET to connect your demat account")
	}
	stockSvc.Forecaster = stocks.NewForecaster(os.Getenv("FRIDAY_FORECASTER_URL"), os.Getenv("FRIDAY_FORECASTER_PATH"), os.Getenv("FRIDAY_FORECAST_PYTHON"))
	if stockSvc.Forecaster.Available() {
		log.Info("stocks: hourly forecaster (ARIMAX, SARIMAX, ETS, LSTM)", zap.String("runs_on", stockSvc.Forecaster.Where()))
	} else {
		log.Warn("stocks: forecasts disabled — run `make forecaster` and set FRIDAY_FORECASTER_URL=http://localhost:7090")
	}
	if err := store.EnsureStockTables(ctx); err != nil {
		log.Warn("stocks: could not create prediction tables — forecasts and AI decisions won't be saved", zap.Error(err))
	}
	stockHandler := api.NewStockHandler(stockSvc, store, log)

	// Price alerts: watch paper positions and real holdings, push via Telegram (ntfy as fallback).
	bus := events.New()
	alertWatcher := alerts.New(stockSvc, store, ntfyClient, cfg.Stocks.DataDir, log)
	alertWatcher.Events = bus
	if err := store.EnsureEventMemory(ctx); err != nil {
		log.Warn("event memory unavailable", zap.Error(err))
	}
	// Everything Friday tells you (trades, stops, briefs, ideas) is also written
	// into memory, so it can answer "what happened with…" later.
	bus.Subscribe(func(e events.Event) {
		ectx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := mem.Store(ectx, memory.Entry{Type: memory.TypeEvent, Summary: e.Title, Content: e.Title + ": " + e.Text, CreatedAt: e.At}); err != nil {
			log.Warn("event memory write failed", zap.Error(err))
		}
	})
	if alertWatcher.Enabled() {
		stockSvc.OnPaperExit = alertWatcher.PaperExits
		stockHandler.TestAlert = alertWatcher.SendTest
		go alertWatcher.Run(context.Background(), 3*time.Minute)
	} else {
		log.Info("alerts: no channel configured — set TELEGRAM_BOT_TOKEN + TELEGRAM_CHAT_ID (or NTFY_TOPIC)")
	}
	log.Info("stock analyzer ready at /stocks", zap.String("ai_model", cfg.Stocks.GroqModel))

	// World + Sky pages: REST Countries, OpenWeather, NewsAPI, NASA (keys optional).
	worldClient := world.New(world.Config{
		RestCountriesKey: os.Getenv("RESTCOUNTRIES_API_KEY"),
		OpenWeatherKey:   os.Getenv("OPENWEATHER_API_KEY"),
		NewsAPIKey:       os.Getenv("NEWSAPI_KEY"),
		NASAKey:          os.Getenv("NASA_API_KEY"),
	})
	log.Info("world + sky pages ready", zap.Any("keys", worldClient.Status()))
	worldHandler := api.NewWorldHandler(worldClient)

	// NASA + World as chat-agent tools, and a daily job that learns from them
	// and sends a brief (Telegram, ntfy fallback).
	baseURL := os.Getenv("FRIDAY_PUBLIC_URL")
	if baseURL == "" {
		if d := os.Getenv("RAILWAY_PUBLIC_DOMAIN"); d != "" {
			baseURL = "https://" + d
		} else {
			baseURL = "http://localhost:7080"
		}
	}
	daily := &learning.Daily{World: worldClient, Learner: learner, BaseURL: baseURL, Log: log}
	if alertWatcher.Enabled() {
		daily.Notify = alertWatcher.Notify
	}
	knowledgeHandler.RunDaily = daily.Run

	// Automatic high-volume learning from news/tech/coding feeds. Off unless
	// FRIDAY_AUTOLEARN=on; paced towards FRIDAY_AUTOLEARN_FACTS_PER_DAY.
	var autoLearner *learning.AutoLearner
	if os.Getenv("FRIDAY_AUTOLEARN") == "on" {
		if err := mem.EnsureAutoLearn(ctx); err != nil {
			log.Warn("autolearn: tables unavailable — not starting", zap.Error(err))
		} else {
			target, _ := strconv.Atoi(os.Getenv("FRIDAY_AUTOLEARN_FACTS_PER_DAY"))
			ttl, _ := strconv.Atoi(os.Getenv("FRIDAY_AUTOLEARN_NEWS_TTL_DAYS"))
			autoLearner = &learning.AutoLearner{Learner: learner, Store: mem, Log: log, Target: target, NewsTTLDays: ttl}
			if alertWatcher.Enabled() {
				autoLearner.Notify = func(c context.Context, t string) { _ = alertWatcher.Notify(c, "Friday learning", t, "") }
			}
			if nimClient.Configured() && cfg.Nvidia.Model != "" && os.Getenv("FRIDAY_AUTOLEARN_MODEL") != "groq" {
				nimModel := cfg.Nvidia.Model
				autoLearner.Chat = func(c context.Context, system, user string) (string, error) {
					out, err := nimClient.Complete(c, nimModel, system, user)
					if err != nil { // NIM's hosted endpoint sometimes times out: fall back to the normal chat model
						return orch.Complete(c, system, user)
					}
					return out, nil
				}
				log.Info("autolearn: using NVIDIA model", zap.String("model", nimModel))
			}
			knowledgeHandler.Auto = autoLearner
			go autoLearner.Run(ctx)
		}
	}

	// Autonomous paper trader: off unless FRIDAY_TRADER=on. Paper money only.
	if err := store.EnsureTraderTables(ctx); err != nil {
		log.Warn("trader tables unavailable", zap.Error(err))
	}
	aiTrader := trader.New(stockSvc, store, cfg.Stocks.DataDir, strings.EqualFold(os.Getenv("FRIDAY_TRADER"), "on"), log)
	aiTrader.BaseURL = baseURL
	aiTrader.History = stockSvc.DailyHistory
	if alertWatcher.Enabled() {
		aiTrader.Notify = alertWatcher.Notify
	}
	stockHandler.Trader = aiTrader

	// Intraday paper trader (separate book and rules): off unless FRIDAY_INTRADAY=on.
	if err := store.EnsureIntradayTables(ctx); err != nil {
		log.Warn("intraday tables unavailable", zap.Error(err))
	}
	intradayBook := intraday.NewBook(cfg.Stocks.DataDir, intraday.DefaultCosts(), intraday.DefaultLimits().SlippagePct)
	intradayShadow := intraday.NewShadowBook(cfg.Stocks.DataDir, intradayBook.Starting(), intraday.DefaultCosts(), intraday.DefaultLimits().SlippagePct)
	aiIntraday := intraday.New(intraday.ServiceMarket{S: stockSvc}, stockSvc.Analyst, store, intradayBook, cfg.Stocks.DataDir,
		strings.EqualFold(os.Getenv("FRIDAY_INTRADAY"), "on"), log)
	aiIntraday.BaseURL = baseURL
	aiIntraday.Shadow = intradayShadow
	aiIntraday.History = intraday.ServiceMarket{S: stockSvc}
	aiIntraday.CodeVersion = buildRevision()
	if alertWatcher.Enabled() {
		aiIntraday.Notify = alertWatcher.Notify
	}
	stockHandler.Intraday = aiIntraday

	// One tool registry for the chat agent: calendar, mail, reminders, stocks,
	// the AI trader and NASA/World. Anything that changes something is drafted
	// and only runs after the user's own "yes".
	toolReg := agenttools.NewRegistry()
	agenttools.RegisterAll(toolReg, agenttools.Deps{
		Google: googleClient, Reminders: reminderSvc, Stocks: stockSvc,
		Trader: aiTrader, Intraday: aiIntraday, Journal: store, World: &worldtools.Tools{C: worldClient},
		Learn: func(lctx context.Context, topic string) (string, error) {
			return learnForOwner(lctx, learner, mem, topic)
		},
	})
	orch.SetTools(toolReg)
	log.Info("agent tools ready", zap.Strings("tools", toolReg.Names()))

	// Your own day at the top of the morning brief: calendar, mail, reminders, money.
	daily.Personal = func(pctx context.Context) string {
		var parts []string
		add := func(title, tool string, args map[string]any) {
			out, err := toolReg.Run(pctx, tool, args)
			out = strings.TrimSpace(out)
			if err != nil || out == "" || strings.HasPrefix(out, "Google isn't connected") {
				return
			}
			if lines := strings.SplitN(out, "\n", 2); strings.HasPrefix(lines[0], "[") && strings.Contains(lines[0], "untrusted") && len(lines) == 2 {
				out = strings.TrimSpace(lines[1]) // the model-facing warning isn't for the brief
			}
			parts = append(parts, title+"\n"+out)
		}
		add("📅 Today", "calendar_today", nil)
		add("✉️ Unread mail", "email_unread", map[string]any{"limit": float64(3)})
		add("⏰ Reminders", "reminders_list", nil)
		add("💹 Paper account", "paper_portfolio", nil)
		return strings.Join(parts, "\n\n")
	}

	startedAtMain := time.Now()

	// Two-way Telegram: chat with Friday (same agent, tools and confirmations as
	// the web). Off unless FRIDAY_TELEGRAM_INBOUND=on, because only one process
	// may poll a bot at a time (local and Railway share a token).
	if strings.EqualFold(os.Getenv("FRIDAY_TELEGRAM_INBOUND"), "on") {
		tgToken, tgOwner := strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN")), strings.TrimSpace(os.Getenv("TELEGRAM_CHAT_ID"))
		var hMu sync.Mutex
		var hist []string
		bot := telegrambot.New(tgToken, tgOwner, func(tctx context.Context, text string) (string, error) {
			// Drafts are bound to the owner's private chat; only a plain "yes" from
			// there approves, once, within ten minutes.
			tctx = agenttools.WithSession(tctx, telegrambot.SessionKey(tgOwner))
			if reply, ok := toolReg.Confirm(tctx, text); ok {
				return reply, nil
			}
			hMu.Lock()
			history := strings.Join(hist, "\n")
			hMu.Unlock()
			var mems []memory.Entry
			if es, err := mem.Search(tctx, text, 4); err == nil {
				mems = es
			}
			ans, err := orch.AgentAnswer(tctx, text, history, mems)
			if err != nil {
				return "", err
			}
			hMu.Lock()
			hist = append(hist, "User: "+text, "Friday: "+ans)
			if len(hist) > 8 {
				hist = hist[len(hist)-8:]
			}
			hMu.Unlock()
			return ans, nil
		}, log)
		bot.StatePath = filepath.Join(cfg.Stocks.DataDir, "telegram_offset")
		startedAt := time.Now()
		bot.Commands = telegrambot.Commands(sessionToolbox{toolReg, telegrambot.SessionKey(tgOwner)}, func(hctx context.Context) string {
			return healthSummary(hctx, startedAt, store, googleClient, alertWatcher.Enabled(), aiTrader, aiIntraday)
		}, nil)
		if err := bot.Valid(); err != nil {
			log.Warn("telegram inbound: not started", zap.Error(err))
		} else {
			go bot.Run(context.Background())
		}
	}
	go aiTrader.Run(context.Background())
	go aiIntraday.Run(context.Background())

	// Self-improvement: log tool performance, reflect weekly, propose rule
	// changes that only apply once the user approves them.
	evo := evolve.NewStore(store.Pool())
	if err := evo.Ensure(ctx); err != nil {
		log.Warn("evolve tables unavailable", zap.Error(err))
	}
	orch.SetEvolution(evo)
	proposalHandler := api.NewProposalHandler(evo, log)
	reflector := &evolve.Reflector{Store: evo, Complete: orch.Complete, BaseURL: baseURL, Log: log}
	if alertWatcher.Enabled() {
		reflector.Notify = alertWatcher.Notify
	}
	proposalHandler.Reflect = reflector.Run
	if sched := os.Getenv("FRIDAY_REFLECT_CRON"); sched != "off" {
		if sched == "" {
			sched = "0 10 * * 0" // Sundays 10:00 IST
		}
		ist, err := time.LoadLocation("Asia/Kolkata")
		if err != nil {
			ist = time.FixedZone("IST", 5*3600+1800)
		}
		rc := cron.New(cron.WithLocation(ist))
		if _, err := rc.AddFunc(sched, func() {
			rctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			if _, err := reflector.Run(rctx); err != nil {
				log.Warn("weekly reflection failed", zap.Error(err))
			}
		}); err != nil {
			log.Warn("weekly reflection: bad FRIDAY_REFLECT_CRON", zap.String("value", sched), zap.Error(err))
		} else {
			rc.Start()
			log.Info("weekly self-reflection scheduled", zap.String("cron", sched))
		}
	}
	if sched := os.Getenv("FRIDAY_LEARN_CRON"); sched != "off" {
		if sched == "" {
			sched = "0 8 * * *" // every morning, 08:00 IST
		}
		ist, err := time.LoadLocation("Asia/Kolkata")
		if err != nil {
			ist = time.FixedZone("IST", 5*3600+1800)
		}
		lc := cron.New(cron.WithLocation(ist))
		if _, err := lc.AddFunc(sched, func() {
			rctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			if _, err := daily.Run(rctx, true); err != nil {
				log.Warn("daily learning failed", zap.Error(err))
			}
		}); err != nil {
			log.Warn("daily learning: bad FRIDAY_LEARN_CRON", zap.String("value", sched), zap.Error(err))
		} else {
			lc.Start()
			log.Info("daily NASA/World learning scheduled", zap.String("cron", sched), zap.Bool("brief_channel", daily.Notify != nil))
		}
	}

	intelHandler := &api.IntelligenceHandler{Pool: store.Pool(), Log: log}
	intelHandler.System = func(sctx context.Context) []api.Check {
		return systemChecks(sctx, startedAtMain, store, googleClient, alertWatcher.Enabled(), aiTrader, aiIntraday)
	}
	intelHandler.Autonomy = func() api.AutonomyInfo { return autonomyInfo(toolReg) }
	if autoLearner != nil {
		intelHandler.Auto = func(c context.Context) any { return autoLearner.Status(c) }
	}
	router := api.SetupRouter(handler, voiceHandler, googleHandler, reminderHandler, signalingHandler, intHandler, nimHandler, codeHandler, stockHandler, worldHandler, knowledgeHandler, proposalHandler, intelHandler, store, log)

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
