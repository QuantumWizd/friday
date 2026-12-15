# Friday — Personal AI System

Three components that work together. All save everything to Aiven PostgreSQL so the data can be used to train a custom model in the future.

## Components

### [coding-agent/](coding-agent/)

Autonomous agent that reads a GitHub issue, plans a fix, writes the code, runs tests, and opens a PR — using MCP servers to interact with GitHub, the filesystem, and the shell.

### [apps/](apps/) — the Friday app (monorepo)

- **[apps/web/](apps/web/)** — the UI: Svelte 5 + Vite (no SvelteKit). Chat, Stocks, Planner and Developer screens.
- **[apps/server/](apps/server/)** — the Go API. It embeds the built UI and serves it, so production is one binary / one container.

```bash
npm install          # once, from the repo root
make dev             # Go server on :7080 + Vite live reload on http://localhost:7173
make build && make run   # production build: UI → apps/server/internal/webui/dist, then the server on :7080
docker build -t friday . # single image (repo root is the build context)
```

**Self-learning** (`internal/learning`): when Friday has to look something up on the web (or you call `POST /v1/knowledge/learn {"topic": "..."}`), it reads the top pages, distils short source-cited facts with the LLM and saves them as `fact` rows in `memory_entries` (browse/dispute/delete them at `GET/DELETE /v1/knowledge`). Later questions are answered from those facts instead of searching again. Every run also writes a `knowledge_distillation` row to `training_data`, so `export-training-data --task knowledge_distillation` gives you a fine-tuning set. Guards: 7-day cooldown per topic, skips topics it already knows, `FRIDAY_LEARN_MAX_PER_DAY` (default 20) new topics a day. Facts are saved automatically; nothing changes Friday's behaviour without your approval.

**Daily brief.** Every morning (08:00 IST, `FRIDAY_LEARN_CRON`, `off` to disable) Friday learns NASA's picture of the day, the closest near-Earth asteroids and a country of the day, saves them as facts (`origin` nasa/world) and sends a short brief to Telegram. Run it on demand with `POST /v1/knowledge/daily?send=0|1`. The chat agent can also call `nasa_apod`, `nasa_asteroids`, `world_country`, `world_weather` and `world_news`.

**Self-improvement (with approval).** Friday logs every agent tool call (`agent_tool_calls`). Each Sunday 10:00 IST (`FRIDAY_REFLECT_CRON`, `off` to disable) it reviews tool stats and answers you rated 1–2 stars and writes *proposals* (`learning_proposals`), then pings you on Telegram. Nothing changes until you approve a proposal on the **Learning** page (`/proposals`); only approved rules are appended to the system prompt, and you can revoke them any time. Run it now with `POST /v1/proposals/reflect`.

**AI paper trader** (`internal/trader`, off unless `FRIDAY_TRADER=on`). Friday screens *every* NSE stock each evening with code only (liquidity + technicals → a 150-name shortlist), then at 09:30 and 13:30 IST has the AI analyst look at the best 8, buys those that pass the risk gate (confidence ≥ 60%, risk/reward ≥ 1.5), and at 15:00 re-reviews open positions. Hard limits it can't override: 5 positions, 3 buys/day, stop after −2% in a day, self-pause at −10% drawdown, kill switch on the Paper tab. Paper money only; **you** set the capital (`POST /v1/stocks/paper/reset`). Every decision — buys, sells, passes and blocks — is journaled in `ai_trader_log` with the full prompt, response, indicators and headlines, mirrored as `trading_decision` rows in `training_data` and labelled with the realised outcome when the position closes (`export-training-data --task trading_decision`). Telegram gets each trade and a Sunday report. Control it with `GET /v1/stocks/trader/status`, `POST /trader/pause|resume`, `POST /trader/run-now?job=screen|scan|review|weekly[&force=1]`. `GET /trader/scoreboard` compares the AI's closed trades with the Nifty ETF and with a backtest of the technical rules alone (fixed 30 large stocks, next-day-open entry, stop-first on ambiguous days, 0.2% costs) — and says plainly when there are too few trades to judge.

