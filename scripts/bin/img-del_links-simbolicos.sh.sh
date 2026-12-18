#!/bin/bash
clear

ICONS_DIR="${1:-.}"

echo "============================================"
echo "del_links-simbolicos.sh - Apagar symlinks"
echo "============================================"
echo ""
echo "Diretorio: $ICONS_DIR"
echo ""

COUNT=0

find "$ICONS_DIR" -type l -print0 | while IFS= read -r -d $'\0' link; do
    rm -f "$link"
    echo "Removido: $link"
    COUNT=$((COUNT + 1))
done

echo ""
echo "============================================"
echo "TERMINEI! Links removidos: $COUNT"
echo "============================================"
