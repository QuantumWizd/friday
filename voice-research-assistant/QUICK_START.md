# Voice Research Assistant - Quick Start Guide

Get started in 5 minutes with either OpenAI API or local Ollama.

## Prerequisites

- Go 1.22+
- PostgreSQL 15+ (or use Docker)
- OpenAI API key OR Ollama installed

---

## Option 1: Quick Start with OpenAI (Recommended for First Try)

### 1. Clone and Setup

```bash
cd voice-research-assistant

# Copy environment template
cp .env.example .env

# Edit .env and add your OpenAI API key
# Change this line:
LLM_API_KEY=your-api-key-here
# To your actual key:
LLM_API_KEY=sk-proj-...
```

### 2. Start with Docker Compose (Easiest)

```bash
# Start PostgreSQL + Application
make docker-up

# Check logs
docker-compose logs -f app
```

**That's it!** The application is running at http://localhost:8080

### 3. Test It

```bash
# Health check
curl http://localhost:8080/health

# Try a research query
curl -X POST http://localhost:8080/v1/research \
  -H "Content-Type: application/json" \
  -d '{
    "query": "What are the latest developments in AI agents?",
    "max_sources": 3
  }'
```

You'll get back:
- An optimized search query
- Citations from web sources
- A summary with inline citations
- A proposed note draft

---

## Option 2: Quick Start with Ollama (100% Local & Free)

### 1. Install Ollama

```bash
# macOS
brew install ollama

# Linux
curl https://ollama.ai/install.sh | sh

# Windows: Download from https://ollama.ai/download
```

### 2. Pull a Model

```bash
# Recommended: Mistral 7B (best balance)
ollama pull mistral:7b

# Alternative: Llama 3 8B (highest quality)
ollama pull llama3:8b

# Fast option: Phi-3 Mini (smallest)
ollama pull phi3:mini
```

### 3. Configure for Ollama

```bash
cd voice-research-assistant
cp .env.example .env

# Edit .env and set:
LLM_PROVIDER=ollama
LLM_MODEL=mistral:7b
OLLAMA_BASE_URL=http://localhost:11434
```

### 4. Start Application

```bash
# Start PostgreSQL
docker run -d --name postgres -p 5432:5432 \
  -e POSTGRES_PASSWORD=postgres \
  pgvector/pgvector:pg15

# Run migrations
make migrate-up

# Start server
make run
```

### 5. Test It

```bash
curl -X POST http://localhost:8080/v1/research \
  -H "Content-Type: application/json" \
  -d '{
    "query": "What are quantum computers used for?",
    "max_sources": 2
  }'
```

---

## What Happens Next?

### Automatic Training Data Collection

Every query you make is automatically logged to the database for future fine-tuning:

```bash
# Check your training data stats
curl http://localhost:8080/v1/training-data/stats
```

You'll see:
```json
{
  "total_records": 9,
  "by_task_type": {
    "search_query_generation": 3,
    "summarization": 3,
    "draft_proposal": 3
  },
  "by_model": {
    "gpt-4-turbo-preview": 9
  }
}
```

**Each research query creates 3 training examples!**

### View Collected Training Data

```bash
# View all training data
curl http://localhost:8080/v1/training-data?limit=10

# View search query examples only
curl http://localhost:8080/v1/training-data?task_type=search_query_generation
```

### Rate Training Data

Help improve quality by rating examples:

```bash
# Get the ID from the training data list, then:
curl -X POST http://localhost:8080/v1/training-data/{id}/rate \
  -H "Content-Type: application/json" \
  -d '{
    "rating": 5,
    "validated_by": "admin"
  }'
```

---

## Common Workflows

### Create a Draft Note

```bash
# 1. Do research
RESPONSE=$(curl -s -X POST http://localhost:8080/v1/research \
  -H "Content-Type: application/json" \
  -d '{"query": "Explain neural networks", "max_sources": 3}')

echo $RESPONSE | jq .

# 2. Create draft from the proposed note
curl -X POST http://localhost:8080/v1/notes/drafts \
  -H "Content-Type: application/json" \
  -d '{
    "title": "Understanding Neural Networks",
    "content": "Neural networks are...",
    "sources": [
      {"url": "https://example.com", "title": "Neural Networks 101"}
    ],
    "created_by": "user"
  }'

# 3. Approve the draft (get draft_id from step 2)
curl -X POST http://localhost:8080/v1/notes/drafts/{draft_id}/approve \
  -H "Content-Type: application/json" \
  -d '{"approved_by": "user"}'
```

