#!/usr/bin/env python3
"""
Prepare training datasets for fine-tuning from exported JSON data.
Splits data into train/validation sets and creates separate files per task.
"""

import json
import os
import random
from pathlib import Path
from typing import List, Dict
import argparse


def load_json(filepath: str) -> List[Dict]:
    """Load JSON file and return list of records."""
    with open(filepath, 'r') as f:
        return json.load(f)


def split_dataset(data: List[Dict], val_ratio: float = 0.1, seed: int = 42) -> tuple:
    """Split dataset into train and validation sets."""
    random.seed(seed)
    random.shuffle(data)

    val_size = int(len(data) * val_ratio)
    val_data = data[:val_size]
    train_data = data[val_size:]

    return train_data, val_data


def save_jsonl(data: List[Dict], filepath: str):
    """Save data as JSONL (one JSON object per line)."""
    with open(filepath, 'w') as f:
        for item in data:
            f.write(json.dumps(item) + '\n')


def save_json(data: List[Dict], filepath: str):
    """Save data as pretty-printed JSON."""
    with open(filepath, 'w') as f:
        json.dump(data, f, indent=2)


def merge_tasks(input_dir: str, output_file: str, format_type: str = 'alpaca'):
    """Merge all task datasets into a single training file."""
    all_data = []

    task_types = ['search_query_generation', 'summarization', 'draft_proposal']

    for task in task_types:
        filepath = os.path.join(input_dir, f"{task}_{format_type}.json")
        if os.path.exists(filepath):
            data = load_json(filepath)
            all_data.extend(data)
            print(f"Loaded {len(data)} examples from {task}")

    print(f"\nTotal examples: {len(all_data)}")
    return all_data


def create_training_files(input_dir: str, output_dir: str, val_ratio: float = 0.1,
                         format_type: str = 'alpaca', merge: bool = False):
    """
    Create training files from exported data.

    Args:
        input_dir: Directory containing exported JSON files
        output_dir: Directory to save prepared training files
        val_ratio: Ratio of data to use for validation (default 0.1)
        format_type: 'alpaca' or 'chatml'
        merge: If True, merge all tasks into single dataset
    """
    os.makedirs(output_dir, exist_ok=True)

    if merge:
        # Merge all tasks into single dataset
        all_data = merge_tasks(input_dir, None, format_type)

        if len(all_data) == 0:
            print("No data found!")
            return

        train_data, val_data = split_dataset(all_data, val_ratio)

        train_file = os.path.join(output_dir, f'train_{format_type}.jsonl')
        val_file = os.path.join(output_dir, f'val_{format_type}.jsonl')

        save_jsonl(train_data, train_file)
        save_jsonl(val_data, val_file)

        print(f"\nSaved merged dataset:")
        print(f"  Train: {train_file} ({len(train_data)} examples)")
        print(f"  Val: {val_file} ({len(val_data)} examples)")
    else:
        # Create separate datasets per task
        task_types = ['search_query_generation', 'summarization', 'draft_proposal']

        for task in task_types:
            input_file = os.path.join(input_dir, f"{task}_{format_type}.json")

            if not os.path.exists(input_file):
                print(f"Skipping {task} - file not found")
                continue

            data = load_json(input_file)

            if len(data) == 0:
                print(f"Skipping {task} - no data")
                continue

            train_data, val_data = split_dataset(data, val_ratio)

            train_file = os.path.join(output_dir, f'{task}_train.jsonl')
            val_file = os.path.join(output_dir, f'{task}_val.jsonl')

            save_jsonl(train_data, train_file)
            save_jsonl(val_data, val_file)

            print(f"\n{task}:")
            print(f"  Train: {train_file} ({len(train_data)} examples)")
            print(f"  Val: {val_file} ({len(val_data)} examples)")


def main():
    parser = argparse.ArgumentParser(description='Prepare training datasets for fine-tuning')
    parser.add_argument('--input-dir', default='./training-data',
                       help='Directory containing exported JSON files')
    parser.add_argument('--output-dir', default='./prepared-data',
                       help='Directory to save prepared training files')
    parser.add_argument('--val-ratio', type=float, default=0.1,
                       help='Ratio of data to use for validation (default: 0.1)')
    parser.add_argument('--format', choices=['alpaca', 'chatml'], default='alpaca',
                       help='Data format (default: alpaca)')
    parser.add_argument('--merge', action='store_true',
                       help='Merge all tasks into a single dataset')
    parser.add_argument('--stats', action='store_true',
                       help='Show dataset statistics')

    args = parser.parse_args()

    if args.stats:
        # Show statistics
        task_types = ['search_query_generation', 'summarization', 'draft_proposal']
        total = 0

        print("\n=== Dataset Statistics ===\n")

        for task in task_types:
            filepath = os.path.join(args.input_dir, f"{task}_{args.format}.json")
            if os.path.exists(filepath):
                data = load_json(filepath)
                print(f"{task}: {len(data)} examples")
                total += len(data)
            else:
                print(f"{task}: file not found")

        print(f"\nTotal: {total} examples")
        print(f"Validation split ({args.val_ratio*100}%): ~{int(total*args.val_ratio)} examples")
        print(f"Training split: ~{total - int(total*args.val_ratio)} examples")
    else:
        # Prepare datasets
        create_training_files(
            input_dir=args.input_dir,
            output_dir=args.output_dir,
            val_ratio=args.val_ratio,
            format_type=args.format,
            merge=args.merge
        )


if __name__ == '__main__':
    main()
