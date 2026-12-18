#!/bin/bash
# yt-cookies-import2.sh - Importa cookies direto do navegador (Linux) para o yt.json
# Uso: yt-cookies-import2.sh [navegador]   (padrao: brave)
# Extrai os cookies do perfil via yt-dlp e grava no campo COOKIES do yt.json.
# O navegador precisa estar fechado para acesso ao banco de cookies.
# Equivalente direto do yt-cookies-import.sh, sem precisar de cookies.txt.

DIR="$(cd "$(dirname "$0")" && pwd)"
JSON="$DIR/yt.json"
BROWSER="${1:-brave}"

command -v python3 >/dev/null 2>&1 || { echo "Erro: python3 nao encontrado."; exit 1; }
python3 -c "import yt_dlp.cookies" 2>/dev/null || { echo "Erro: modulo yt_dlp.cookies indisponivel (yt-dlp python)."; exit 1; }
command -v jq >/dev/null 2>&1 || { echo "Erro: jq nao encontrado no PATH."; exit 1; }
[ -f "$JSON" ] || { echo "Erro: $JSON nao encontrado."; exit 1; }

CKTMP=$(mktemp)
trap 'rm -f "$CKTMP"' EXIT

if ! python3 - "$BROWSER" "$CKTMP" <<'EOF'
import sys
import yt_dlp.cookies as c
cj = c.extract_cookies_from_browser(sys.argv[1])
n = len(list(cj))
if n == 0:
    sys.exit("Nenhum cookie extraido - navegador fechado? perfil correto?")
cj.save(sys.argv[2], ignore_discard=True, ignore_expires=True)
print(f"{n} cookies extraidos de '{sys.argv[1]}'", file=sys.stderr)
EOF
then
  echo "Erro ao importar cookies de '$BROWSER'."
  exit 1
fi

# Remove BOM, atualiza COOKIES e grava de volta (sem BOM)
TMP=$(mktemp)
sed '1s/^\xEF\xBB\xBF//' "$JSON" | jq --rawfile c "$CKTMP" '.COOKIES = $c' > "$TMP" || {
  echo "Erro ao gravar cookies em $JSON"
  exit 1
}
mv "$TMP" "$JSON"

echo "Cookies importados de '$BROWSER' para $JSON"
