#!/usr/bin/env python3
"""
Fine-tune a Llama model on Friday's collected training data using Apple MLX.

Usage:
  python3 scripts/fine_tune.py \
    --data ./training_data.jsonl \
    --output-name friday-coder \
    --iters 600

After completion it prints the path to the GGUF file for Ollama import.

Requirements (install once):
  pip install mlx-lm
  pip install llama-cpp-python   # for GGUF conversion
"""

import argparse
import json
import os
import subprocess
import sys
import tempfile

BASE_MODEL = "mlx-community/Llama-3.2-3B-Instruct-4bit"


def check_deps():
    try:
        import mlx_lm  # noqa: F401
    except ImportError:
        print("mlx-lm not found. Install it with: pip install mlx-lm")
        sys.exit(1)


def load_dataset(path: str) -> list[dict]:
    records = []
    with open(path) as f:
        for line in f:
            line = line.strip()
            if line:
                records.append(json.loads(line))
    if not records:
        print(f"No records found in {path}")
        sys.exit(1)
    print(f"Loaded {len(records)} training examples")
    return records


def write_mlx_dataset(records: list[dict], out_dir: str):
    """Convert ChatML records to the format mlx-lm expects."""
    train_path = os.path.join(out_dir, "train.jsonl")
    valid_path = os.path.join(out_dir, "valid.jsonl")

    # Use 90/10 split
    split = max(1, int(len(records) * 0.9))
    train_records = records[:split]
    valid_records = records[split:] or records[:1]  # at least 1 validation example

    def to_mlx(record: dict) -> dict:
        # Support both ChatML {"messages": [...]} and Alpaca {"instruction", "input", "output"}
        if "messages" in record:
            return record
        # Convert Alpaca to ChatML
        msgs = [{"role": "system", "content": "You are Friday, an expert coding and research agent."}]
        user_content = record.get("instruction", "")
        if record.get("input"):
            user_content += "\n" + record["input"]
        msgs.append({"role": "user", "content": user_content})
        msgs.append({"role": "assistant", "content": record.get("output", "")})
        return {"messages": msgs}

    with open(train_path, "w") as f:
        for r in train_records:
            f.write(json.dumps(to_mlx(r)) + "\n")

    with open(valid_path, "w") as f:
        for r in valid_records:
            f.write(json.dumps(to_mlx(r)) + "\n")

    return train_path, valid_path


def run_lora_training(data_dir: str, adapter_dir: str, iters: int, batch_size: int):
    cmd = [
        sys.executable, "-m", "mlx_lm.lora",
        "--model", BASE_MODEL,
        "--train",
        "--data", data_dir,
        "--adapter-path", adapter_dir,
        "--iters", str(iters),
        "--batch-size", str(batch_size),
        "--num-layers", "8",
        "--learning-rate", "1e-4",
        "--steps-per-report", "50",
        "--steps-per-eval", "100",
    ]
    print(f"\n[1/3] Starting LoRA fine-tune ({iters} iters, batch {batch_size})...")
    print("This takes ~20 min on M3 Pro. Progress below:\n")
    subprocess.run(cmd, check=True)


def fuse_adapters(adapter_dir: str, fused_dir: str):
    cmd = [
        sys.executable, "-m", "mlx_lm.fuse",
        "--model", BASE_MODEL,
        "--adapter-path", adapter_dir,
        "--save-path", fused_dir,
    ]
    print("\n[2/3] Fusing LoRA adapters into base model...")
    subprocess.run(cmd, check=True)


def convert_to_gguf(fused_dir: str, output_name: str) -> str:
    gguf_path = f"./{output_name}.q4_K_M.gguf"
    cmd = [
        sys.executable, "-m", "mlx_lm.convert",
        "--hf-path", fused_dir,
        "--mlx-path", fused_dir + "-gguf",
        "--quantize",
        "--q-bits", "4",
    ]
    print(f"\n[3/3] Converting to GGUF ({gguf_path})...")
    try:
        subprocess.run(cmd, check=True)
        # Rename output to expected path
        import shutil
        src = os.path.join(fused_dir + "-gguf", "ggml-model-Q4_K_M.gguf")
        if os.path.exists(src):
            shutil.move(src, gguf_path)
    except subprocess.CalledProcessError:
        # Fallback: try llama.cpp convert script if available
        convert_script = os.path.expanduser("~/llama.cpp/convert_hf_to_gguf.py")
        if os.path.exists(convert_script):
            subprocess.run([
                sys.executable, convert_script,
                fused_dir, "--outtype", "q4_K_M", "--outfile", gguf_path,
            ], check=True)
        else:
            print("Warning: GGUF conversion failed. The fused model is at:", fused_dir)
            print("Install llama.cpp or run: pip install llama-cpp-python")
            return fused_dir
    return gguf_path


def main():
    parser = argparse.ArgumentParser(description="Fine-tune Friday's local model with MLX")
    parser.add_argument("--data", required=True, help="Path to training JSONL file")
    parser.add_argument("--output-name", default="friday-coder", help="Name for the output model")
    parser.add_argument("--iters", type=int, default=600, help="Training iterations")
    parser.add_argument("--batch-size", type=int, default=4, help="Batch size")
    args = parser.parse_args()

    check_deps()

    records = load_dataset(args.data)
    if len(records) < 10:
        print(f"Warning: only {len(records)} training examples — model may not improve much.")
        print("Tip: collect more successful task runs before fine-tuning.")

    with tempfile.TemporaryDirectory(prefix="friday-ft-") as tmpdir:
        data_dir = os.path.join(tmpdir, "data")
        os.makedirs(data_dir)
        write_mlx_dataset(records, data_dir)

        adapter_dir = os.path.join(tmpdir, "adapters")
        fused_dir = os.path.join(tmpdir, "fused")

        run_lora_training(data_dir, adapter_dir, args.iters, args.batch_size)
        fuse_adapters(adapter_dir, fused_dir)
        output_path = convert_to_gguf(fused_dir, args.output_name)

    print(f"\n✅ Fine-tuning complete!")
    print(f"GGUF_PATH={output_path}")  # Go caller parses this line
    print(f"\nTo import manually: ollama create {args.output_name}:latest -f <Modelfile>")


if __name__ == "__main__":
    main()
