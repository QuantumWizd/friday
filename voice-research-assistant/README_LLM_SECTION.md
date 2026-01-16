# LLM Integration & Fine-Tuning (Add this to README.md)

## 🤖 LLM Integration

The Voice Research Assistant now supports multiple LLM providers with automatic training data collection for fine-tuning your own model.

### Supported Providers

| Provider | Type | Cost | Best For |
|----------|------|------|----------|
| **OpenAI** | Cloud API | Pay-per-use | Best quality, production |
| **Ollama** | Local | Free | Privacy, development |
| **Custom** | Fine-tuned | One-time + hosting | Optimized performance |

### Quick Start

#### Option 1: OpenAI (Recommended for First Try)

```bash
# Get API key from https://platform.openai.com/api-keys
echo "LLM_PROVIDER=openai" >> .env
echo "LLM_API_KEY=sk-your-key-here" >> .env
echo "LLM_MODEL=gpt-4-turbo-preview" >> .env
echo "LLM_ENABLE_LOGGING=true" >> .env

# Start
make docker-up
```

#### Option 2: Ollama (Local & Free)

```bash
# Install Ollama: https://ollama.ai/download
ollama pull mistral:7b

# Configure
echo "LLM_PROVIDER=ollama" >> .env
echo "LLM_MODEL=mistral:7b" >> .env
echo "OLLAMA_BASE_URL=http://localhost:11434" >> .env
echo "LLM_ENABLE_LOGGING=true" >> .env

# Start
make docker-up
```

### 📊 Automatic Training Data Collection

**Every research query automatically logs training data for fine-tuning!**

Each query creates 3 training examples:
1. Search query optimization
2. Content summarization
3. Note structuring

```bash
# View training data stats
curl http://localhost:8080/v1/training-data/stats

# View examples
curl http://localhost:8080/v1/training-data?limit=10

# Rate an example
curl -X POST http://localhost:8080/v1/training-data/{id}/rate \
  -d '{"rating": 5, "validated_by": "admin"}'
```

### 🎓 Fine-Tuning Your Own Model

After collecting 2,000+ training examples (3-6 months of usage):

```bash
# 1. Export training data
go run cmd/export-training-data/main.go \
  --format alpaca \
  --output ./training-data \
  --validated

# 2. Prepare datasets
cd finetuning
python prepare_dataset.py --input-dir ../training-data --merge

# 3. Fine-tune (requires GPU)
./train.sh

# 4. Deploy with Ollama
ollama create voice-research:latest -f Modelfile

# 5. Update config
echo "LLM_MODEL=voice-research:latest" >> .env

# 6. Restart
make docker-down && make docker-up
```

### 📖 Documentation

- **[QUICK_START.md](QUICK_START.md)** - Get running in 5 minutes
- **[LLM_INTEGRATION_GUIDE.md](LLM_INTEGRATION_GUIDE.md)** - Provider setup and API reference
- **[FINE_TUNING_GUIDE.md](FINE_TUNING_GUIDE.md)** - Complete fine-tuning tutorial
- **[IMPLEMENTATION_SUMMARY.md](IMPLEMENTATION_SUMMARY.md)** - Technical implementation details

### 💰 Cost Comparison

**1,000 queries/month:**

| Option | Setup Cost | Monthly Cost | Total Year 1 |
|--------|------------|--------------|--------------|
| OpenAI API | $0 | $144 | $1,728 |
| Fine-tuned + Local | $1,505 (GPU) | $10 | $1,625 |
| **Savings after Year 1** | | | **$103+** |

**10,000 queries/month:** Saves $15,000+/year with fine-tuned model!

### 🔄 Migration Path

```
Phase 1 (Months 0-3)          Phase 2 (Months 3-6)        Phase 3 (Months 6+)
OpenAI for quality        →   Collect & validate data →   Deploy fine-tuned model
$144/month                    Review examples weekly      $10/month + one-time $5 training
```

### API Endpoints

```bash
# Training Data Management
GET  /v1/training-data              # List with filters
POST /v1/training-data/{id}/rate    # Rate and validate
GET  /v1/training-data/stats        # Statistics

# Research (unchanged, now with logging)
POST /v1/research                   # Logs 3 training examples
POST /v1/notes/drafts              # Create draft
POST /v1/notes/drafts/{id}/approve # Approve draft
```

### Environment Variables

```bash
# LLM Configuration
LLM_PROVIDER=openai|ollama|placeholder
LLM_API_KEY=sk-...                      # For OpenAI
LLM_MODEL=gpt-4-turbo-preview           # Model name
OLLAMA_BASE_URL=http://localhost:11434  # For Ollama
LLM_ENABLE_LOGGING=true                 # Collect training data
```

See [LLM_INTEGRATION_GUIDE.md](LLM_INTEGRATION_GUIDE.md) for complete configuration options.
