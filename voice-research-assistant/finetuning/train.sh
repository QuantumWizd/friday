#!/bin/bash
# Fine-tuning script using Axolotl

set -e

echo "=== Voice Research Assistant Fine-Tuning ==="
echo ""

# Check if Axolotl is installed
if ! command -v axolotl &> /dev/null; then
    echo "Error: Axolotl is not installed."
    echo "Install with: pip install axolotl[deepspeed,flash-attn]"
    exit 1
fi

# Default values
CONFIG_FILE="axolotl_config_mistral.yml"
TRAINING_DATA_DIR="../training-data"
PREPARED_DATA_DIR="./prepared-data"

# Parse arguments
while [[ $# -gt 0 ]]; do
    case $1 in
        --config)
            CONFIG_FILE="$2"
            shift 2
            ;;
        --data-dir)
            TRAINING_DATA_DIR="$2"
            shift 2
            ;;
        *)
            echo "Unknown option: $1"
            echo "Usage: $0 [--config CONFIG_FILE] [--data-dir DATA_DIR]"
            exit 1
            ;;
    esac
done

echo "Configuration: $CONFIG_FILE"
echo "Training data directory: $TRAINING_DATA_DIR"
echo ""

# Step 1: Check if training data exists
if [ ! -d "$TRAINING_DATA_DIR" ]; then
    echo "Error: Training data directory not found: $TRAINING_DATA_DIR"
    echo "Run the export command first:"
    echo "  go run cmd/export-training-data/main.go --output $TRAINING_DATA_DIR"
    exit 1
fi

# Step 2: Prepare datasets
echo "Step 1/3: Preparing datasets..."
python prepare_dataset.py \
    --input-dir "$TRAINING_DATA_DIR" \
    --output-dir "$PREPARED_DATA_DIR" \
    --format alpaca \
    --merge

if [ ! -f "$PREPARED_DATA_DIR/train_alpaca.jsonl" ]; then
    echo "Error: Failed to prepare training data"
    exit 1
fi

echo "✓ Datasets prepared"
echo ""

# Step 3: Show statistics
echo "Step 2/3: Dataset statistics..."
python prepare_dataset.py \
    --input-dir "$TRAINING_DATA_DIR" \
    --stats
echo ""

# Step 4: Start fine-tuning
echo "Step 3/3: Starting fine-tuning with Axolotl..."
echo ""
echo "This may take several hours depending on:"
echo "  - Dataset size"
echo "  - GPU availability and type"
echo "  - Model size and configuration"
echo ""
read -p "Press Enter to continue or Ctrl+C to cancel..."
echo ""

# Run Axolotl training
accelerate launch -m axolotl.cli.train "$CONFIG_FILE"

echo ""
echo "=== Fine-tuning Complete ==="
echo ""
echo "Model saved to: ./output/mistral-voice-research"
echo ""
echo "Next steps:"
echo "1. Test the model: ./test_model.sh"
echo "2. Convert to GGUF for Ollama: ./convert_to_gguf.sh"
echo "3. Deploy to production"
