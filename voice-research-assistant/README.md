# Voice Research Assistant

A trust-first voice-driven research assistant that searches the web, fetches content, and creates notes with explicit user approval. Powered by **local LLM (Ollama)** for privacy and cost savings.

## Features

- **Voice-to-Research**: Takes user queries (text from voice), searches web sources, and produces summaries with citations
- **Local LLM**: Uses Ollama with Mistral 7B - no API keys required, fully private
- **Fallback Search**: Google Custom Search with DuckDuckGo fallback
- **Explicit Approval Workflow**: All notes require explicit user approval before saving
- **Training Data Collection**: Automatically collects data for fine-tuning your own model
- **Audit Logging**: Every action is logged for full auditability
- **SSRF Protection**: Validates URLs and prevents fetching from private IPs
- **Content Sanitization**: Strips JavaScript and unsafe HTML from fetched pages

## Architecture

### Components

1. **API Gateway** - HTTP endpoints for research, notes, and approvals
2. **Orchestrator** - Validates policies and coordinates LLM + tools
3. **Tools**:
   - Search Tool (Google Custom Search + DuckDuckGo fallback)
   - Fetch Tool (HTTP client with SSRF protection and sanitization)
   - LLM Tool (Ollama with Mistral 7B)
4. **Storage** - PostgreSQL with pgvector for embeddings

### Trust Rules (Hard Constraints)

- **Default Deny**: No irreversible actions without explicit approval
- **Untrusted Web Content**: All fetched content is sanitized
- **Citations Required**: Summaries include source URLs
- **Append-Only Memory**: Notes create new versions, never overwrite
- **Full Audit Trail**: Every action is logged with timestamps
- **Bounded Browsing**: Configurable limits on fetch count and size

## Tech Stack

- **Language**: Go 1.22+
- **Framework**: Chi (HTTP router)
- **Database**: PostgreSQL 15+ with pgvector extension
- **LLM**: Ollama (local) with Mistral 7B
- **Search**: Google Custom Search API + DuckDuckGo fallback
- **Migrations**: goose
- **Logging**: zap
- **Scheduling**: robfig/cron

## Quick Start

### Prerequisites

