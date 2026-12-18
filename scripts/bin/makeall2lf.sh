#!/bin/bash
# Converte arquivos de texto com CRLF para LF em toda a arvore do repo.
# Exclui arquivos binarios e scripts Windows (.bat, .exe, etc).

set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

# extensoes que nunca devem ser convertidas (binarios e scripts/arquivos Windows,
# que podem exigir CRLF para funcionar no Windows)
EXCLUDE_RE='\.(bat|cmd|exe|dll|msi|com|scr|pif|vbs|vbe|js|jse|wsf|wsh|ps1|psm1|reg|rdp|inf|url|apk|jar|so|o|a|lib|bin|dat|zip|gz|tgz|bz2|xz|7z|rar|tar|png|jpe?g|gif|bmp|ico|webp|svg|mp3|mp4|mkv|avi|wav|ogg|flac|pdf|docx?|xlsx?|pptx?|woff2?|ttf|eot|db|sqlite3?|class|pyc|iso|img|dmg)$'

CONVERTED=0
SKIPPED=0

while IFS= read -r -d '' f; do
    # pula extensoes excluidas (case-insensitive: .BAT, .Ps1 etc tambem)
    if [[ "${f,,}" =~ $EXCLUDE_RE ]]; then
        SKIPPED=$((SKIPPED+1))
        continue
    fi

    # pula binarios, UTF-16/32 (contem NUL) e nao-texto
    if LC_ALL=C grep -q $'\x00' "$f" 2>/dev/null; then
        continue
    fi
    if ! file --mime "$f" | grep -q 'text/'; then
        continue
    fi

    # so considera se tiver CRLF
    if grep -qP '\r$' "$f" 2>/dev/null; then
        sed -i 's/\r$//' "$f"
        echo "convertido: $f"
        CONVERTED=$((CONVERTED+1))
    fi
done < <(find . -type f -not -path './.git/*' -print0)

echo "---"
echo "$CONVERTED arquivo(s) convertido(s), $SKIPPED arquivo(s) ignorado(s) por extensao."
