# Voice Research Assistant - Fine-Tuning Guide

Complete guide to collecting training data, fine-tuning your own LLM, and deploying it for the Voice Research Assistant.

## Table of Contents

1. [Overview](#overview)
2. [Prerequisites](#prerequisites)
3. [Phase 1: Data Collection (3-6 months)](#phase-1-data-collection)
4. [Phase 2: Export and Prepare Data](#phase-2-export-and-prepare-data)
5. [Phase 3: Fine-Tuning](#phase-3-fine-tuning)
6. [Phase 4: Deployment](#phase-4-deployment)
7. [API Integration Options](#api-integration-options)
8. [Monitoring and Iteration](#monitoring-and-iteration)

---

## Overview

This project implements automatic training data collection for fine-tuning your own LLM. Every LLM interaction is logged to the database when `LLM_ENABLE_LOGGING=true`, creating a high-quality dataset over time.

### The Three LLM Tasks

1. **Search Query Generation** - Convert conversational queries to optimized search queries
2. **Summarization** - Summarize web content with citations
3. **Draft Proposal** - Structure notes with titles and formatted content

### Why Fine-Tune?

- **Cost Savings**: $0.001/query vs $0.01-0.05/query for API calls
- **Customization**: Optimized for your specific use case
- **Privacy**: Run locally, no data sent to third parties
- **Speed**: Faster inference with local models
- **Independence**: No API rate limits or outages

---

## Prerequisites

### Hardware Requirements

**Minimum (for QLoRA fine-tuning):**
- GPU: NVIDIA RTX 3090 (24GB VRAM) or better
- RAM: 32GB system memory
- Storage: 100GB free space

**Recommended:**
- GPU: NVIDIA A100 (40GB/80GB) or RTX 4090
- RAM: 64GB system memory
- Storage: 500GB NVMe SSD

**Cloud Options:**
- RunPod: $0.34-0.79/hour (RTX 4090/A100)
- Lambda Labs: $1.10/hour (A100)
- Vast.ai: $0.30-1.00/hour (varies)

### Software Requirements

```bash
# Python 3.10+
python --version

# PyTorch with CUDA support
pip install torch torchvision torchaudio --index-url https://download.pytorch.org/whl/cu121

# Axolotl (fine-tuning framework)
pip install axolotl[deepspeed,flash-attn]

# Hugging Face libraries
pip install transformers datasets accelerate bitsandbytes

# Optional: Weights & Biases for experiment tracking
pip install wandb
```

---

## Phase 1: Data Collection

### Step 1: Configure Data Logging

Edit your `.env` file:

```bash
# Enable training data collection
LLM_ENABLE_LOGGING=true

# Choose your LLM provider
LLM_PROVIDER=openai  # or "ollama" for local
LLM_API_KEY=your-openai-api-key
LLM_MODEL=gpt-4-turbo-preview

# Or use Ollama for local LLM
# LLM_PROVIDER=ollama
# OLLAMA_BASE_URL=http://localhost:11434
# LLM_MODEL=mistral:7b
```

### Step 2: Run the Database Migration

```bash
# Apply the training data migration
make migrate-up

# Verify the tables were created
psql $DATABASE_URL -c "\dt training_data*"
```

You should see:
- `training_data` - Main training data table
- `training_data_feedback` - User feedback table

### Step 3: Start Using the Application

Every time you use the research endpoint, data is automatically logged:

```bash
# Example research query
curl -X POST http://localhost:8080/v1/research \
  -H "Content-Type: application/json" \
  -d '{
    "query": "What are the latest developments in AI agents?",
    "max_sources": 5
  }'
```

This creates 3 training records:
1. Search query generation (user query → optimized query)
2. Summarization (content → summary)
3. Draft proposal (summary → structured note)

### Step 4: Monitor Data Collection

Check your training data stats:

```bash
curl http://localhost:8080/v1/training-data/stats
```

Example response:
```json
{
  "total_records": 1247,
  "by_task_type": {
    "search_query_generation": 415,
    "summarization": 416,
    "draft_proposal": 416
  },
  "validated_records": 89,
  "rated_records": 89,
  "average_rating": 4.2,
  "by_model": {
    "gpt-4-turbo-preview": 1247
  }
}
```

### Step 5: Review and Rate Training Data

View collected data:

```bash
# Get all training data (paginated)
curl "http://localhost:8080/v1/training-data?limit=100&offset=0"

# Get only search query generation examples
curl "http://localhost:8080/v1/training-data?task_type=search_query_generation&limit=50"

# Get validated examples only
curl "http://localhost:8080/v1/training-data?validated=true"
```

Rate examples (1-5 stars):

```bash
curl -X POST http://localhost:8080/v1/training-data/{id}/rate \
  -H "Content-Type: application/json" \
  -d '{
    "rating": 5,
    "validated_by": "your_name"
  }'
```

### Data Quality Best Practices

**Target Metrics for Fine-Tuning:**

| Task Type | Minimum Examples | Recommended | Excellent |
|-----------|-----------------|-------------|-----------|
| Search Query Generation | 500 | 2,000 | 5,000+ |
| Summarization | 500 | 2,000 | 5,000+ |
| Draft Proposal | 500 | 2,000 | 5,000+ |

**Quality over Quantity:**
- Aim for 80%+ examples rated 4-5 stars
- Remove or fix examples rated 1-2 stars
- Validate at least 20% of your dataset manually
- Fix obvious errors in outputs

---

## Phase 2: Export and Prepare Data

### Step 1: Export Training Data

Export all training data to JSON:

```bash
# Export all tasks in Alpaca format
go run cmd/export-training-data/main.go \
  --format alpaca \
  --output ./training-data

# Export only validated data
go run cmd/export-training-data/main.go \
  --format alpaca \
  --output ./training-data \
  --validated

# Export specific task type
go run cmd/export-training-data/main.go \
  --task search_query_generation \
  --format alpaca \
  --output ./training-data
```

This creates files like:
```
training-data/
├── search_query_generation_alpaca.json
├── summarization_alpaca.json
└── draft_proposal_alpaca.json
```

### Step 2: Prepare Datasets for Training

```bash
cd finetuning

# Show dataset statistics
python prepare_dataset.py \
  --input-dir ../training-data \
  --stats

# Prepare training files (merge all tasks)
python prepare_dataset.py \
  --input-dir ../training-data \
  --output-dir ./prepared-data \
  --format alpaca \
  --merge \
  --val-ratio 0.1
```

This creates:
```
prepared-data/
├── train_alpaca.jsonl  # 90% of data
└── val_alpaca.jsonl    # 10% of data
```

### Step 3: Inspect the Data

```bash
# View first training example
head -n 1 prepared-data/train_alpaca.jsonl | python -m json.tool

# Count examples
wc -l prepared-data/train_alpaca.jsonl
wc -l prepared-data/val_alpaca.jsonl
```

Example Alpaca format:
```json
{
  "instruction": "Convert the following conversational query into an optimized search query for web search engines. The output should be concise, use relevant keywords, and be optimized for finding accurate information.",
  "input": "What's happening with SpaceX lately?",
  "output": "SpaceX launches 2026 developments news"
}
```

---

## Phase 3: Fine-Tuning

### Option A: Using Axolotl (Recommended)

Axolotl is a user-friendly fine-tuning framework with great defaults.

#### 1. Install Axolotl

```bash
pip install axolotl[deepspeed,flash-attn]

# Or from source for latest features
git clone https://github.com/OpenAccess-AI-Collective/axolotl
cd axolotl
pip install -e '.[deepspeed,flash-attn]'
```

#### 2. Configure Fine-Tuning

The configuration is already set up in `finetuning/axolotl_config_mistral.yml`. Key settings:

```yaml
base_model: mistralai/Mistral-7B-v0.1  # Base model to fine-tune
adapter: qlora                          # Use QLoRA for efficiency
lora_r: 32                              # LoRA rank
lora_alpha: 16                          # LoRA alpha
sequence_len: 2048                      # Context length
micro_batch_size: 2                     # Batch size (adjust for GPU)
num_epochs: 3                           # Training epochs
learning_rate: 0.0002                   # Learning rate
```

**Adjust for your GPU:**

| GPU | micro_batch_size | gradient_accumulation_steps |
|-----|------------------|----------------------------|
| RTX 3090 (24GB) | 1 | 8 |
| RTX 4090 (24GB) | 2 | 4 |
| A100 (40GB) | 4 | 2 |
| A100 (80GB) | 8 | 1 |

#### 3. Start Fine-Tuning

```bash
cd finetuning

# Simple way: use the training script
chmod +x train.sh
./train.sh

# Or manually:
accelerate launch -m axolotl.cli.train axolotl_config_mistral.yml
```

**Expected Timeline:**

| Dataset Size | GPU | Time |
|-------------|-----|------|
| 1,000 examples | RTX 4090 | 1-2 hours |
| 5,000 examples | RTX 4090 | 4-6 hours |
| 10,000 examples | RTX 4090 | 8-12 hours |
| 5,000 examples | A100 | 2-3 hours |

#### 4. Monitor Training

If using Weights & Biases (wandb):

```bash
# Login to W&B
wandb login

# Training metrics will be logged automatically
# View at: https://wandb.ai/your-username/voice-research-assistant
```

Look for:
- **Training loss**: Should decrease steadily
- **Validation loss**: Should decrease without overfitting
- **Learning rate**: Follows cosine schedule

#### 5. Training Complete

Your fine-tuned model is saved to:
```
finetuning/output/mistral-voice-research/
├── adapter_config.json
├── adapter_model.bin
├── special_tokens_map.json
├── tokenizer_config.json
└── tokenizer.json
```

### Option B: Using Hugging Face Transformers

For more control, use the Transformers library directly:

```python
from transformers import (
    AutoModelForCausalLM,
    AutoTokenizer,
    TrainingArguments,
    Trainer,
)
from peft import LoraConfig, get_peft_model
from datasets import load_dataset

# Load base model
model = AutoModelForCausalLM.from_pretrained(
    "mistralai/Mistral-7B-v0.1",
    load_in_4bit=True,
    device_map="auto",
)

tokenizer = AutoTokenizer.from_pretrained("mistralai/Mistral-7B-v0.1")

# Configure LoRA
lora_config = LoraConfig(
    r=32,
    lora_alpha=16,
    target_modules=["q_proj", "v_proj"],
    lora_dropout=0.05,
    bias="none",
    task_type="CAUSAL_LM",
)

model = get_peft_model(model, lora_config)

# Load dataset
dataset = load_dataset("json", data_files={
    "train": "prepared-data/train_alpaca.jsonl",
    "validation": "prepared-data/val_alpaca.jsonl",
})

# Training arguments
training_args = TrainingArguments(
    output_dir="./output/mistral-voice-research",
    num_train_epochs=3,
    per_device_train_batch_size=2,
    gradient_accumulation_steps=4,
    learning_rate=2e-4,
    logging_steps=10,
    save_steps=100,
    evaluation_strategy="steps",
    eval_steps=100,
)

# Train
trainer = Trainer(
    model=model,
    args=training_args,
    train_dataset=dataset["train"],
    eval_dataset=dataset["validation"],
)

trainer.train()
```

---

## Phase 4: Deployment

### Option A: Deploy with Ollama (Recommended for Production)

Ollama is the easiest way to run fine-tuned models locally.

#### 1. Convert Model to GGUF Format

```bash
# Install llama.cpp converter
git clone https://github.com/ggerganov/llama.cpp
cd llama.cpp
make

# Convert your model
python convert.py \
  ../finetuning/output/mistral-voice-research \
  --outtype f16 \
  --outfile voice-research-mistral-7b.gguf
```

#### 2. Create Ollama Modelfile

```bash
# Create Modelfile
cat > Modelfile <<EOF
FROM ./voice-research-mistral-7b.gguf

PARAMETER temperature 0.7
PARAMETER top_p 0.9
PARAMETER top_k 40

TEMPLATE """{{ .System }}

{{ .Prompt }}"""

SYSTEM """You are a voice research assistant. You help users by optimizing search queries, summarizing web content, and structuring research notes."""
EOF
```

#### 3. Import to Ollama

```bash
# Import the model
ollama create voice-research-mistral:latest -f Modelfile

# Test the model
ollama run voice-research-mistral:latest "Convert this to a search query: What's new with AI agents?"
```

#### 4. Configure Your Application

Update `.env`:

```bash
LLM_PROVIDER=ollama
OLLAMA_BASE_URL=http://localhost:11434
LLM_MODEL=voice-research-mistral:latest
LLM_ENABLE_LOGGING=true  # Keep collecting data for iteration
```

#### 5. Restart and Test

```bash
# Restart the application
make docker-down
make docker-up

# Test with your fine-tuned model
curl -X POST http://localhost:8080/v1/research \
  -H "Content-Type: application/json" \
  -d '{
    "query": "What are quantum computers used for today?",
    "max_sources": 3
  }'
```

### Option B: Deploy with vLLM (High Performance)

For higher throughput in production:

```bash
# Install vLLM
pip install vllm

# Serve the model
python -m vllm.entrypoints.openai.api_server \
  --model ./finetuning/output/mistral-voice-research \
  --host 0.0.0.0 \
  --port 8000

# Update .env to point to vLLM
OLLAMA_BASE_URL=http://localhost:8000
```

### Option C: Keep Using OpenAI/Anthropic

You can continue using APIs while collecting data:

```bash
LLM_PROVIDER=openai
LLM_API_KEY=your-key
LLM_MODEL=gpt-4-turbo-preview
LLM_ENABLE_LOGGING=true  # Still collect data for future fine-tuning
```

---

## API Integration Options

### Using OpenAI API

The implementation in `internal/tools/openai.go` supports:

```bash
LLM_PROVIDER=openai
LLM_API_KEY=sk-...
LLM_MODEL=gpt-4-turbo-preview  # or gpt-4, gpt-3.5-turbo
```

**Supported Models:**
- `gpt-4-turbo-preview` - Best quality (recommended)
- `gpt-4` - High quality
- `gpt-3.5-turbo` - Fast and cheap

**Cost Estimation (per 1000 queries):**

| Model | Input | Output | Total Cost |
|-------|-------|--------|------------|
| GPT-4 Turbo | $10 | $30 | ~$40 |
| GPT-3.5 Turbo | $1.50 | $2 | ~$3.50 |

### Using Anthropic Claude

To add Claude support, create `internal/tools/anthropic.go`:

```go
package tools

import (
    "context"
    "github.com/anthropics/anthropic-sdk-go"
)

type AnthropicLLM struct {
    client *anthropic.Client
    model  string
    // ... same structure as OpenAILLM
}

// Implement the three methods:
// - GenerateSearchQuery
// - Summarize
// - ProposeDraft
```

Then update `cmd/server/main.go`:

```go
case "anthropic":
    llmTool = tools.NewAnthropicLLM(cfg.LLM.APIKey, cfg.LLM.Model, store, cfg.LLM.EnableLogging)
```

### Using Local Models with Ollama

Ollama supports many models out of the box:

```bash
# Pull a model
ollama pull mistral:7b
ollama pull llama3:8b
ollama pull phi3:mini

# Configure
LLM_PROVIDER=ollama
OLLAMA_BASE_URL=http://localhost:11434
LLM_MODEL=mistral:7b
```

**Model Recommendations:**

| Model | Size | Speed | Quality | Use Case |
|-------|------|-------|---------|----------|
| Mistral 7B | 7B | Fast | High | Production |
| Llama 3 8B | 8B | Medium | Very High | Best quality |
| Phi-3 Mini | 3.8B | Very Fast | Medium | Development |
| Gemma 7B | 7B | Fast | High | Alternative |

---

## Monitoring and Iteration

### Continuous Improvement Loop

1. **Deploy with data logging enabled**
   - Keep `LLM_ENABLE_LOGGING=true` even in production
   - Log all interactions for continuous improvement

2. **Monitor performance**
   ```bash
   # Check stats weekly
   curl http://localhost:8080/v1/training-data/stats
   ```

3. **Review and rate new data**
   - Manually review a sample of new examples
   - Rate good outputs 4-5 stars
   - Flag bad outputs for correction

4. **Re-fine-tune periodically**
   - Monthly or when you have +20% more data
   - Export, prepare, and re-train
   - Compare performance with previous version

5. **A/B test improvements**
   - Deploy new model as `voice-research-mistral:v2`
   - Test on sample queries
   - Roll out if better performance

### Evaluation Metrics

Track these metrics over time:

**Automated Metrics:**
- Average rating (target: >4.0)
- Validation loss (should decrease)
- Response time (should be <2s for local models)

**Manual Metrics:**
- Search query relevance (sample 100 queries/month)
- Summary accuracy (compare with source content)
- Note structure quality (proper formatting, citations)

**Business Metrics:**
- User satisfaction
- Time saved per query
- Number of approved drafts
- API cost savings (if migrating from API)

---

## Troubleshooting

### Out of Memory (OOM) Errors

```bash
# Reduce batch size in config
micro_batch_size: 1
gradient_accumulation_steps: 8

# Use smaller model
base_model: mistralai/Mistral-7B-Instruct-v0.2  # Already instruction-tuned

# Use 4-bit quantization
load_in_4bit: true
```

### Poor Model Performance

**Symptoms:**
- Model generates nonsense
- Responses too short/long
- Doesn't follow format

**Solutions:**

1. **More training data** - Aim for 2,000+ examples per task
2. **Better data quality** - Remove low-rated examples
3. **Adjust hyperparameters:**
   ```yaml
   learning_rate: 0.0001  # Lower = more conservative
   num_epochs: 5          # More epochs (watch for overfitting)
   lora_r: 64             # Higher rank = more capacity
   ```

4. **Use instruction-tuned base model:**
   ```yaml
   base_model: mistralai/Mistral-7B-Instruct-v0.2
   ```

### Training Too Slow

```bash
# Use flash attention
flash_attention: true

# Use bf16 instead of fp16
bf16: true
fp16: false

# Reduce sequence length if possible
sequence_len: 1024  # Instead of 2048

# Use gradient checkpointing (saves memory)
gradient_checkpointing: true
```

### Model Doesn't Load in Ollama

```bash
# Check GGUF conversion
file voice-research-mistral-7b.gguf

# Try different quantization
# Q4_K_M = good balance
# Q5_K_M = higher quality
# Q8_0 = best quality, larger size

# Re-convert with specific quant
python convert.py model/ --outtype q4_k_m --outfile model.gguf
```

---

## Cost Analysis

### Training Costs

**One-Time Fine-Tuning:**

| GPU | Cost/Hour | Training Time | Total Cost |
|-----|-----------|---------------|------------|
| RTX 4090 (cloud) | $0.79 | 6 hours | ~$5 |
| A100 (cloud) | $1.10 | 3 hours | ~$3.30 |
| Own RTX 4090 | Electricity | 6 hours | ~$1 |

**Re-Training (Monthly):**
- Same as above, but you're improving the model
- Decreases over time as quality improves

### Inference Costs

**API (OpenAI GPT-4):**
- Cost per query: $0.01-0.05
- 1,000 queries/month: $10-50
- 10,000 queries/month: $100-500

**Self-Hosted (Ollama):**
- Fixed cost: $1,500-2,000 (RTX 4090 hardware)
- Operating cost: ~$10/month (electricity)
- Cost per query: ~$0.001 (electricity only)
- Break-even: ~6-12 months depending on usage

### ROI Calculation

**Example: 5,000 queries/month**

| Option | Month 1 | Month 6 | Month 12 | Total Year 1 |
|--------|---------|---------|----------|--------------|
| OpenAI API | $150 | $150 | $150 | $1,800 |
| Self-Hosted | $1,505 | $60 | $60 | $1,625 |
| **Savings** | -$1,355 | +$90 | +$90 | +$175 |

**Recommendation:**
- <1,000 queries/month: Use APIs
- 1,000-5,000 queries/month: Fine-tune + self-host
- >5,000 queries/month: Definitely self-host

---

## Next Steps

1. **Start collecting data** (Day 1)
   - Enable logging, use the app normally
   - Target: 500+ examples per task minimum

2. **First fine-tune** (After 3-6 months)
   - Export data, train Mistral 7B
   - Test performance vs GPT-4

3. **Deploy** (After successful fine-tune)
   - Run with Ollama locally
   - Monitor quality and speed

4. **Iterate** (Monthly)
   - Review new data
   - Re-fine-tune with improved dataset
   - Track improvements

---

## Additional Resources

### Documentation
- [Axolotl Documentation](https://github.com/OpenAccess-AI-Collective/axolotl)
- [Hugging Face PEFT](https://huggingface.co/docs/peft)
- [Ollama Documentation](https://ollama.ai/docs)
- [LoRA Paper](https://arxiv.org/abs/2106.09685)

### Communities
- [Axolotl Discord](https://discord.gg/axolotl-ai)
- [LocalLLaMA Reddit](https://reddit.com/r/LocalLLaMA)
- [Hugging Face Forums](https://discuss.huggingface.co/)

### Example Projects
- [Stanford Alpaca](https://github.com/tatsu-lab/stanford_alpaca)
- [OpenAssistant](https://github.com/LAION-AI/Open-Assistant)

---

## Support

For questions or issues:
1. Check this guide and [README.md](README.md)
2. Review [API_EXAMPLES.md](API_EXAMPLES.md)
3. Open an issue on GitHub

**Happy Fine-Tuning! 🚀**
