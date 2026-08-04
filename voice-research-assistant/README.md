# Friday — Voice Research Assistant

Ask a question by voice or text. Three AI models answer in parallel. You pick the best answer, correct it if needed, then move to the next question. Everything is saved to PostgreSQL tagged by type (research vs personal) for future model training.

## Open the UI

```
http://localhost:8080/voice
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
cd voice-research-assistant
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
http://localhost:8080/voice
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

## Database Tables

| Table | What's stored |
|-------|---------------|
| `voice_sessions` | Each session (created, status) |
| `voice_turns` | Each Q&A — question, all 3 model responses, corrections, final answer, selected provider, question_type |

## Project Structure

```
voice-research-assistant/
├── cmd/server/             — Entry point
├── internal/
│   ├── api/                — HTTP handlers + voice_handlers.go + voice.html (embedded)
│   ├── config/             — Env config loader
│   ├── models/             — VoiceSession, VoiceTurn, ModelResponse structs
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
