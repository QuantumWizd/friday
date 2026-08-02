#!/usr/bin/env bash
# Copies the canonical BRD-generation files from friday-planner/ into the
# vendored voice-research-assistant/friday-planner-brd/ subset that Railway
# actually builds. Run this after touching any file it lists whenever you've
# changed friday-planner/'s BRD pipeline, then commit both sides together.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
source scripts/brd-vendor-files.sh

for f in "${BRD_VENDOR_FILES[@]}"; do
  src="$BRD_SRC_DIR/$f"
  dst="$BRD_DST_DIR/$f"
  mkdir -p "$(dirname "$dst")"
  cp "$src" "$dst"
  echo "synced $f"
done

echo "Done. Review with 'git diff $BRD_DST_DIR' and commit both sides together."
