#!/usr/bin/env bash
# CyberStrikeAI Offline Asset Integrity Manifest Generator & Verifier
# Usage:
#   ./scripts/offline-manifest.sh generate [output_file]
#   ./scripts/offline-manifest.sh verify   [manifest_file]
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

MODE="${1:-generate}"
MANIFEST="${2:-$ROOT_DIR/offline-manifest.sha256}"

hash_cmd() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$@"
  else
    shasum -a 256 "$@"
  fi
}

verify_cmd() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum -c "$1"
  else
    shasum -a 256 -c "$1"
  fi
}

TARGET_DIRS=(
  "agents"
  "roles"
  "skills"
  "tools"
  "web/static/i18n"
  "browser-extension"
)

case "$MODE" in
  generate)
    tmp_file="$(mktemp)"
    trap 'rm -f "$tmp_file"' EXIT
    for dir in "${TARGET_DIRS[@]}"; do
      if [ -d "$dir" ]; then
        find "$dir" -type f ! -name '.DS_Store' | LC_ALL=C sort | while IFS= read -r f; do
          hash_cmd "$f"
        done >> "$tmp_file"
      fi
    done
    mv "$tmp_file" "$MANIFEST"
    echo "[offline-manifest] Generated SHA-256 manifest at $MANIFEST ($(wc -l < "$MANIFEST" | tr -d ' ') files)"
    ;;
  verify)
    if [ ! -f "$MANIFEST" ]; then
      echo "[offline-manifest] Error: manifest not found: $MANIFEST" >&2
      exit 1
    fi
    verify_cmd "$MANIFEST"
    echo "[offline-manifest] All offline assets verified cleanly."
    ;;
  *)
    echo "Usage: $0 {generate|verify} [manifest_path]" >&2
    exit 2
    ;;
esac
