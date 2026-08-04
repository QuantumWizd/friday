#!/usr/bin/env bash
# Canonical list of files vendored from friday-planner/ into
# voice-research-assistant/friday-planner-brd/ for the Railway build (which
# needs a self-contained Docker context and can't reach ../friday-planner/).
#
# Deliberately excludes modules/planner_agent.py, modules/voice_input.py and
# modules/voice_output.py — those pull in groq/sounddevice and are only
# needed for the interactive CLI planner, not standalone BRD generation.
#
# Sourced by sync-brd-vendor.sh and check-brd-vendor-drift.sh so the two
# scripts can never disagree about what's supposed to be in sync.

BRD_VENDOR_FILES=(
  "modules/config.py"
  "modules/transcript.py"
  "modules/brd_generator.py"
  "modules/gemma_client.py"
  "modules/__init__.py"
  "generate_brd.py"
  "requirements-brd.txt"
)

BRD_SRC_DIR="friday-planner"
BRD_DST_DIR="voice-research-assistant/friday-planner-brd"
