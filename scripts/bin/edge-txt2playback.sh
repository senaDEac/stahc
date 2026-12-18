#!/usr/bin/env bash
set -euo pipefail

file="${1:?uso: $0 <arquivo.txt>}"
[ -f "$file" ] || { echo "arquivo nao encontrado: $file" >&2; exit 1; }

edge="${EDGE_PLAYBACK:-$HOME/.local/share/edge-tts-venv/bin/edge-playback}"
if [ ! -x "$edge" ]; then
  edge="$(command -v edge-playback || true)"
fi
[ -n "$edge" ] || { echo "edge-playback nao instalado" >&2; exit 1; }

exec "$edge" --voice "${EDGE_VOICE:-pt-BR-FranciscaNeural}" --file "$file"
