# LLM Integration Guide

Guide to using Ollama (local LLM) with the Voice Research Assistant.

## Table of Contents

1. [Quick Start](#quick-start)
2. [Ollama Setup](#ollama-setup)
3. [Model Selection](#model-selection)
4. [Training Data Collection](#training-data-collection)
5. [Search Configuration](#search-configuration)
6. [API Reference](#api-reference)

---

## Quick Start

### Prerequisites

- [Ollama](https://ollama.ai/download) installed
- Docker (for PostgreSQL)
- Google Custom Search API key (optional, free: 100 queries/day)

### Setup in 5 Minutes

```bash
# 1. Install Ollama
brew install ollama  # macOS
# or: curl https://ollama.ai/install.sh | sh  # Linux

# 2. Pull Mistral 7B model
ollama pull mistral:7b

# 3. Configure .env
cat > .env <<EOF
LLM_PROVIDER=ollama
OLLAMA_BASE_URL=http://localhost:11434
LLM_MODEL=mistral:7b
LLM_ENABLE_LOGGING=true
DATABASE_URL=postgres://postgres:postgres@localhost:5432/voice_research?sslmode=disable
GOOGLE_API_KEY=your-google-api-key
GOOGLE_SEARCH_ID=your-search-engine-id
EOF

# 4. Run migrations
make migrate-up

# 5. Start the server
make run

# 6. Test
curl -X POST http://localhost:8080/v1/research \
  -H "Content-Type: application/json" \
  -d '{"query": "What are AI agents?", "max_sources": 3}'
```

---

## Ollama Setup

### Installation

**macOS:**
```bash
brew install ollama
```

**Linux:**
```bash
curl https://ollama.ai/install.sh | sh
```

**Windows:**
Download from https://ollama.ai/download

### Start Ollama Server

```bash
# Usually starts automatically, or:
ollama serve
```

### Pull a Model

```bash
# Recommended: Mistral 7B (best balance)
ollama pull mistral:7b

# Alternatives
ollama pull llama3:8b     # Higher quality, slower
ollama pull phi3:mini     # Faster, smaller
ollama pull gemma:7b      # Alternative
```

### Verify Installation

```bash
# Check available models
ollama list

# Test a model
ollama run mistral:7b "Hello, how are you?"

# Check API is running
curl http://localhost:11434/api/tags
```

### Configuration

Edit your `.env` file:

```bash
LLM_PROVIDER=ollama
OLLAMA_BASE_URL=http://localhost:11434
LLM_MODEL=mistral:7b
LLM_ENABLE_LOGGING=true
```

### Docker Configuration

When running the app in Docker, Ollama runs on your host machine. Use `host.docker.internal`:

```bash
OLLAMA_BASE_URL=http://host.docker.internal:11434
```

---

## Model Selection

### Recommended Models

| Model | Size | Speed | Quality | RAM | Best For |
|-------|------|-------|---------|-----|----------|
| **mistral:7b** | 4.1GB | Fast | High | 8GB | Production (recommended) |
| **llama3:8b** | 4.7GB | Medium | Very High | 10GB | Best quality |
| **phi3:mini** | 2.3GB | Very Fast | Medium | 4GB | Development/Testing |
| **gemma:7b** | 5.0GB | Fast | High | 8GB | Alternative |

### Hardware Requirements

| Model Size | Min RAM | Recommended RAM | GPU | CPU |
|-----------|---------|-----------------|-----|-----|
| 2-4B params | 4GB | 8GB | Optional | 4 cores |
| 7-8B params | 8GB | 16GB | Recommended | 8 cores |
| 13B params | 16GB | 32GB | Required | 8 cores |

**GPU Acceleration:**
- macOS: Uses Metal automatically
- Linux/Windows: NVIDIA GPU with CUDA support
- Speeds up inference 3-10x

### Performance Benchmarks

**Typical response times (on M1 Mac or RTX 3090):**

| Task | Tokens | mistral:7b | llama3:8b |
|------|--------|------------|-----------|
| Search Query | 50 | 0.5s | 0.7s |
| Summarization | 400 | 3-5s | 4-7s |
| Draft Proposal | 300 | 2-4s | 3-5s |

**Total per research query: 6-15 seconds** (varies by content length)

### Switching Models

```bash
# Pull new model
ollama pull llama3:8b

# Update .env
LLM_MODEL=llama3:8b

# Restart application
make docker-down && make docker-up
```

---

## Training Data Collection

### Overview

All LLM interactions are automatically logged when `LLM_ENABLE_LOGGING=true`. This creates a dataset for fine-tuning your own model.

### How It Works

```
User Query → LLM Call → Response → Logged to DB
                                      ↓
                              training_data table
```

Each research query creates 3 training records:
1. **Search query generation** - User query → Optimized search query
2. **Summarization** - Web content → Summary with citations
3. **Draft proposal** - Summary → Structured note with title

### Database Schema

```sql
CREATE TABLE training_data (
    id UUID PRIMARY KEY,
    created_at TIMESTAMPTZ,
    task_type VARCHAR(50),  -- 'search_query_generation', 'summarization', 'draft_proposal'
    input TEXT,             -- Input to LLM
    output TEXT,            -- Output from LLM
    context JSONB,          -- Additional context
    model_used VARCHAR(100), -- 'mistral:7b', etc.
    request_id VARCHAR(100), -- Links to audit_logs
    rating INTEGER,         -- 1-5 stars (user feedback)
    validated BOOLEAN,      -- Human reviewed
    validated_at TIMESTAMPTZ,
    validated_by VARCHAR(100),
    metadata JSONB
);
```

### Viewing Training Data

```bash
# Get statistics
curl http://localhost:8080/v1/training-data/stats

# View all training data
curl "http://localhost:8080/v1/training-data?limit=100"

# Filter by task type
curl "http://localhost:8080/v1/training-data?task_type=search_query_generation"

# Get only validated data
curl "http://localhost:8080/v1/training-data?validated=true"
```

### Rating Training Data

Rate examples to improve quality:

```bash
curl -X POST http://localhost:8080/v1/training-data/{id}/rate \
  -H "Content-Type: application/json" \
  -d '{
    "rating": 5,
    "validated_by": "admin"
  }'
```

Rating scale:
- **5 stars**: Perfect output, use for training
- **4 stars**: Good output, minor improvements possible
- **3 stars**: Acceptable, needs review
- **2 stars**: Poor quality, needs correction
- **1 star**: Incorrect, exclude from training

### Exporting Training Data

```bash
# Export all data in Alpaca format
go run cmd/export-training-data/main.go \
  --format alpaca \
  --output ./training-data

# Export only validated data
go run cmd/export-training-data/main.go \
  --format alpaca \
  --output ./training-data \
  --validated

# Export specific task
go run cmd/export-training-data/main.go \
  --task summarization \
  --format alpaca \
  --output ./training-data
```

### Data Formats

**Alpaca Format** (most common):
```json
{
  "instruction": "Convert the following conversational query...",
  "input": "What's new with AI?",
  "output": "AI developments trends"
}
```

**ChatML Format** (for chat models):
```json
{
  "messages": [
    {"role": "system", "content": "You are a search query optimizer..."},
    {"role": "user", "content": "What's new with AI?"},
    {"role": "assistant", "content": "AI developments trends"}
  ]
}
```

### Training Data Targets

| Task Type | Minimum | Recommended | Excellent |
|-----------|---------|-------------|-----------|
| Search Query Generation | 500 | 2,000 | 5,000+ |
| Summarization | 500 | 2,000 | 5,000+ |
| Draft Proposal | 500 | 2,000 | 5,000+ |

---

## Search Configuration

### Google Custom Search (Recommended)

Free tier: 100 queries/day

**Setup:**
1. Go to [Google Cloud Console](https://console.cloud.google.com/)
2. Create a project and enable "Custom Search API"
3. Create an API key
4. Go to [Programmable Search Engine](https://programmablesearchengine.google.com/)
5. Create a search engine, enable "Search the entire web"
6. Copy the Search Engine ID

**Configuration:**
```bash
GOOGLE_API_KEY=your-api-key
GOOGLE_SEARCH_ID=your-search-engine-id
```

### Fallback Search

The system uses a fallback chain:

1. **Google Custom Search** (if configured)
2. **DuckDuckGo** (automatic fallback, no API key)
3. **SearXNG** (self-hosted option)

If Google returns no results or hits rate limits, it automatically falls back to DuckDuckGo.

### Testing Search

```bash
# Test Google API directly
curl "https://www.googleapis.com/customsearch/v1?key=YOUR_KEY&cx=YOUR_ID&q=test&num=3"

# Test through the app
curl -X POST http://localhost:8080/v1/research \
  -H "Content-Type: application/json" \
  -d '{"query": "test query", "max_sources": 3}'
```

---

## API Reference

### Training Data Endpoints

#### GET `/v1/training-data`

Retrieve training data with filters.

**Query Parameters:**
- `task_type` (optional): Filter by task type
  - `search_query_generation`
  - `summarization`
  - `draft_proposal`
- `validated` (optional): Filter by validation status (`true`/`false`)
- `limit` (optional): Number of records to return (default: 100)
- `offset` (optional): Number of records to skip (default: 0)

**Example:**
```bash
curl "http://localhost:8080/v1/training-data?task_type=summarization&validated=true&limit=50"
```

#### POST `/v1/training-data/{id}/rate`

Rate and validate a training data record.

**Request Body:**
```json
{
  "rating": 5,
  "validated_by": "username"
}
```

#### GET `/v1/training-data/stats`

Get training data statistics.

**Response:**
```json
{
  "total_records": 2500,
  "by_task_type": {
    "search_query_generation": 850,
    "summarization": 850,
    "draft_proposal": 800
  },
  "validated_records": 500,
  "rated_records": 500,
  "average_rating": 4.3,
  "by_model": {
    "mistral:7b": 2500
  }
}
```

---

## Environment Variables Reference

### Required

```bash
DATABASE_URL=postgres://...     # PostgreSQL connection string
```

### LLM Configuration

```bash
LLM_PROVIDER=ollama                    # Use Ollama
OLLAMA_BASE_URL=http://localhost:11434 # Ollama server URL
LLM_MODEL=mistral:7b                   # Model name
LLM_ENABLE_LOGGING=true                # Enable training data logging
```

### Search Configuration

```bash
GOOGLE_API_KEY=...      # Google Custom Search API key
GOOGLE_SEARCH_ID=...    # Google Search Engine ID
```

### Full Example

```bash
# .env file
SERVER_PORT=8080
SERVER_HOST=0.0.0.0
DATABASE_URL=postgres://postgres:postgres@localhost:5432/voice_research?sslmode=disable

# Security
MAX_FETCH_SIZE_MB=2
MAX_FETCH_COUNT=5
HTTP_TIMEOUT_SECONDS=30
ALLOWED_DOMAINS=

# LLM - Ollama (local)
LLM_PROVIDER=ollama
OLLAMA_BASE_URL=http://localhost:11434
LLM_MODEL=mistral:7b
LLM_ENABLE_LOGGING=true

# Search - Google + DuckDuckGo fallback
GOOGLE_API_KEY=your-api-key
GOOGLE_SEARCH_ID=your-search-id

# Daily Digest
DIGEST_CRON_SCHEDULE=0 9 * * *
DIGEST_SOURCES=https://news.ycombinator.com/rss

# Logging
LOG_LEVEL=info
```

---

## Troubleshooting

### Ollama Not Responding

```bash
# Check if Ollama is running
curl http://localhost:11434/api/tags

# Restart Ollama
pkill ollama
ollama serve

# Check logs
ollama logs
```

### Slow Performance

```bash
# Use smaller model
ollama pull phi3:mini
# Update LLM_MODEL=phi3:mini

# Or use quantized version
ollama pull mistral:7b-q4_0
```

### Out of Memory

```bash
# Use smaller model
ollama pull phi3:mini

# Or reduce model context
# (adjust in application if needed)
```

### Model Not Found

```bash
# List available models
ollama list

# Pull the model
ollama pull mistral:7b

# Check model name matches .env
cat .env | grep LLM_MODEL
```

---

## Next Steps

1. **Start using the app** - Enable logging from day one
2. **Collect training data** - Aim for 500+ examples per task
3. **Review and rate** - Validate at least 20% of data
4. **Fine-tune** - See [FINE_TUNING_GUIDE.md](FINE_TUNING_GUIDE.md)
5. **Deploy custom model** - Run your fine-tuned model with Ollama

---

## Support

- General documentation: [README.md](README.md)
- Fine-tuning: [FINE_TUNING_GUIDE.md](FINE_TUNING_GUIDE.md)
- Issues: GitHub Issues
