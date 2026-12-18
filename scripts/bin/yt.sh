#!/bin/bash
# yt.sh - Download de videos/playlists via yt-dlp usando configuracao de yt.json
# Uso: yt.sh [-s|-v|-d] <url>   (-s=audio, -v=video, -d=default; padrao: d)
# Aceita video unico ou playlist (mesmo fluxo do yt.bat).

DIR="$(cd "$(dirname "$0")" && pwd)"
JSON="$DIR/yt.json"

[ -f "$JSON" ] || { echo "yt.json nao encontrado: $JSON"; exit 1; }

# Remove BOM antes de parsear
CFG=$(sed '1s/^\xEF\xBB\xBF//' "$JSON")

# Detecta plataforma (windows/linux)
case "$(uname -s)" in
  MINGW*|MSYS*|CYGWIN*) OS="windows" ;;
  *)                     OS="linux" ;;
esac

# Flags -s/-v/-d (mesmas do yt.bat); ultimo argumento e a URL
MODE="d"
URL=""
for arg in "$@"; do
  case "$arg" in
    -s) MODE="s" ;;
    -v) MODE="v" ;;
    -d) MODE="d" ;;
    *)  URL="$arg" ;;
  esac
done
[ -z "$URL" ] && { echo "Uso: $0 [-s|-v|-d] <url>"; exit 1; }

# Variante vira sufixo da chave do DOWNLOAD_PATH
case "$MODE" in
  s) VARIANT="som" ;;
  v) VARIANT="video" ;;
  *) VARIANT="" ;;
esac
KEY="$OS"
[ -n "$VARIANT" ] && KEY="$OS-$VARIANT"

OUT=$(echo "$CFG" | jq -r --arg k "$KEY" --arg o "$OS" '.DOWNLOAD_PATH[$k] // .DOWNLOAD_PATH[$o] // empty')
[ -z "$OUT" ] && { echo "DOWNLOAD_PATH nao definido para '$KEY' em yt.json"; exit 1; }
# Normaliza barras (d:\yt -> d:/yt) para funcionar em bash/yt-dlp
OUT="${OUT//\\//}"
mkdir -p "$OUT" 2>/dev/null

# Backend: yt-dlp local ou proot-distro (Termux)
if command -v yt-dlp >/dev/null 2>&1; then
  BACKEND="local"
elif command -v proot-distro >/dev/null 2>&1; then
  BACKEND="proot"
else
  echo "Erro: yt-dlp e proot-distro nao encontrados."
  exit 1
fi

# No proot (Termux), caminhos /... sao prefixados com o home do Termux,
# que dentro do proot ubuntu aparece no mesmo caminho absoluto.
if [ "$BACKEND" = "proot" ]; then
  OUT_ARG="/data/data/com.termux/files/home$OUT/%(title).10s.%(ext)s"
else
  OUT_ARG="$OUT/%(title).10s.%(ext)s"
fi

yt_dlp() {
  if [ "$BACKEND" = "local" ]; then
    yt-dlp "$@"
  else
    proot-distro login ubuntu -- /usr/local/bin/yt-dlp "$@"
  fi
}

# Argumentos de cookies (mesma prioridade do yt.bat: COOKIES > COOKIES_FILE > COOKIES_FROM_BROWSER)
ARGS=()
COOKIES=$(echo "$CFG" | jq -r '.COOKIES // ""')
COOKIE_FILE=$(echo "$CFG" | jq -r '.COOKIES_FILE // ""')
BROWSER=$(echo "$CFG" | jq -r '.COOKIES_FROM_BROWSER // ""')
COOKIE_TMP=""
if [ -n "$COOKIES" ]; then
  # Em $HOME: no Termux $HOME ja e /data/data/com.termux/files/home,
  # caminho valido tanto no bash quanto dentro do proot.
  COOKIE_TMP="$HOME/.yt-cookies-$$.txt"
  printf '%s' "$COOKIES" > "$COOKIE_TMP"
  ARGS+=(--cookies "$COOKIE_TMP")
elif [ -n "$COOKIE_FILE" ] && [ -f "$COOKIE_FILE" ]; then
  ARGS+=(--cookies "$COOKIE_FILE")
elif [ -n "$BROWSER" ]; then
  ARGS+=(--cookies-from-browser "$BROWSER")
fi
trap '[ -n "$COOKIE_TMP" ] && rm -f "$COOKIE_TMP"; [ -n "$LIST" ] && rm -f "$LIST"' EXIT

# Opcoes de formato por modo (mesmas do yt.bat)
OPTS=()
case "$MODE" in
  s) OPTS=(-x --audio-format mp3 --audio-quality 128K) ;;
  v) OPTS=(-f bestvideo) ;;
esac

# Fallback sem login (mesmo do yt.bat)
EXTRA=()

# Lista URLs (video unico retorna a propria URL; playlist retorna todas)
# Mix/radio (RD...) pode demorar na listagem - avisar o usuario
LIST=$(mktemp)
echo "Listando videos de: $URL"
if ! yt_dlp --no-warnings "${ARGS[@]}" "${EXTRA[@]}" --flat-playlist --print "%(webpage_url)s" "$URL" > "$LIST" 2>/dev/null; then
  echo "Cookies falharam; tentando sem login (youtube:player_client=web_embedded)."
  ARGS=()
  EXTRA=(--extractor-args "youtube:player_client=web_embedded")
  yt_dlp --no-warnings "${EXTRA[@]}" --flat-playlist --print "%(webpage_url)s" "$URL" > "$LIST" || {
    echo "Erro ao listar URLs de: $URL"
    exit 1
  }
fi

TOTAL=$(grep -c . "$LIST" 2>/dev/null || echo 0)
echo "$TOTAL video(s) encontrado(s)."

FOUND=""
N=0
while IFS= read -r U; do
  [ -z "$U" ] && continue
  FOUND=1
  N=$((N+1))
  echo ""
  echo "Baixando [$N/$TOTAL]: $U"
  yt_dlp --no-playlist "${ARGS[@]}" "${EXTRA[@]}" "${OPTS[@]}" -o "$OUT_ARG" "$U" || \
    echo "Falha ao baixar: $U"
done < "$LIST"

if [ -z "$FOUND" ]; then
  echo "Nenhum video encontrado para: $URL"
fi
