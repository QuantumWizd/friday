#!/usr/bin/env python3
"""
generate_brd.py — called by the Go voice assistant when the user says
"conclude and generate BRD". Reads a transcript JSON file and generates
a Word BRD document.

Usage:
    python3 generate_brd.py --project MyProject --transcript /tmp/planning-MyProject.json
"""

import argparse
import json
import sys
from pathlib import Path

# Add the project root to sys.path so we can import modules
sys.path.insert(0, str(Path(__file__).parent))

from modules.config import PROJECTS_DIR
from modules.transcript import Transcript, Turn
from modules.brd_generator import BRDGenerator


def main():
    parser = argparse.ArgumentParser(description="Generate BRD from planning transcript")
    parser.add_argument("--project",    required=True, help="Project name")
    parser.add_argument("--transcript", required=True, help="Path to transcript JSON file")
    args = parser.parse_args()

    # Load transcript from JSON file written by Go
    transcript_path = Path(args.transcript)
    if not transcript_path.exists():
        print(f"Error: transcript file not found: {transcript_path}", file=sys.stderr)
        sys.exit(1)

    raw = json.loads(transcript_path.read_text())

    # Create project directory
    project_dir = PROJECTS_DIR / args.project.replace(" ", "_")
    project_dir.mkdir(parents=True, exist_ok=True)

    # Rebuild a Transcript object from the raw turns
    transcript = Transcript(project_dir)
    for entry in raw:
        speaker = entry.get("speaker", "User")
        text    = entry.get("text", "").strip()
        if text:
            transcript.add(speaker, text)

    # Generate BRD
    generator = BRDGenerator(project_dir)
    doc_path  = generator.generate(transcript, args.project)

    print(f"BRD_PATH={doc_path}")
    print(f"SUCCESS: BRD saved to {doc_path}")


if __name__ == "__main__":
    main()
