# Voice Research Assistant - Fine-Tuning Guide

Complete guide to collecting training data, fine-tuning your own LLM, and deploying it with Ollama.

## Table of Contents

1. [Overview](#overview)
2. [Prerequisites](#prerequisites)
3. [Phase 1: Data Collection](#phase-1-data-collection)
4. [Phase 2: Export and Prepare Data](#phase-2-export-and-prepare-data)
5. [Phase 3: Fine-Tuning](#phase-3-fine-tuning)
6. [Phase 4: Deployment with Ollama](#phase-4-deployment-with-ollama)
7. [Monitoring and Iteration](#monitoring-and-iteration)

---

## Overview

This project automatically collects training data from your Ollama LLM interactions. After collecting enough examples, you can fine-tune a custom model optimized for your specific research tasks.

### The Three LLM Tasks

1. **Search Query Generation** - Convert conversational queries to optimized search queries
2. **Summarization** - Summarize web content with citations
3. **Draft Proposal** - Structure notes with titles and formatted content

### Why Fine-Tune?

- **Better Quality**: Model learns your specific use case patterns
- **Faster Inference**: Optimized model can be smaller and faster
- **Customization**: Tailored to your research domain
- **Consistency**: More predictable outputs

### Training Data Collection Flow

```
Your Usage → Ollama (mistral:7b) → Response → Logged to PostgreSQL
                                                     ↓
                                              training_data table
                                                     ↓
                                              Export → Fine-tune → Deploy
```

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

### Step 1: Ensure Logging is Enabled

Your `.env` should have:

```bash
LLM_PROVIDER=ollama
OLLAMA_BASE_URL=http://localhost:11434
LLM_MODEL=mistral:7b
LLM_ENABLE_LOGGING=true  # This is critical!
```

### Step 2: Use the Application

Every time you use the research endpoint, data is automatically logged:

```bash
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

### Step 3: Monitor Data Collection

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
    "mistral:7b": 1247
  }
}
```

### Step 4: Review and Rate Training Data

View collected data:

```bash
# Get all training data (paginated)
curl "http://localhost:8080/v1/training-data?limit=100&offset=0"

# Get only search query generation examples
curl "http://localhost:8080/v1/training-data?task_type=search_query_generation&limit=50"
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

### Data Quality Targets

| Task Type | Minimum | Recommended | Excellent |
|-----------|---------|-------------|-----------|
| Search Query Generation | 500 | 2,000 | 5,000+ |
| Summarization | 500 | 2,000 | 5,000+ |
| Draft Proposal | 500 | 2,000 | 5,000+ |

**Quality Guidelines:**
- Aim for 80%+ examples rated 4-5 stars
- Remove or fix examples rated 1-2 stars
- Validate at least 20% of your dataset manually

---

## Phase 2: Export and Prepare Data

### Step 1: Export Training Data

```bash
# Export all tasks in Alpaca format
go run cmd/export-training-data/main.go \
  --format alpaca \
  --output ./training-data

# Export only validated data (recommended for fine-tuning)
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
  "instruction": "Convert the following conversational query into an optimized search query for web search engines.",
  "input": "What's happening with SpaceX lately?",
  "output": "SpaceX launches developments news"
}
```

---

## Phase 3: Fine-Tuning

### Using Axolotl (Recommended)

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

The configuration is in `finetuning/axolotl_config_mistral.yml`:

```yaml
base_model: mistralai/Mistral-7B-v0.1
adapter: qlora
lora_r: 32
lora_alpha: 16
sequence_len: 2048
micro_batch_size: 2
num_epochs: 3
learning_rate: 0.0002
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

# Use the training script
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

#### 4. Training Complete

Your fine-tuned model is saved to:

```
finetuning/output/mistral-voice-research/
├── adapter_config.json
├── adapter_model.bin
├── special_tokens_map.json
├── tokenizer_config.json
└── tokenizer.json
```

---

## Phase 4: Deployment with Ollama

### Step 1: Convert Model to GGUF Format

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

### Step 2: Create Ollama Modelfile

```bash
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

### Step 3: Import to Ollama

```bash
# Import the model
ollama create voice-research:latest -f Modelfile

# Test the model
ollama run voice-research:latest "Convert this to a search query: What's new with AI agents?"

# List models to verify
ollama list
```

### Step 4: Configure Application

Update `.env`:

```bash
LLM_PROVIDER=ollama
OLLAMA_BASE_URL=http://localhost:11434
LLM_MODEL=voice-research:latest  # Your fine-tuned model!
LLM_ENABLE_LOGGING=true          # Keep collecting data for improvement
```

### Step 5: Restart and Test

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

---

## Monitoring and Iteration

### Continuous Improvement Loop

1. **Deploy with logging enabled**
   - Keep `LLM_ENABLE_LOGGING=true` even with your fine-tuned model
   - Continue collecting data for future improvements

2. **Monitor performance**
   ```bash
   # Check stats weekly
   curl http://localhost:8080/v1/training-data/stats
   ```

3. **Review and rate new data**
   - Manually review a sample of outputs
   - Rate good outputs 4-5 stars
   - Flag bad outputs for correction

4. **Re-fine-tune periodically**
   - Monthly or when you have +20% more data
   - Export, prepare, and re-train
   - Compare performance with previous version

5. **A/B test improvements**
   - Deploy new model as `voice-research:v2`
   - Test on sample queries
   - Roll out if better performance

### Evaluation Metrics

**Track these over time:**

- Average rating (target: >4.0)
- Validation loss (should decrease)
- Response time (should be <2s for local models)
- Search query relevance (sample 100 queries/month)
- Summary accuracy (compare with source content)

---

## Troubleshooting

### Out of Memory (OOM) Errors

```bash
# Reduce batch size in config
micro_batch_size: 1
gradient_accumulation_steps: 8

# Use 4-bit quantization
load_in_4bit: true
```

### Poor Model Performance

**Solutions:**

1. **More training data** - Aim for 2,000+ examples per task
2. **Better data quality** - Remove low-rated examples
3. **Adjust hyperparameters:**
   ```yaml
   learning_rate: 0.0001  # Lower = more conservative
   num_epochs: 5          # More epochs
   lora_r: 64             # Higher rank = more capacity
   ```

### Model Doesn't Load in Ollama

```bash
# Check GGUF conversion
file voice-research-mistral-7b.gguf

# Try different quantization
# Q4_K_M = good balance
# Q5_K_M = higher quality
python convert.py model/ --outtype q4_k_m --outfile model.gguf
```

---

## Cost Analysis

### Training Costs

| GPU | Cost/Hour | Training Time | Total Cost |
|-----|-----------|---------------|------------|
| RTX 4090 (cloud) | $0.79 | 6 hours | ~$5 |
| A100 (cloud) | $1.10 | 3 hours | ~$3.30 |
| Own RTX 4090 | Electricity | 6 hours | ~$1 |

### Inference Costs (Self-Hosted)

- Fixed cost: ~$1,500-2,000 (RTX 4090 hardware)
- Operating cost: ~$10/month (electricity)
- Cost per query: ~$0.001

---

## Timeline Summary

| Phase | Duration | Goal |
|-------|----------|------|
| Data Collection | 3-6 months | 2,000+ examples per task |
| Export & Prepare | 1 day | Clean dataset ready |
| Fine-Tuning | 4-12 hours | Trained model |
| Deployment | 1 hour | Running with Ollama |
| Iteration | Ongoing | Continuous improvement |

---

## Additional Resources

### Documentation

- [Axolotl Documentation](https://github.com/OpenAccess-AI-Collective/axolotl)
- [Hugging Face PEFT](https://huggingface.co/docs/peft)
- [Ollama Documentation](https://ollama.ai/docs)
- [LoRA Paper](https://arxiv.org/abs/2106.09685)

### Communities

- [LocalLLaMA Reddit](https://reddit.com/r/LocalLLaMA)
- [Hugging Face Forums](https://discuss.huggingface.co/)

---

## Support

- General documentation: [README.md](README.md)
- LLM setup: [LLM_INTEGRATION_GUIDE.md](LLM_INTEGRATION_GUIDE.md)
- Issues: GitHub Issues