- Docker and Docker Compose
- [Ollama](https://ollama.ai/download) installed locally
- Go 1.22+ (for local development)
- Google Custom Search API key (free: 100 queries/day)

### Step 1: Install Ollama and Pull Model

```bash
# Install Ollama (macOS)
brew install ollama

# Or Linux
curl https://ollama.ai/install.sh | sh

# Pull Mistral 7B model
ollama pull mistral:7b

# Verify it's running
ollama list
```

### Step 2: Get Google Custom Search API (Free)

1. Go to [Google Cloud Console](https://console.cloud.google.com/)
2. Create a new project or select existing
3. Enable "Custom Search API"
4. Create credentials (API Key)
5. Go to [Programmable Search Engine](https://programmablesearchengine.google.com/)
6. Create a search engine and enable "Search the entire web"
7. Copy the Search Engine ID

### Step 3: Configure Environment

```bash
cd voice-research-assistant
cp .env.example .env
```

Edit `.env`:
```bash
# LLM - Ollama (local, free)
LLM_PROVIDER=ollama
OLLAMA_BASE_URL=http://localhost:11434
LLM_MODEL=mistral:7b
LLM_ENABLE_LOGGING=true

# Search - Google (free: 100/day) + DuckDuckGo fallback
GOOGLE_API_KEY=your-google-api-key
GOOGLE_SEARCH_ID=your-search-engine-id

# Database
DATABASE_URL=postgres://postgres:postgres@localhost:5432/voice_research?sslmode=disable
```

### Step 4: Start Services

```bash
# Start PostgreSQL and app with Docker
make docker-up

# Or run locally
docker run -d --name postgres -e POSTGRES_PASSWORD=postgres -e POSTGRES_DB=voice_research -p 5432:5432 pgvector/pgvector:pg15
make migrate-up
make run
```

### Step 5: Test

```bash
curl -X POST http://localhost:8080/v1/research \
  -H "Content-Type: application/json" \
  -d '{"query": "What are AI agents?", "max_sources": 3}'
```

## API Endpoints

### Research

**POST** `/v1/research`

Search the web and get a summary with citations.

```json
{
  "query": "Summarize today's AI agent news",
  "max_sources": 5
}
```

Response:
```json
{
  "summary": "...",
  "citations": [
    {"url": "https://...", "title": "..."}
  ],
  "draft_note": {
    "title": "...",
    "content": "...",
    "sources": [...]
  }
}
```

### Create Draft Note

**POST** `/v1/notes/drafts`

Create a draft note (requires approval before saving).

```json
{
  "title": "My Research Note",
  "content": "Note content here...",
  "citations": [
    {"url": "https://...", "title": "..."}
  ],
  "created_by": "user_name"
}
```

### Approve Draft

**POST** `/v1/notes/drafts/{draft_id}/approve`

Approve a draft note and save it permanently.

```json
{
  "approved_by": "user_name"
}
```

### List Notes

**GET** `/v1/notes?search=ai&limit=20&offset=0`

Search and list saved notes.

### Get Note

**GET** `/v1/notes/{note_id}`

Retrieve a specific note with sources.

### Training Data

**GET** `/v1/training-data?limit=100`

View collected training data for fine-tuning.

**GET** `/v1/training-data/stats`

Get training data statistics.

**POST** `/v1/training-data/{id}/rate`

Rate training data quality (1-5 stars).

### Audit Logs

**GET** `/v1/audit?limit=50&offset=0`

View audit logs of all actions.

## Configuration

All configuration is via environment variables (see `.env.example`):

| Variable | Description | Default |
|----------|-------------|---------|
| `SERVER_PORT` | HTTP server port | 8080 |
| `DATABASE_URL` | PostgreSQL connection string | Required |
| `LLM_PROVIDER` | LLM provider (ollama) | ollama |
| `OLLAMA_BASE_URL` | Ollama server URL | http://localhost:11434 |
| `LLM_MODEL` | Ollama model name | mistral:7b |
| `LLM_ENABLE_LOGGING` | Collect training data | true |
| `GOOGLE_API_KEY` | Google Custom Search API key | Optional |
| `GOOGLE_SEARCH_ID` | Google Search Engine ID | Optional |
| `MAX_FETCH_SIZE_MB` | Max page size to fetch | 2 |
| `MAX_FETCH_COUNT` | Max pages to fetch per request | 5 |
| `HTTP_TIMEOUT_SECONDS` | HTTP request timeout | 30 |
| `DIGEST_CRON_SCHEDULE` | Cron schedule for digest | 0 9 * * * |
| `ALLOWED_DOMAINS` | Domain allowlist (empty = all) | - |
| `LOG_LEVEL` | Log level | info |

## Search Providers

The system uses a fallback chain for search:

1. **Google Custom Search** (if configured) - 100 free queries/day
2. **DuckDuckGo** - Unlimited, no API key needed
3. **SearXNG** - Self-hosted option

If Google returns no results or isn't configured, it automatically falls back to DuckDuckGo.

## Training Data Collection

Every LLM interaction is automatically logged when `LLM_ENABLE_LOGGING=true`. This creates a dataset for fine-tuning your own model.

Each research query creates 3 training records:
1. **Search query generation** - User query → Optimized search query
2. **Summarization** - Web content → Summary with citations
3. **Draft proposal** - Summary → Structured note with title

### Viewing Training Data

```bash
# Get statistics
curl http://localhost:8080/v1/training-data/stats

# View all training data
curl "http://localhost:8080/v1/training-data?limit=100"
```

### Exporting for Fine-Tuning

```bash
go run cmd/export-training-data/main.go \
  --format alpaca \
  --output ./training-data
```

See [FINE_TUNING_GUIDE.md](FINE_TUNING_GUIDE.md) for detailed instructions.

## Security Features

### SSRF Protection

The fetch tool validates URLs and prevents access to:
- Private IP addresses (10.x.x.x, 192.168.x.x, 127.x.x.x, etc.)
- Link-local addresses
- Loopback addresses

### Content Sanitization

All fetched HTML is:
- Stripped of `<script>`, `<style>`, `<iframe>` tags
- Converted to plain text
- Limited to 50KB per page

### Size Limits

- Max fetch size: Configurable (default 2MB)
- Max fetch count: Configurable (default 5 pages)
- HTTP timeouts: Configurable (default 30s)

## Development

### Project Structure

```
voice-research-assistant/
├── cmd/
│   ├── server/               # Main application entry point
│   └── export-training-data/ # Training data export tool
├── internal/
│   ├── api/                  # HTTP handlers and routes
│   ├── config/               # Configuration management
│   ├── middleware/           # HTTP middleware (audit logging)
│   ├── models/               # Data models
│   ├── orchestrator/         # Business logic orchestration
│   ├── storage/              # Database layer
│   └── tools/                # Search, Fetch, LLM tools
├── migrations/               # Database migrations
├── finetuning/               # Fine-tuning scripts and configs
├── pkg/
│   └── logger/               # Logging utilities
└── scripts/                  # Utility scripts
```

### Running Tests

```bash
make test
```

### Database Migrations

```bash
# Apply migrations
make migrate-up

# Rollback migrations
make migrate-down
```

## Deployment

### Production with Docker

```bash
# Build and run
docker-compose up -d

# View logs
docker-compose logs -f app
```

### Production Considerations

1. **Run Ollama on GPU server** for faster inference
2. **Use a reverse proxy** (nginx, Caddy) with HTTPS
3. **Set strong DATABASE_URL** with proper authentication
4. **Configure ALLOWED_DOMAINS** to restrict fetch targets
5. **Monitor audit logs** for suspicious activity
6. **Set up backup** for PostgreSQL database

## Troubleshooting

### Ollama Connection Issues

```bash
# Check if Ollama is running
curl http://localhost:11434/api/tags

# Restart Ollama
pkill ollama
ollama serve
```

### Search Not Working

```bash
# Test Google API directly
curl "https://www.googleapis.com/customsearch/v1?key=YOUR_KEY&cx=YOUR_ID&q=test&num=3"

# If Google fails, DuckDuckGo is used automatically
```

### Slow Responses

LLM calls can take 30-120 seconds depending on:
- Model size (mistral:7b vs smaller models)
- Hardware (GPU vs CPU)
- Query complexity

The server has a 180-second write timeout to accommodate this.

## License

MIT

## Support

For issues, questions, or contributions, please open an issue on GitHub.
