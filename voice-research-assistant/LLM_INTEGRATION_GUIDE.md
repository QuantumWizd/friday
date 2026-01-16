# LLM Integration Guide

Guide to integrating and using different LLM providers with the Voice Research Assistant.

## Table of Contents

1. [Quick Start](#quick-start)
2. [OpenAI Integration](#openai-integration)
3. [Ollama Integration (Local LLM)](#ollama-integration)
4. [Training Data Collection](#training-data-collection)
5. [Switching Between Providers](#switching-between-providers)
6. [API Reference](#api-reference)

---

## Quick Start

### Option 1: OpenAI (Cloud API - Easiest)

```bash
# 1. Get an API key from https://platform.openai.com/api-keys

# 2. Configure .env
cat > .env <<EOF
LLM_PROVIDER=openai
LLM_API_KEY=sk-your-api-key-here
LLM_MODEL=gpt-4-turbo-preview
LLM_ENABLE_LOGGING=true
DATABASE_URL=postgres://postgres:postgres@localhost:5432/voice_research?sslmode=disable
EOF

# 3. Run migrations
make migrate-up

# 4. Start the server
make run

# 5. Test
curl -X POST http://localhost:8080/v1/research \
  -H "Content-Type: application/json" \
  -d '{"query": "What are AI agents?", "max_sources": 3}'
```

### Option 2: Ollama (Local - Free)

```bash
# 1. Install Ollama: https://ollama.ai/download

# 2. Pull a model
ollama pull mistral:7b

# 3. Configure .env
cat > .env <<EOF
LLM_PROVIDER=ollama
OLLAMA_BASE_URL=http://localhost:11434
LLM_MODEL=mistral:7b
LLM_ENABLE_LOGGING=true
DATABASE_URL=postgres://postgres:postgres@localhost:5432/voice_research?sslmode=disable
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

## OpenAI Integration

### Setup

1. **Get API Key**
   - Go to https://platform.openai.com/api-keys
   - Create a new API key
   - Copy and save it securely

2. **Configure Application**

   ```bash
   # .env file
   LLM_PROVIDER=openai
   LLM_API_KEY=sk-proj-...your-key-here
   LLM_MODEL=gpt-4-turbo-preview
   LLM_ENABLE_LOGGING=true
   ```

3. **Install Dependencies**

   ```bash
   go mod tidy
   ```

### Supported Models

| Model | Speed | Quality | Cost (Input/Output per 1M tokens) | Best For |
|-------|-------|---------|----------------------------------|----------|
| `gpt-4-turbo-preview` | Medium | Excellent | $10/$30 | Production (recommended) |
| `gpt-4` | Slow | Excellent | $30/$60 | Highest quality needs |
| `gpt-3.5-turbo` | Fast | Good | $0.50/$1.50 | Development/Testing |
| `gpt-3.5-turbo-16k` | Fast | Good | $3/$4 | Long contexts |

**Recommendation**: Start with `gpt-4-turbo-preview` for best quality/cost balance.

### Configuration Options

```bash
# Required
LLM_PROVIDER=openai
LLM_API_KEY=sk-...

# Optional (with defaults)
LLM_MODEL=gpt-4-turbo-preview
LLM_ENABLE_LOGGING=true  # Log training data
```

### Cost Estimation

**Average tokens per task:**
- Search query generation: ~100 tokens
- Summarization: ~2,000 tokens
- Draft proposal: ~1,500 tokens
- **Total per research query: ~3,600 tokens**

**Monthly costs (GPT-4 Turbo):**

| Queries/Month | Input Cost | Output Cost | Total |
|---------------|------------|-------------|-------|
| 100 | $3.60 | $10.80 | **$14.40** |
| 1,000 | $36 | $108 | **$144** |
| 10,000 | $360 | $1,080 | **$1,440** |

### Features

✅ Automatic retry on rate limits
✅ Training data logging
✅ Context-aware error handling
✅ Proper token management
✅ Temperature optimization per task

### Implementation Details

The OpenAI integration ([internal/tools/openai.go](internal/tools/openai.go)) includes:

- **Search Query Generation**: Temperature 0.3 for consistency
- **Summarization**: Temperature 0.5 for balanced creativity
- **Draft Proposal**: Temperature 0.7 for natural language

All interactions are logged to `training_data` table for fine-tuning.

---

## Ollama Integration

### Setup

1. **Install Ollama**

   ```bash
   # macOS
   brew install ollama

   # Linux
   curl https://ollama.ai/install.sh | sh

   # Windows: Download from https://ollama.ai/download
   ```

2. **Pull a Model**

   ```bash
   # Recommended models for this project
   ollama pull mistral:7b          # Best balance (4.1GB)
   ollama pull llama3:8b           # Highest quality (4.7GB)
   ollama pull phi3:mini           # Fastest, smallest (2.3GB)
   ollama pull gemma:7b            # Alternative (5.0GB)
   ```

3. **Start Ollama Server**

   ```bash
   # Usually starts automatically, or:
   ollama serve
   ```

4. **Configure Application**

   ```bash
   # .env file
   LLM_PROVIDER=ollama
   OLLAMA_BASE_URL=http://localhost:11434
   LLM_MODEL=mistral:7b
   LLM_ENABLE_LOGGING=true
   ```

### Model Comparison

| Model | Size | Speed | Quality | RAM | Best For |
|-------|------|-------|---------|-----|----------|
| **mistral:7b** | 4.1GB | Fast | High | 8GB | Production (recommended) |
| **llama3:8b** | 4.7GB | Medium | Very High | 10GB | Best quality |
| **phi3:mini** | 2.3GB | Very Fast | Medium | 4GB | Development |
| **gemma:7b** | 5.0GB | Fast | High | 8GB | Alternative |

**Recommendation**: Use `mistral:7b` for the best speed/quality balance.

### Hardware Requirements

| Model Size | Min RAM | Recommended RAM | GPU | CPU |
|-----------|---------|-----------------|-----|-----|
| 2-4B params | 4GB | 8GB | Optional | 4 cores |
| 7-8B params | 8GB | 16GB | Recommended | 8 cores |
| 13B params | 16GB | 32GB | Recommended | 8 cores |

**GPU Acceleration:**
- macOS: Uses Metal automatically
- Linux/Windows: NVIDIA GPU with CUDA support
- Speeds up inference 3-10x

### Configuration Options

```bash
# Required
LLM_PROVIDER=ollama
LLM_MODEL=mistral:7b

# Optional
OLLAMA_BASE_URL=http://localhost:11434  # Default
LLM_ENABLE_LOGGING=true                # Log training data
```

### Performance

**Typical response times (on M1 Mac or RTX 3090):**

| Task | Tokens | Time (mistral:7b) | Time (llama3:8b) |
|------|--------|-------------------|------------------|
| Search Query | 50 | 0.5s | 0.7s |
| Summarization | 400 | 3-5s | 4-7s |
| Draft Proposal | 300 | 2-4s | 3-5s |

**Total per research query: 6-9 seconds**

### Running Ollama Remotely

For production deployments:

```bash
# Run Ollama on a separate GPU server
# Server (with GPU):
OLLAMA_HOST=0.0.0.0:11434 ollama serve

# Application server:
OLLAMA_BASE_URL=http://gpu-server:11434
```

### Features

✅ Fully local (no data sent externally)
✅ Free (after model download)
✅ Training data logging
✅ Same interface as OpenAI
✅ GPU acceleration support

### Troubleshooting

**Model not responding:**
```bash
# Check if Ollama is running
curl http://localhost:11434/api/tags

# Restart Ollama
pkill ollama
ollama serve
```

**Slow performance:**
```bash
# Use smaller model
ollama pull phi3:mini

# Or use quantized version
ollama pull mistral:7b-q4_0  # 4-bit quantization
```

**Out of memory:**
```bash
# Use smaller model or quantized version
ollama pull phi3:mini

# Or reduce concurrent requests
# (set lower max connections in app)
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

The migration `migrations/00002_training_data.sql` creates:

```sql
CREATE TABLE training_data (
    id UUID PRIMARY KEY,
    created_at TIMESTAMPTZ,
    task_type VARCHAR(50),  -- 'search_query_generation', 'summarization', 'draft_proposal'
    input TEXT,             -- Input to LLM
    output TEXT,            -- Output from LLM
    context JSONB,          -- Additional context
    model_used VARCHAR(100), -- 'gpt-4-turbo-preview', 'mistral:7b', etc.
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

# Export in ChatML format (for some models)
go run cmd/export-training-data/main.go \
  --format chatml \
  --output ./training-data
```

### Data Formats

**Alpaca Format** (most common):
```json
{
  "instruction": "Convert the following conversational query...",
  "input": "What's new with AI?",
  "output": "AI developments 2026 trends"
}
```

**ChatML Format** (for chat models):
```json
{
  "messages": [
    {"role": "system", "content": "You are a search query optimizer..."},
    {"role": "user", "content": "What's new with AI?"},
    {"role": "assistant", "content": "AI developments 2026 trends"}
  ]
}
```

### Best Practices

1. **Collect before fine-tuning**: Aim for 500+ examples per task (2,000+ recommended)
2. **Review regularly**: Rate and validate at least 20% of collected data
3. **Remove bad examples**: Delete or fix 1-2 star ratings
4. **Track model performance**: Compare different models' outputs
5. **Keep collecting**: Continue logging even after fine-tuning for iteration

---

## Switching Between Providers

### Development → Production Path

**Phase 1: Development (0-3 months)**
```bash
# Use OpenAI for best quality, collect data
LLM_PROVIDER=openai
LLM_API_KEY=sk-...
LLM_MODEL=gpt-4-turbo-preview
LLM_ENABLE_LOGGING=true
```

**Phase 2: Testing (3-6 months)**
```bash
# Test with Ollama while still collecting data
LLM_PROVIDER=ollama
LLM_MODEL=mistral:7b
LLM_ENABLE_LOGGING=true
```

**Phase 3: Fine-Tuning (after 6 months)**
```bash
# Export data
go run cmd/export-training-data/main.go --output ./training-data

# Fine-tune (see FINE_TUNING_GUIDE.md)
cd finetuning
./train.sh

# Deploy fine-tuned model
ollama create voice-research:latest -f Modelfile
```

**Phase 4: Production (custom model)**
```bash
LLM_PROVIDER=ollama
LLM_MODEL=voice-research:latest
LLM_ENABLE_LOGGING=true  # Keep improving!
```

### Live Switching (No Downtime)

```bash
# 1. Update .env file
vim .env  # Change LLM_PROVIDER and related settings

# 2. Restart application
make docker-down
make docker-up

# Or without Docker:
pkill server
make run
```

### A/B Testing

To compare providers:

```bash
# Terminal 1: Run with OpenAI on port 8080
LLM_PROVIDER=openai make run

# Terminal 2: Run with Ollama on port 8081
SERVER_PORT=8081 LLM_PROVIDER=ollama make run

# Compare responses
curl -X POST localhost:8080/v1/research -d '{"query": "test", "max_sources": 2}'
curl -X POST localhost:8081/v1/research -d '{"query": "test", "max_sources": 2}'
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

**Response:**
```json
{
  "records": [
    {
      "id": "123e4567-e89b-12d3-a456-426614174000",
      "created_at": "2026-01-15T10:30:00Z",
      "task_type": "summarization",
      "input": "User Query: AI trends\n\nWeb Content: ...",
      "output": "AI is rapidly evolving...",
      "model_used": "gpt-4-turbo-preview",
      "rating": 5,
      "validated": true,
      "validated_by": "admin"
    }
  ],
  "count": 50,
  "limit": 50,
  "offset": 0
}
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

**Response:**
```json
{
  "success": true,
  "message": "Rating updated successfully"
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
    "gpt-4-turbo-preview": 1500,
    "mistral:7b": 1000
  },
  "date_range": {
    "start": "2026-01-01T00:00:00Z",
    "end": "2026-01-15T12:00:00Z"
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
# Provider Selection
LLM_PROVIDER=openai             # Options: "openai", "ollama", "placeholder"

# OpenAI Settings (when LLM_PROVIDER=openai)
LLM_API_KEY=sk-...              # Your OpenAI API key
LLM_MODEL=gpt-4-turbo-preview   # Model to use

# Ollama Settings (when LLM_PROVIDER=ollama)
OLLAMA_BASE_URL=http://localhost:11434  # Ollama server URL
LLM_MODEL=mistral:7b                    # Model name

# Training Data Collection
LLM_ENABLE_LOGGING=true         # Enable/disable training data logging
```

### Full Example

```bash
# .env file for production with Ollama
SERVER_PORT=8080
SERVER_HOST=0.0.0.0
DATABASE_URL=postgres://user:pass@db:5432/voice_research?sslmode=require

# Security
MAX_FETCH_SIZE_MB=2
MAX_FETCH_COUNT=5
HTTP_TIMEOUT_SECONDS=30
ALLOWED_DOMAINS=

# LLM - Using local Ollama
LLM_PROVIDER=ollama
OLLAMA_BASE_URL=http://localhost:11434
LLM_MODEL=voice-research:latest
LLM_ENABLE_LOGGING=true

# Daily Digest
DIGEST_CRON_SCHEDULE=0 9 * * *
DIGEST_SOURCES=https://news.ycombinator.com/rss

# Logging
LOG_LEVEL=info
```

---

## Next Steps

1. **Choose a provider** - OpenAI for quality, Ollama for local/free
2. **Start collecting data** - Enable logging from day one
3. **Monitor quality** - Review and rate training data
4. **Fine-tune** - After 3-6 months with 2,000+ examples
5. **Deploy custom model** - Switch to your fine-tuned model

For detailed fine-tuning instructions, see [FINE_TUNING_GUIDE.md](FINE_TUNING_GUIDE.md).

---

## Support

- General documentation: [README.md](README.md)
- API examples: [API_EXAMPLES.md](API_EXAMPLES.md)
- Fine-tuning: [FINE_TUNING_GUIDE.md](FINE_TUNING_GUIDE.md)
- Issues: GitHub Issues
