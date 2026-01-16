# Voice Research Assistant

A trust-first voice-driven research assistant that searches the web, fetches content, and creates notes with explicit user approval.

## Features

- **Voice-to-Research**: Takes user queries (text from voice), searches web sources, and produces summaries with citations
- **Explicit Approval Workflow**: All notes require explicit user approval before saving
- **Audit Logging**: Every action is logged for full auditability
- **SSRF Protection**: Validates URLs and prevents fetching from private IPs
- **Content Sanitization**: Strips JavaScript and unsafe HTML from fetched pages
- **Daily Digest**: Optional scheduled job to fetch curated sources and create draft notes
- **Append-Only Storage**: Notes are versioned; no silent edits

## Architecture

### Components

1. **API Gateway** - HTTP endpoints for research, notes, and approvals
2. **Orchestrator** - Validates policies and coordinates LLM + tools
3. **Tools**:
   - Search Tool (placeholder - integrate with DuckDuckGo, SerpAPI, etc.)
   - Fetch Tool (HTTP client with SSRF protection and sanitization)
   - LLM Tool (placeholder - integrate with OpenAI, Anthropic, etc.)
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
- **Migrations**: goose
- **Logging**: zap
- **Scheduling**: robfig/cron
- **Sanitization**: goquery

## Quick Start

### Prerequisites

- Docker and Docker Compose
- Go 1.22+ (for local development)
- PostgreSQL 15+ with pgvector (if running without Docker)

### Using Docker Compose (Recommended)

1. Clone the repository:
```bash
cd voice-research-assistant
```

2. Copy the example environment file:
```bash
cp .env.example .env
```

3. Edit `.env` and set your LLM API key:
```bash
LLM_API_KEY=your-actual-api-key
```

4. Start the services:
```bash
make docker-up
```

5. The API will be available at `http://localhost:8080`

### Local Development

1. Start PostgreSQL with pgvector:
```bash
docker run -d \
  --name voice-research-postgres \
  -e POSTGRES_PASSWORD=postgres \
  -e POSTGRES_DB=voice_research \
  -p 5432:5432 \
  pgvector/pgvector:pg15
```

2. Run migrations:
```bash
export DATABASE_URL="postgres://postgres:postgres@localhost:5432/voice_research?sslmode=disable"
make migrate-up
```

3. Copy and configure `.env`:
```bash
cp .env.example .env
# Edit .env with your settings
```

4. Run the server:
```bash
make run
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

### Audit Logs

**GET** `/v1/audit?limit=50&offset=0`

View audit logs of all actions.

### Daily Digest Job

**POST** `/v1/jobs/daily-digest`

Manually trigger the daily digest job.

```json
{
  "sources": [
    "https://news.ycombinator.com/rss",
    "https://example.com/feed"
  ]
}
```

## Configuration

All configuration is via environment variables (see `.env.example`):

| Variable | Description | Default |
|----------|-------------|---------|
| `SERVER_PORT` | HTTP server port | 8080 |
| `DATABASE_URL` | PostgreSQL connection string | Required |
| `MAX_FETCH_SIZE_MB` | Max page size to fetch | 2 |
| `MAX_FETCH_COUNT` | Max pages to fetch per request | 5 |
| `HTTP_TIMEOUT_SECONDS` | HTTP request timeout | 30 |
| `LLM_PROVIDER` | LLM provider (openai, anthropic) | openai |
| `LLM_API_KEY` | LLM API key | Required for LLM |
| `LLM_MODEL` | LLM model name | gpt-4-turbo-preview |
| `DIGEST_CRON_SCHEDULE` | Cron schedule for digest | 0 9 * * * |
| `DIGEST_SOURCES` | Comma-separated URLs | - |
| `ALLOWED_DOMAINS` | Domain allowlist (empty = all) | - |
| `LOG_LEVEL` | Log level (debug, info, warn, error) | info |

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

### Domain Allowlist

Optionally restrict fetching to specific domains:
```bash
ALLOWED_DOMAINS=wikipedia.org,example.com
```

## Development

### Project Structure

```
voice-research-assistant/
├── cmd/
│   └── server/           # Main application entry point
├── internal/
│   ├── api/              # HTTP handlers and routes
│   ├── config/           # Configuration management
│   ├── middleware/       # HTTP middleware (audit logging)
│   ├── models/           # Data models
│   ├── orchestrator/     # Business logic orchestration
│   ├── storage/          # Database layer
│   └── tools/            # Search, Fetch, LLM tools
├── migrations/           # Database migrations
├── pkg/
│   └── logger/           # Logging utilities
└── scripts/              # Utility scripts
```

### Running Tests

```bash
make test
```

### Database Migrations

Create a new migration:
```bash
goose -dir migrations create my_migration sql
```

Apply migrations:
```bash
make migrate-up
```

Rollback migrations:
```bash
make migrate-down
```

## Extending the System

### Integrating Real Search

Replace `tools.PlaceholderSearch` with a real search implementation:

```go
// internal/tools/duckduckgo.go
type DuckDuckGoSearch struct {
    // ... implementation
}

