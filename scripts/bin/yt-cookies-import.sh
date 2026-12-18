#!/bin/bash
# yt-cookies-import.sh - Importa cookies.txt para o campo COOKIES do yt.json
# Uso: yt-cookies-import.sh "caminho/do/cookies.txt"
# Equivalente Linux do yt-cookies-import.bat

DIR="$(cd "$(dirname "$0")" && pwd)"
JSON="$DIR/yt.json"

if [ -z "$1" ]; then
  echo "Uso: $0 \"caminho/do/cookies.txt\""
  echo "  Exporte o cookies.txt com a extensao \"Get cookies.txt LOCALLY\" no YouTube."
  exit 1
fi

if [ ! -f "$1" ]; then
  echo "Erro: arquivo nao encontrado: $1"
  exit 1
fi

command -v jq >/dev/null 2>&1 || { echo "Erro: jq nao encontrado no PATH."; exit 1; }
[ -f "$JSON" ] || { echo "Erro: $JSON nao encontrado."; exit 1; }

# Remove BOM, atualiza COOKIES e grava de volta (sem BOM)
TMP=$(mktemp)
trap 'rm -f "$TMP"' EXIT
sed '1s/^\xEF\xBB\xBF//' "$JSON" | jq --rawfile c "$1" '.COOKIES = $c' > "$TMP" || {
  echo "Erro ao importar cookies para $JSON"
  exit 1
}
mv "$TMP" "$JSON"

echo "Cookies importados para $JSON"