**One assistant, not islands** (`internal/agenttools`, `internal/events`, `internal/telegrambot`). Every capability the chat agent can use lives in one tool registry: calendar, Gmail, reminders, stock quotes/analysis, the paper account, the AI trader's decisions, NASA/World, plus web search and memory. So "how's my paper account?", "why did you buy ANGELONE?" or "what's on my calendar?" just work, in web chat, voice and Telegram. Reads are free; anything that changes something (send email, create event, set reminder, pause the trader) is **drafted first** — Friday shows the exact draft and only runs it after your own next message is a plain "yes" (a long message that merely contains "yes" never counts; drafts expire after 10 minutes). Email/web/calendar text is labelled untrusted for the model. Everything Friday tells you (trades, stop hits, briefs, ideas) is also saved to memory as an `event`, so it can explain what happened later. The morning brief now starts with your own day (calendar, unread mail, reminders, paper account). **Two-way Telegram** is off by default: set `FRIDAY_TELEGRAM_INBOUND=on` on **one** process only (Railway) — it long-polls the bot and answers only the chat in `TELEGRAM_CHAT_ID`. Rotate the bot token before enabling it.

**Stock forecasts** (Stocks → a stock → Forecast): one year of hourly NSE prices → ARIMAX, SARIMAX, exponential smoothing and a PyTorch LSTM → hourly predictions for the next 5 trading sessions, with back-test accuracy and an Excel export. The models run in their own Docker service (`apps/server/forecaster`): `make forecaster` builds and starts it on :7090. On Railway, add it as a second service (root directory `apps/server/forecaster`, variable `PORT=7090`) and set `FRIDAY_FORECASTER_URL=http://${{forecaster.RAILWAY_PRIVATE_DOMAIN}}:7090` on the Friday service. Every forecast and AI decision is saved in Postgres (`stock_forecasts`, `stock_analyses`).

The server (formerly `voice-research-assistant/`) is a voice-driven research assistant. Ask a question by speaking or typing, it searches Google (with DuckDuckGo/SearXNG fallback), summarizes the results with a local LLM, and saves everything to the database.

### [friday-planner/](friday-planner/)

Voice-driven project planner. Records a planning conversation, then generates a formatted Business Requirements Document (Word) from the transcript.

## Shared Infrastructure

- **Database**: Aiven PostgreSQL (cloud) — all agent actions, LLM interactions, and voice turns are saved here
- **Local LLM**: Gemma 4B, run locally via LM Studio (`http://localhost:1234/v1`) — coding-agent and the Friday server (apps/server) both default to it
- **LLM Chain**: Claude → OpenAI → local Gemma (falls back in order if one fails or has no credits)

**Local vs production data.** `docker compose up` runs its own Postgres (`friday-localdb`, port 5433) and points the local app at it, so local testing never touches the shared Aiven database used by Railway. First time: `make local-db-migrate` (from `apps/server`). Local paper books live in `apps/server/data`.

**Intraday paper trader** (`internal/intraday`, off unless `FRIDAY_INTRADAY=on`). A second trader, separate from the swing trader above, with its own paper book (`intraday_book.json`, ₹1,00,000, long and short) and the intraday operating rules in code: trade only 09:30–14:45 IST, everything flat by 15:10, 0.5% risk per trade, 2% daily-loss stop, 3 losses in a row stop, 5 trades/day, 2 open positions, 20% per stock, drawdown pause at 10%, reward:risk ≥ 1.5 and profit ≥ 3× costs after NSE charges and slippage. Each morning it filters a fixed Nifty-100-style list to a 10–20 stock watchlist (liquid, ₹50+, ATR 1–4%); every 5 minutes, on *trending* days only, code looks for opening-range breakouts confirmed by volume, VWAP and the index. The AI model only confirms or vetoes a candidate; code recomputes size and costs and checks every limit before a paper fill, and a missing or malformed AI answer means no trade. Stops, targets, breakeven/trailing stops, a 45-minute time stop and signal invalidation are managed every minute. Every decision, including `NO_TRADE`, is saved in `ai_intraday_log` and as `intraday_decision` training rows labelled with the realised R. Control it with `GET /v1/stocks/intraday/status|scoreboard`, `POST /intraday/pause|resume|kill|reset`, `POST /intraday/run-now?job=premarket|scan|manage|squareoff|summary[&force=1]`. Paper money only: no broker orders are placed, and only you set the capital.
