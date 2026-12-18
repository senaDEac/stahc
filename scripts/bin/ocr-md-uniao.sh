#!/bin/bash
# ocr-md-uniao.sh — Une todos os *.raw.md de um diretorio num unico .md
# Ignora a primeira linha de cada arquivo (titulo "# RAW: arquivo.jpeg")
#
# Uso: ocr-md-uniao.sh [diretorio] [saida.md]
#   diretorio : pasta com os *.raw.md (padrao: atual)
#   saida.md  : arquivo de saida (padrao: <diretorio>/00.md)

DIR="${1:-.}"
DIR="${DIR%/}"
OUT="${2:-$DIR/00.md}"

shopt -s nullglob
files=("$DIR"/*.raw.md)

if [ ${#files[@]} -eq 0 ]; then
    echo "Nenhum *.raw.md encontrado em: $DIR" >&2
    exit 1
fi

: > "$OUT"
for f in "${files[@]}"; do
    tail -n +2 "$f" >> "$OUT"
    printf '\n' >> "$OUT"
done

echo "Gerado: $OUT (${#files[@]} arquivos unidos)"