### Search Saved Notes

```bash
# List all notes
curl http://localhost:8080/v1/notes

# Search notes
curl "http://localhost:8080/v1/notes?search=neural+networks&limit=10"

# Get specific note
curl http://localhost:8080/v1/notes/{note_id}
```

### View Audit Logs

```bash
curl http://localhost:8080/v1/audit?limit=20
```

---

## Next Steps

### 1. Collect Training Data (Day 1 - Month 3)

Just use the application normally. Every query is logged automatically.

**Target: 500-2,000 examples per task type**

```bash
# Check progress weekly
curl http://localhost:8080/v1/training-data/stats
```

### 2. Export and Fine-Tune (Month 3-6)

Once you have enough data:

```bash
# Export training data
go run cmd/export-training-data/main.go \
  --format alpaca \
  --output ./training-data

# Fine-tune your own model
cd finetuning
./train.sh
```

See [FINE_TUNING_GUIDE.md](FINE_TUNING_GUIDE.md) for details.

### 3. Deploy Custom Model (Month 6+)

```bash
# Deploy fine-tuned model to Ollama
ollama create voice-research:latest -f Modelfile

# Update .env
LLM_MODEL=voice-research:latest

# Restart
make docker-down
make docker-up
```

Now you have a custom model trained on your specific use case!

---

## Troubleshooting

### "Connection refused" to database

```bash
# Check if PostgreSQL is running
docker ps | grep postgres

# Or check local PostgreSQL
pg_isready -h localhost -p 5432
```

### OpenAI API errors

```bash
# Check your API key is valid
curl https://api.openai.com/v1/models \
  -H "Authorization: Bearer $LLM_API_KEY"

# Check your quota
# Visit: https://platform.openai.com/usage
```

### Ollama not responding

```bash
# Check if Ollama is running
curl http://localhost:11434/api/tags

# Restart Ollama
pkill ollama
ollama serve

# Check model is pulled
ollama list
```

### Migrations not applied

```bash
# Check migration status
make migrate-status

# Apply migrations
make migrate-up

# If stuck, rollback and retry
make migrate-down
make migrate-up
```

---

## Configuration Reference

### Minimal .env for OpenAI

```bash
DATABASE_URL=postgres://postgres:postgres@localhost:5432/voice_research?sslmode=disable
LLM_PROVIDER=openai
LLM_API_KEY=sk-your-key-here
LLM_MODEL=gpt-4-turbo-preview
LLM_ENABLE_LOGGING=true
```

### Minimal .env for Ollama

```bash
DATABASE_URL=postgres://postgres:postgres@localhost:5432/voice_research?sslmode=disable
LLM_PROVIDER=ollama
OLLAMA_BASE_URL=http://localhost:11434
LLM_MODEL=mistral:7b
LLM_ENABLE_LOGGING=true
```

---

## Useful Commands

```bash
# Development
make run              # Run locally
make build            # Build binary
make test             # Run tests

# Database
make migrate-up       # Apply migrations
make migrate-down     # Rollback migrations
make migrate-status   # Check migration status

# Docker
make docker-up        # Start with Docker Compose
make docker-down      # Stop Docker Compose
make docker-logs      # View logs

# Training Data
go run cmd/export-training-data/main.go --output ./training-data

# Clean up
make clean            # Remove build artifacts
```

---

## What's Next?

1. **Read the full documentation**
   - [README.md](README.md) - Complete feature overview
   - [API_EXAMPLES.md](API_EXAMPLES.md) - Detailed API examples
   - [LLM_INTEGRATION_GUIDE.md](LLM_INTEGRATION_GUIDE.md) - LLM provider details
   - [FINE_TUNING_GUIDE.md](FINE_TUNING_GUIDE.md) - Fine-tuning your own model

2. **Start collecting data**
   - Use the application for real research
   - Rate and validate examples
   - Aim for 2,000+ examples before fine-tuning

3. **Fine-tune when ready**
   - Export data after 3-6 months
   - Train with Axolotl (see guide)
   - Deploy with Ollama

4. **Iterate and improve**
   - Keep logging enabled
   - Re-train monthly with new data
   - Track quality improvements

---

## Support

- **Issues**: GitHub Issues
- **Documentation**: See README.md and guides in this directory
- **Community**: Join discussions on GitHub

**Happy researching! 🔍🤖**
