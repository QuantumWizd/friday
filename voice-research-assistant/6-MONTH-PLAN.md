# Your 6-Month Training Plan 🎯

**Start Date:** January 2026
**Goal:** Collect 2,000+ training examples and fine-tune your own LLM
**Current Setup:** OpenAI GPT-4 Turbo with automatic logging enabled ✅

---

## 🚀 Quick Commands

```bash
# Start the application
make docker-up

# Check your progress
./check-progress.sh

# View training data
curl http://localhost:8080/v1/training-data/stats

# Make a research query
curl -X POST http://localhost:8080/v1/research \
  -H "Content-Type: application/json" \
  -d '{"query": "YOUR QUESTION HERE", "max_sources": 3}'
```

---

## 📅 Timeline & Milestones

### **Month 1-2: Initial Collection (Jan-Feb 2026)**
**Target:** 500 training examples

**Actions:**
- [ ] Use the app for 10-20 research queries per week
- [ ] Explore different types of questions:
  - Technical questions (programming, science, etc.)
  - General knowledge
  - Current events
  - How-to guides
- [ ] Check progress weekly: `./check-progress.sh`

**Weekly Checklist:**
```bash
# Sunday: Check your progress
./check-progress.sh

# Expected after 4 weeks:
# - ~120-160 queries made
# - ~360-480 training examples collected
```

---

### **Month 3-4: Quality Review (Mar-Apr 2026)**
**Target:** 1,000 training examples

**Actions:**
- [ ] Continue collecting (10-20 queries/week)
- [ ] Start reviewing and rating examples
- [ ] Export and review your data
- [ ] Validate high-quality examples

**Weekly Tasks:**
```bash
# 1. Check progress
./check-progress.sh

# 2. Export current data for review
go run cmd/export-training-data/main.go \
  --output ./training-data

# 3. Review examples and rate the good ones
# Get training data IDs:
curl http://localhost:8070/v1/training-data?limit=20

# Rate a good example (5 stars):
curl -X POST http://localhost:8070/v1/training-data/{ID_HERE}/rate \
  -H "Content-Type: application/json" \
  -d '{"rating": 5, "validated_by": "raghul"}'

# 4. Continue making research queries
```

---

### **Month 5-6: Final Collection (May-Jun 2026)**
**Target:** 2,000+ training examples

**Actions:**
- [ ] Maintain steady usage (15-25 queries/week)
- [ ] Focus on diverse query types
- [ ] Validate at least 20% of examples
- [ ] Prepare for fine-tuning

**Bi-weekly Review:**
```bash
# Check progress
./check-progress.sh

# Export validated data
go run cmd/export-training-data/main.go \
  --format alpaca \
  --output ./training-data \
  --validated

# View statistics by task type
curl http://localhost:8070/v1/training-data/stats | jq
```

---

### **Month 6+: Fine-Tune Your Model! 🎓 (July 2026+)**
**Target:** Deploy your custom LLM

**Prerequisites:**
- ✅ 2,000+ training examples collected
- ✅ 500+ examples validated (rated 4-5 stars)
- ⚠️ GPU access (cloud or local RTX 3090/4090/A100)

**Step-by-Step Fine-Tuning:**

#### Step 1: Export Final Dataset
```bash
cd /Users/raghulr/Documents/Friday/friday/voice-research-assistant

# Export only validated, high-quality data
go run cmd/export-training-data/main.go \
  --format alpaca \
  --output ./training-data \
  --validated

# Check what was exported
ls -lh training-data/
```

#### Step 2: Prepare Datasets
```bash
cd finetuning

# Show statistics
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

#### Step 3: Set Up GPU Environment

**Option A: Cloud GPU (Easiest)**
```bash
# RunPod, Lambda Labs, or Vast.ai
# Cost: ~$0.50-1.00/hour
# Total cost for training: ~$3-10

# Install dependencies on GPU server:
pip install axolotl[deepspeed,flash-attn]
```

**Option B: Local GPU (RTX 3090/4090)**
```bash
# Install CUDA and dependencies locally
pip install axolotl[deepspeed,flash-attn]
```

#### Step 4: Fine-Tune
```bash
cd finetuning

# Start training (takes 2-8 hours depending on GPU)
./train.sh

# Or manually:
accelerate launch -m axolotl.cli.train axolotl_config_mistral.yml

# Monitor training
# Check wandb.ai if you set up Weights & Biases
```

#### Step 5: Deploy with Ollama
```bash
# Install Ollama (if not already)
brew install ollama

# Convert model to GGUF format
# (Follow instructions in FINE_TUNING_GUIDE.md)

# Create your custom model
ollama create voice-research-raghul:latest -f Modelfile

# Test it
ollama run voice-research-raghul:latest "What are AI agents?"
```

#### Step 6: Update Configuration
```bash
# Edit .env file
nano .env

# Change these lines:
LLM_PROVIDER=ollama
LLM_MODEL=voice-research-raghul:latest
# Keep logging enabled for continuous improvement:
LLM_ENABLE_LOGGING=true

# Restart application
make docker-down
make docker-up

# Test with your custom model!
curl -X POST http://localhost:8070/v1/research \
  -H "Content-Type: application/json" \
  -d '{"query": "Test with my custom model!", "max_sources": 2}'
