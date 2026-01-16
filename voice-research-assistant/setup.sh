#!/bin/bash
# Voice Research Assistant - Interactive Setup Script

set -e

echo "========================================="
echo "Voice Research Assistant - Setup"
echo "========================================="
echo ""

# Color codes for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

# Check if .env already exists
if [ -f .env ]; then
    echo -e "${YELLOW}Warning: .env file already exists!${NC}"
    read -p "Do you want to overwrite it? (y/N): " overwrite
    if [[ ! $overwrite =~ ^[Yy]$ ]]; then
        echo "Setup cancelled. Edit .env manually or delete it to run setup again."
        exit 0
    fi
fi

echo "Which LLM provider would you like to use?"
echo ""
echo "1) OpenAI API (gpt-4-turbo-preview)"
echo "   - Best quality"
echo "   - Requires API key (costs ~$0.04 per query)"
echo "   - Recommended for production"
echo ""
echo "2) Ollama (local LLM)"
echo "   - 100% free and local"
echo "   - Requires GPU for good performance"
echo "   - Good for development and privacy"
echo ""
read -p "Enter choice (1 or 2): " choice

if [ "$choice" == "1" ]; then
    # OpenAI setup
    echo ""
    echo "=== OpenAI Setup ==="
    echo ""
    echo "Get your API key from: https://platform.openai.com/api-keys"
    echo ""
    read -p "Enter your OpenAI API key: " api_key

    if [ -z "$api_key" ]; then
        echo -e "${RED}Error: API key cannot be empty${NC}"
        exit 1
    fi

    echo ""
    echo "Which model would you like to use?"
    echo "1) gpt-4-turbo-preview (Recommended - best quality/cost)"
    echo "2) gpt-4 (Highest quality, more expensive)"
    echo "3) gpt-3.5-turbo (Fastest, cheapest, lower quality)"
    echo ""
    read -p "Enter choice (1, 2, or 3, default: 1): " model_choice

    case $model_choice in
        2)
            model="gpt-4"
            ;;
        3)
            model="gpt-3.5-turbo"
            ;;
        *)
            model="gpt-4-turbo-preview"
            ;;
    esac

    # Create .env file
    cat > .env <<EOF
# Server
SERVER_PORT=8080
SERVER_HOST=0.0.0.0

# Database
DATABASE_URL=postgres://postgres:postgres@localhost:5432/voice_research?sslmode=disable

# Security
MAX_FETCH_SIZE_MB=2
MAX_FETCH_COUNT=5
HTTP_TIMEOUT_SECONDS=30

# LLM Configuration - OpenAI
LLM_PROVIDER=openai
LLM_API_KEY=$api_key
LLM_MODEL=$model

# Training Data Collection
LLM_ENABLE_LOGGING=true

# Daily Digest
DIGEST_CRON_SCHEDULE=0 9 * * *
DIGEST_SOURCES=

# Domain Allowlist (comma-separated, empty = allow all)
ALLOWED_DOMAINS=

# Logging
LOG_LEVEL=info
EOF

    echo -e "${GREEN}✓ Configuration created with OpenAI ($model)${NC}"

elif [ "$choice" == "2" ]; then
    # Ollama setup
    echo ""
    echo "=== Ollama Setup ==="
    echo ""

    # Check if Ollama is installed
    if ! command -v ollama &> /dev/null; then
        echo -e "${YELLOW}Ollama is not installed.${NC}"
        echo ""
        echo "Install Ollama:"
        echo "  macOS:   brew install ollama"
        echo "  Linux:   curl https://ollama.ai/install.sh | sh"
        echo "  Windows: Download from https://ollama.ai/download"
        echo ""
        read -p "Press Enter after installing Ollama, or Ctrl+C to cancel..."
    fi

    # Check if Ollama is running
    if ! curl -s http://localhost:11434/api/tags > /dev/null 2>&1; then
        echo -e "${YELLOW}Ollama is not running. Starting Ollama...${NC}"
        ollama serve &
        sleep 2
    fi

    echo ""
    echo "Which model would you like to use?"
    echo "1) mistral:7b (Recommended - best balance)"
    echo "2) llama3:8b (Highest quality, slower)"
    echo "3) phi3:mini (Fastest, smallest, lower quality)"
    echo ""
    read -p "Enter choice (1, 2, or 3, default: 1): " model_choice

    case $model_choice in
        2)
            model="llama3:8b"
            ;;
        3)
            model="phi3:mini"
            ;;
        *)
            model="mistral:7b"
            ;;
    esac

    echo ""
    echo -e "${GREEN}Pulling model: $model${NC}"
    echo "This may take a few minutes (downloading 4-5GB)..."
    ollama pull $model

    # Create .env file
    cat > .env <<EOF
# Server
SERVER_PORT=8080
SERVER_HOST=0.0.0.0

# Database
DATABASE_URL=postgres://postgres:postgres@localhost:5432/voice_research?sslmode=disable

# Security
MAX_FETCH_SIZE_MB=2
MAX_FETCH_COUNT=5
HTTP_TIMEOUT_SECONDS=30

# LLM Configuration - Ollama
LLM_PROVIDER=ollama
OLLAMA_BASE_URL=http://localhost:11434
LLM_MODEL=$model

# Training Data Collection
LLM_ENABLE_LOGGING=true

# Daily Digest
DIGEST_CRON_SCHEDULE=0 9 * * *
DIGEST_SOURCES=

# Domain Allowlist (comma-separated, empty = allow all)
ALLOWED_DOMAINS=

# Logging
LOG_LEVEL=info
EOF

    echo -e "${GREEN}✓ Configuration created with Ollama ($model)${NC}"

else
    echo -e "${RED}Invalid choice. Run setup again.${NC}"
    exit 1
fi

echo ""
echo "========================================="
echo "Setup Complete!"
echo "========================================="
echo ""
echo "Next steps:"
echo ""
echo "1. Start the application:"
echo "   make docker-up"
echo ""
echo "2. Test the API:"
echo "   curl -X POST http://localhost:8080/v1/research \\"
echo "     -H 'Content-Type: application/json' \\"
echo "     -d '{\"query\": \"What are AI agents?\", \"max_sources\": 3}'"
echo ""
echo "3. View training data stats:"
echo "   curl http://localhost:8080/v1/training-data/stats"
echo ""
echo "4. Read the documentation:"
echo "   - QUICK_START.md - Get started in 5 minutes"
echo "   - LLM_INTEGRATION_GUIDE.md - Provider details"
echo "   - FINE_TUNING_GUIDE.md - Fine-tune your own model"
echo ""
echo -e "${GREEN}Happy researching!${NC} 🚀"
