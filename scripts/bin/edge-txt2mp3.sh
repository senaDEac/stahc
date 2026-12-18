#!/usr/bin/env bash
set -euo pipefail

src="${1:?uso: $0 <arquivo.txt>}"
[ -f "$src" ] || { echo "arquivo nao encontrado: $src" >&2; exit 1; }

edge_tts="${EDGE_TTS:-$HOME/.local/share/edge-tts-venv/bin/edge-tts}"
if [ ! -x "$edge_tts" ]; then
  edge_tts="$(command -v edge-tts || true)"
fi
[ -n "$edge_tts" ] || { echo "edge-tts nao instalado" >&2; exit 1; }

dir="$(cd "$(dirname "$src")" && pwd)"
name="$(basename "$src")"
base="${name%.txt}"
[ "$base" = "$name" ] && base="${name%.*}"
[ -n "$base" ] || base="audio"
out="$dir/$base.mp3"

# "$edge_tts" --voice "${EDGE_VOICE:-pt-BR-FranciscaNeural}" --file "$src" --write-media "$out"
# "$edge_tts" --voice "${EDGE_VOICE:-pt-BR-AntonioNeural}" --file "$src" --write-media "$out"
"$edge_tts" --voice "${EDGE_VOICE:-pt-BR-ThalitaMultilingualNeural}" --file "$src" --write-media "$out"
echo "$out"