```

---

## 📊 Success Metrics

Track these metrics throughout your journey:

### Data Collection Metrics
```bash
# Run weekly
./check-progress.sh
```

**Target Metrics:**
- Total records: 2,000+
- Validated records: 500+ (25%)
- Average rating: 4.0+ (out of 5)
- All task types balanced (600-700 each)

### Quality Metrics

**Good examples have:**
- ✅ Clear, specific queries
- ✅ Accurate summaries with citations
- ✅ Well-structured notes
- ✅ Relevant content

**Rate examples:**
- 5 stars: Perfect, use for training
- 4 stars: Good, minor improvements
- 3 stars: Acceptable, needs review
- 1-2 stars: Poor, exclude from training

---

## 💰 Cost Tracking

### Expected Costs (6 months with GPT-4 Turbo)

| Usage Level | Queries/Week | Queries/Month | Cost/Month | 6-Month Total |
|-------------|--------------|---------------|------------|---------------|
| Light | 10 | 40 | $1.60 | $10 |
| Moderate | 20 | 80 | $3.20 | $20 |
| Active | 50 | 200 | $8.00 | $48 |
| Heavy | 100 | 400 | $16.00 | $96 |

### After Fine-Tuning (Month 7+)

**One-time costs:**
- GPU training (cloud): $3-10
- OR GPU training (local): $1 (electricity)

**Ongoing costs:**
- Ollama hosting: $0 (runs locally)
- Electricity: ~$10/month
- **Cost per query: ~$0.001** (100x cheaper!)

### ROI Calculation

**If you continue at 200 queries/month:**
- Before: $8/month with OpenAI
- After: $10/month (electricity only)
- **Savings: Minimal for low usage**

**If you scale to 1,000 queries/month:**
- Before: $40/month with OpenAI
- After: $10/month with custom model
- **Savings: $360/year!**

**If you scale to 10,000 queries/month:**
- Before: $400/month with OpenAI
- After: $10/month with custom model
- **Savings: $4,680/year!** 🎉

---

## 🎯 Tips for Success

### 1. Use It Regularly
- Set a goal: 3-5 queries per day
- Use for real research tasks
- Don't just generate test data

### 2. Diverse Query Types
- Mix technical and general topics
- Try different query lengths
- Test edge cases

### 3. Review Quality Weekly
```bash
# Every Sunday, check your progress
./check-progress.sh

# Export and review recent data
go run cmd/export-training-data/main.go --output ./training-data

# Rate your best examples
```

### 4. Keep Notes
Create a simple log:
```bash
echo "Week 1 (Jan 15): 15 queries, focused on AI topics" >> training-log.txt
echo "Week 2 (Jan 22): 20 queries, mixed technical/general" >> training-log.txt
```

### 5. Monitor API Usage
- Check OpenAI dashboard: https://platform.openai.com/usage
- Set billing alerts if needed
- Track costs vs. value

---

## 🆘 Troubleshooting

### Not collecting data?
```bash
# Check if logging is enabled
grep LLM_ENABLE_LOGGING .env
# Should show: LLM_ENABLE_LOGGING=true

# Check database connection
docker-compose logs db

# Check application logs
docker-compose logs app
```

### Database issues?
```bash
# Restart everything
make docker-down
make docker-up

# Check migrations applied
docker-compose exec app make migrate-status
```

### API key issues?
```bash
# Test your API key
curl https://api.openai.com/v1/models \
  -H "Authorization: Bearer $(grep LLM_API_KEY .env | cut -d= -f2)"
```

---

## 📚 Resources

- **Quick Start:** [QUICK_START.md](QUICK_START.md)
- **LLM Integration:** [LLM_INTEGRATION_GUIDE.md](LLM_INTEGRATION_GUIDE.md)
- **Fine-Tuning Guide:** [FINE_TUNING_GUIDE.md](FINE_TUNING_GUIDE.md)
- **Technical Details:** [IMPLEMENTATION_SUMMARY.md](IMPLEMENTATION_SUMMARY.md)

---

## ✅ Monthly Checklist

### Every Week
- [ ] Use the app for research (target: 10-20 queries)
- [ ] Run `./check-progress.sh`
- [ ] Note any issues or improvements

### Every Month
- [ ] Export data: `go run cmd/export-training-data/main.go --output ./training-data`
- [ ] Review examples and rate top 20%
- [ ] Check OpenAI usage/costs
- [ ] Update this plan with notes

### Every Quarter
- [ ] Comprehensive data review
- [ ] Export validated data
- [ ] Plan for next quarter
- [ ] Consider if ready for fine-tuning

---

## 🎓 Your Journey

**Today (Jan 2026):** Start collecting data with GPT-4 Turbo
↓
**Months 1-3:** Active collection phase
↓
**Months 4-5:** Quality review and validation
↓
**Month 6:** Final collection push
↓
**Month 7+:** Fine-tune and deploy your custom model!
↓
**Result:** Your own specialized LLM + 100x cost reduction! 🚀

---

**Good luck on your training journey! Remember: Quality over quantity. 500 excellent examples are better than 2,000 mediocre ones.**

**Questions? Check the documentation or ask for help!**