func (s *DuckDuckGoSearch) Search(ctx context.Context, query string, maxResults int) ([]SearchResult, error) {
    // Call DuckDuckGo API
}
```

### Integrating Real LLM

Replace `tools.PlaceholderLLM` with OpenAI, Anthropic, etc.:

```go
// internal/tools/openai.go
type OpenAILLM struct {
    client *openai.Client
}

func (l *OpenAILLM) GenerateSearchQuery(ctx context.Context, userQuery string) (string, error) {
    // Call OpenAI API
}
```

### Adding Vector Search

Uncomment and implement the pgvector embedding storage for semantic search:

```go
// Generate embeddings after note creation
embedding := generateEmbedding(noteContent)
storeEmbedding(noteVersionID, embedding)

// Search by similarity
results := searchBySimilarity(queryEmbedding)
```

## Deployment

### Production Considerations

1. **Use a reverse proxy** (nginx, Caddy) with HTTPS
2. **Set strong DATABASE_URL** with proper authentication
3. **Configure LLM_API_KEY** securely (use secrets management)
4. **Set ALLOWED_DOMAINS** to restrict fetch targets
5. **Monitor audit logs** for suspicious activity
6. **Enable rate limiting** on endpoints
7. **Set up backup** for PostgreSQL database

### Example Production docker-compose.yml

```yaml
services:
  postgres:
    image: pgvector/pgvector:pg15
    volumes:
      - /data/postgres:/var/lib/postgresql/data
    environment:
      POSTGRES_PASSWORD_FILE: /run/secrets/db_password
    secrets:
      - db_password

  app:
    image: voice-research-assistant:latest
    environment:
      DATABASE_URL: postgres://postgres@postgres/voice_research
      LLM_API_KEY_FILE: /run/secrets/llm_api_key
    secrets:
      - llm_api_key
    restart: always

secrets:
  db_password:
    external: true
  llm_api_key:
    external: true
```

## Troubleshooting

### Database Connection Issues

```bash
# Check if PostgreSQL is running
docker ps | grep postgres

# Test connection
psql "postgres://postgres:postgres@localhost:5432/voice_research" -c "SELECT 1"
```

### Migration Errors

```bash
# Check migration status
goose -dir migrations postgres "$DATABASE_URL" status

# Reset database (WARNING: deletes all data)
goose -dir migrations postgres "$DATABASE_URL" reset
```

### LLM Integration

The placeholder LLM returns mock data. To integrate a real LLM:
1. Install the SDK (e.g., `go get github.com/sashabaranov/go-openai`)
2. Implement `tools.LLMTool` interface
3. Update `cmd/server/main.go` to use real implementation

## License

MIT

## Contributing

1. Follow the trust rules (see prompt.txt)
2. Add tests for new features
3. Update documentation
4. Run `make test` before submitting

## Support

For issues, questions, or contributions, please open an issue on GitHub.
