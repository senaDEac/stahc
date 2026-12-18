#!/bin/bash
clear

echo -e "  \033[1;31m============================================\033[0m"
echo -e "  \033[1;31mdel-img.sh - Remover imagens (menos SVG)\033[0m"
echo -e "  \033[1;31m============================================\033[0m"
echo ""

DIR="${1:-.}"

# Contar arquivos de imagem (sem SVG)
COUNT=$(find "$DIR" -type f \( \
    -iname "*.png" -o -iname "*.jpg" -o -iname "*.jpeg" -o -iname "*.ico" -o \
    -iname "*.bmp" -o -iname "*.gif" -o -iname "*.webp" -o -iname "*.avif" -o \
    -iname "*.tiff" -o -iname "*.tif" -o -iname "*.tga" -o -iname "*.xpm" -o \
    -iname "*.pnm" -o -iname "*.pgm" -o -iname "*.ppm" -o -iname "*.bpg" \
\) | wc -l)

if [ "$COUNT" -eq 0 ]; then
    echo -e "  \033[1;33mNenhum arquivo de imagem encontrado.\033[0m"
    exit 0
fi

echo -e "  \033[1;33mEncontrados: $COUNT arquivos de imagem\033[0m"
echo -e "  \033[1;33mFormatos: PNG JPG JPEG ICO BMP GIF WEBP AVIF TIFF TGA XPM PNM PGM PPM BPG\033[0m"
echo ""

read -p "  Remover todos? (s/N): " CONFIRM
if [[ "$CONFIRM" != "s" && "$CONFIRM" != "S" ]]; then
    echo -e "  \033[1;33mCancelado.\033[0m"
    exit 0
fi

echo ""
echo -e "  \033[1;31mRemovendo...\033[0m"

find "$DIR" -type f \( \
    -iname "*.png" -o -iname "*.jpg" -o -iname "*.jpeg" -o -iname "*.ico" -o \
    -iname "*.bmp" -o -iname "*.gif" -o -iname "*.webp" -o -iname "*.avif" -o \
    -iname "*.tiff" -o -iname "*.tif" -o -iname "*.tga" -o -iname "*.xpm" -o \
    -iname "*.pnm" -o -iname "*.pgm" -o -iname "*.ppm" -o -iname "*.bpg" \
\) -exec rm -f {} \;

echo -e "  \033[1;32mRemovidos: $COUNT arquivos\033[0m"
echo ""
