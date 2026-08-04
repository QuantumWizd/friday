#!/usr/bin/env bash
# Fails (exit 1) if voice-research-assistant/friday-planner-brd/ has drifted
# from the canonical friday-planner/ files it was vendored from. Wired in as
# a pre-commit hook (see githooks/pre-commit) so a divergence gets caught
# before it's committed, not discovered later as a confusing prod/dev split.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
source scripts/brd-vendor-files.sh

drifted=0
for f in "${BRD_VENDOR_FILES[@]}"; do
  src="$BRD_SRC_DIR/$f"
  dst="$BRD_DST_DIR/$f"
  if [ ! -f "$dst" ]; then
    echo "MISSING: $dst (expected, vendored from $src)"
    drifted=1
  elif ! diff -q "$src" "$dst" >/dev/null 2>&1; then
    echo "DRIFTED: $dst no longer matches $src"
    drifted=1
  fi
done

if [ "$drifted" -ne 0 ]; then
  echo ""
  echo "friday-planner-brd/ is out of sync with friday-planner/."
  echo "Run: scripts/sync-brd-vendor.sh"
  exit 1
fi

echo "friday-planner-brd/ is in sync with friday-planner/."
