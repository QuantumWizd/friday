# Friday — Voice Research Assistant

Ask a question by voice or text. Three AI models answer in parallel. You pick the best answer, correct it if needed, then move to the next question. Everything is saved to PostgreSQL tagged by type (research vs personal) for future model training.

## Open the UI

```
http://localhost:7080/voice
```

Start a session, speak into the mic or type in the text box.

## How It Works

1. **You ask** — press the mic button (records audio), or type in the text box
2. **Groq Whisper** transcribes the audio on the server (free, no Google dependency)
3. **Three LLMs answer in parallel** — Claude, OpenAI, Ollama (Mistral 7B)
4. **First answer is spoken** — browser TTS reads it out completely
5. **You can**:
   - Say / click **"Next Model"** to hear another model's answer
   - Say / click **"Use This"** to lock in the current answer
   - Speak or type a correction — the answer is updated
   - Say / click **"Next Question"** to save to DB and ask the next question
6. **Personal questions** (about Friday's identity, preferences, feelings) are answered by Ollama using `persona.json` — no web search needed

## Personal vs Research Questions

| Type | Example | How answered | DB tag |
|------|---------|--------------|--------|
| Research | "what is god of war" | Google search → 3 LLMs | `question_type = research` |
| Personal | "which color suits you" | Ollama + persona.json | `question_type = personal` |

Ollama classifies which type it is — so any phrasing works, not just exact keywords.

Edit `persona.json` to change Friday's name, personality, owner, and Q&A knowledge.

## How to Build and Run

### Prerequisites

- Docker and Docker Compose
- Ollama running locally with Mistral 7B
- A Groq API key (free at console.groq.com) — used for voice transcription
- Aiven PostgreSQL (or any PostgreSQL) connection string

### Step 1 — Start Ollama

```bash
ollama pull mistral:7b
ollama serve
```

Verify:
```bash
curl http://localhost:11434/api/tags
```

### Step 2 — Configure `.env`

```bash
cd apps/server
cp .env.example .env
```

Fill in the required values in `.env`:

```bash
# Required
DATABASE_URL=postgres://user:pass@host:port/db?sslmode=require
GROQ_API_KEY=gsk_...          # free at console.groq.com — used for voice STT

# Optional but recommended (more LLM answers = richer training data)
ANTHROPIC_API_KEY=sk-ant-...  # Claude answers
LLM_API_KEY=sk-proj-...       # OpenAI answers
LLM_PROVIDER=ollama
LLM_MODEL=mistral:7b
OLLAMA_BASE_URL=http://host.docker.internal:11434

# Google search (100 free queries/day)
GOOGLE_API_KEY=...
GOOGLE_SEARCH_ID=...
```

### Step 3 — Build and Start

```bash
docker compose build
docker compose up -d
```

First run applies all database migrations automatically.

### Step 4 — Open the UI

```
http://localhost:7080/voice
```

Click **New Session** to start.

### Updating After Code Changes

```bash
docker compose build app
docker compose up -d
```

### View Logs

```bash
docker compose logs -f
```

### Stop

```bash
docker compose down
```

### Rebuilding MCP Servers (if you changed them)

The voice assistant doesn't use MCP servers — those are for the coding agent only.

### Updating `persona.json`

Edit [persona.json](persona.json) to change Friday's name, owner, personality, or personal Q&A. Then restart the container:

```bash
docker compose build app && docker compose up -d
```

## Environment Variables (`.env`)

| Variable | What it's for |
|----------|---------------|
| `DATABASE_URL` | Aiven PostgreSQL connection string |
| `GROQ_API_KEY` | Groq Whisper STT — free at console.groq.com |
| `ANTHROPIC_API_KEY` | Claude for research answers |
| `LLM_API_KEY` | OpenAI for research answers |
| `OLLAMA_BASE_URL` | Ollama URL (default: http://host.docker.internal:11434) |
| `LLM_MODEL` | Ollama model (default: mistral:7b) |
| `GOOGLE_API_KEY` | Google Custom Search (100 free queries/day) |
| `GOOGLE_SEARCH_ID` | Google Search Engine ID |
| `NVIDIA_API_KEY` | `nvapi-...` from build.nvidia.com — switches LLM, STT and TTS to NVIDIA and archives every call (see below) |
| `NVIDIA_MODEL` | Chat model (default `nvidia/nemotron-3.5-lightning-30b-a3b`; many listed IDs 404 per-account or are very slow — test first) |
| `NVIDIA_EMBED_MODEL` | Embedding model (default `nvidia/nemotron-3-embed-1b`) |
| `NVIDIA_SPEECH_ENABLED` | `false` keeps STT/TTS on Groq/ElevenLabs (default `true`) |
| `NVIDIA_ASR_FUNCTION_ID` / `NVIDIA_TTS_FUNCTION_ID` | Riva function IDs from the model's build.nvidia.com API tab (defaults: Parakeet streaming ASR, Magpie TTS) |
| `NVIDIA_ASR_OFFLINE` | `true` for offline-only ASR models such as Whisper (default `false`, for streaming Parakeet) |
| `NVIDIA_TTS_VOICE` | e.g. `Magpie-Multilingual.EN-US.Aria` — see `GET /v1/nim/voices` (default: the model's own default) |

## Chat UI, history, memory and the coding agent

Open `http://localhost:7080/` (`/voice` also works). The page is a ChatGPT/Kimi-style dark chat:

- **History sidebar.** Chats are grouped by date. Hover a chat to rename or delete it, press ⌘K for a new chat, and open a specific chat with `/?c=<id>`. Every message is saved as soon as it's answered, in the `chat_messages` table and on `voice_sessions`. When you reopen a chat, its recent turns come back as context, even after a restart.
- **Voice is per click.** 🎤 records your question, transcribes it with Groq Whisper and sends it. **Speak** under any answer reads that answer aloud through ElevenLabs. Nothing is spoken unless you click.
- **Memory (RAG).** Every answered turn becomes a long-term memory. Search combines two methods:
  - vector similarity using pgvector `halfvec(2048)` with NVIDIA `nemotron-3-embed-1b` embeddings;
  - Postgres keyword search, which is also the fallback when the embedding API is slow.
  
  New memories are embedded in the background, and older ones are backfilled when the server starts.
- **Removed:** the Spotify, news, gaming, GitHub, OpenProject and system widgets, the orb, clap-to-wake and WebRTC. Those APIs still exist server-side, and chat intents such as reminders, calendar and email still use them.

**Coding in a folder.** Click **Code** under the input, browse to a project folder and choose **Code in this folder**. The chat gets a 📁 label in the sidebar. Your messages then go to the coding agent (`internal/codeagent`), which works only inside that folder:

- It reads, searches and edits files on its own. Each edit appears in the chat as a diff.
- Every shell command (tests, builds, git, installs) shows an **Approve / Deny** card first, and nothing runs until you approve it.
- Paths can't leave the folder, and neither can symlinks inside it.
- The send button turns into ■ while Friday works; click it to stop. Start a new chat to leave the folder.
- Coding chats are saved like any other chat. Reopening one after a restart resumes it with the earlier messages as context.

The model is `CODE_AGENT_MODEL` (default `nvidia/nemotron-3.5-lightning-30b-a3b`, which needs native tool calling). The agent falls back to Groq's `GROQ_LLM_MODEL` when NVIDIA stalls. Every run is archived to `nim_calls` as training data.

The folder and command endpoints (`/v1/code/*`) only work from the machine Friday runs on, at `http://localhost:7080`. The server has no login, so phones and other devices on the network get a 403.

**When NVIDIA stalls.** If NVIDIA's free tier doesn't answer within `LLM_FALLBACK_AFTER_SECONDS` (default 10s; 3× that for coding steps), Friday retries on Groq (`GROQ_LLM_MODEL`, default `openai/gpt-oss-120b`). It then stays on Groq for 5 minutes instead of paying the wait on every call.

## NVIDIA NIM (build.nvidia.com)

Set `NVIDIA_API_KEY` and run `make migrate-up` (it adds the `nim_calls` table). After that:

- **LLM**: every answer comes from `NVIDIA_MODEL` (with thinking off unless `NVIDIA_THINKING=true`) over the OpenAI-compatible API at `integrate.api.nvidia.com`.
- **STT**: NVIDIA Riva (gRPC) handles WAV/OGG audio (the WebRTC path). Browser webm uploads (`/turn`) still go to Groq, because Riva can't decode webm. Groq is also the fallback if Riva fails.
- **TTS**: NVIDIA Magpie is used after Kokoro and before ElevenLabs. It returns WAV.
- **Any other model** (biology/drug discovery, embeddings, rerankers, image models) is available through `/v1/nim/*` (see API Endpoints).
- **Everything is saved.** The full request and response of every NVIDIA call goes into `nim_calls`, including failures and ASR/TTS audio. Export it with `GET /v1/nim/export`. The default output is chat JSONL in `{"messages": [...]}` format, ready for axolotl/TRL/Unsloth. Use `format=raw&kind=biology` to export other kinds verbatim.

The free tier is limited to about 40 requests per minute, and 429 responses are retried automatically. NVIDIA's API catalog terms allow development, testing, research and evaluation only; production use needs NVIDIA AI Enterprise. Before fine-tuning on a model's outputs, check that model's license. Some licenses restrict using outputs to train other models, and others require attribution.

## Database Tables

| Table | What's stored |
|-------|---------------|
| `voice_sessions` | Each session (created, status) |
| `voice_turns` | Each Q&A — question, all 3 model responses, corrections, final answer, selected provider, question_type |
| `nim_calls` | Every NVIDIA NIM request/response verbatim (chat, embeddings, biology, ASR/TTS audio) — raw training data |

## Project Structure

```
apps/server/
├── cmd/server/             — Entry point
├── internal/
│   ├── api/                — HTTP handlers + voice_handlers.go + routes.go
│   ├── webui/              — embeds the built Svelte UI (../web → internal/webui/dist) and serves it
│   ├── config/             — Env config loader
│   ├── models/             — VoiceSession, VoiceTurn, ModelResponse structs
│   ├── nim/                — NVIDIA NIM client (REST + Riva gRPC) and the nim_calls archive
│   ├── orchestrator/       — ResearchMulti (parallel LLM calls), ApplyCorrection
│   ├── persona/            — persona.json loader + Ollama-based classifier
│   ├── storage/            — PostgreSQL (pgxpool) — all DB reads/writes
│   ├── tools/              — Claude, OpenAI, Ollama LLM clients; search; fetch
│   └── voice/              — STT (Groq Whisper), TTS (OpenAI)
├── migrations/             — SQL migrations (goose)
├── persona.json            — Friday's identity and personal Q&A knowledge
├── Dockerfile
└── docker-compose.yml
```

## API Endpoints

| Method | Path | What it does |
|--------|------|--------------|
| POST | `/v1/voice/sessions` | Create a new session |
| GET | `/v1/voice/sessions/{id}` | Get session + all saved turns |
| POST | `/v1/voice/sessions/{id}/turn` | Audio upload → Groq transcribes → research |
| POST | `/v1/voice/sessions/{id}/text-turn` | Text input → research |
| POST | `/v1/voice/sessions/{id}/command` | Quick actions: next model, use this, next question |
| GET | `/voice` | The browser UI |
| GET | `/v1/nim/models` | List NVIDIA chat/LLM model IDs |
| POST | `/v1/nim/chat` | OpenAI chat body → any NVIDIA LLM (`model` defaults to `NVIDIA_MODEL`) |
| POST | `/v1/nim/embeddings` | `{"input": [...]}` → vectors |
| POST | `/v1/nim/biology/{org}/{model}/...` | Drug discovery models, e.g. `nvidia/molmim/generate`, `mit/diffdock`, `nvidia/esmfold` |
| POST | `/v1/nim/invoke` | `{"endpoint": "...", "payload": {...}}` → any NIM endpoint (path or `https://*.nvidia.com` URL) |
| POST | `/v1/nim/tts` | `{"text": "..."}` → WAV via NVIDIA Riva |
| GET | `/v1/nim/voices` | Voices available on the configured TTS model |
| GET | `/v1/nim/stats` | How many calls have been archived, by kind and model |
| GET | `/v1/nim/export?format=chat\|raw&kind=&since=YYYY-MM-DD` | Download archived calls as JSONL |
