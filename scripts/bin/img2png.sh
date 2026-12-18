#!/bin/bash
clear

source /mnt/UnoServer/scripts/bin/colorific.sh

MAX_JOBS="${CONV_JOBS:-$(nproc)}"

echoc "REDB" "
============================================

conv-img2png.sh - Conversor de imagens para PNG ($MAX_JOBS processos paralelos)

============================================
"

export GTK_MODULES=""

# Extensões de imagem suportadas (PNG excluído — é o formato de saída)
IMG_EXTS=( -iname "*.jpg" -o -iname "*.jpeg" -o -iname "*.ico"
           -o -iname "*.bmp" -o -iname "*.gif" -o -iname "*.webp" -o -iname "*.avif"
           -o -iname "*.tiff" -o -iname "*.tif" -o -iname "*.tga" -o -iname "*.xpm"
           -o -iname "*.pnm" -o -iname "*.pgm" -o -iname "*.ppm" -o -iname "*.bpg"
           -o -iname "*.svg" )

DIR="${1:-.}"
COUNT=$(find "$DIR" -type f \( "${IMG_EXTS[@]}" \) | wc -l)

if [ "$COUNT" -eq 0 ]; then
    echo -e "  \033[1;33mNenhum arquivo de imagem encontrado.\033[0m"
    echo -e "  \033[1;33mFormatos: PNG JPG JPEG ICO BMP GIF WEBP AVIF TIFF TGA XPM PNM PGM PPM BPG (SVG excluído — saída)\033[0m"
    exit 0
fi

PROGRESS_FILE=$(mktemp)
echo "0" > "$PROGRESS_FILE"

LOCK_FILE=$(mktemp)

SLOT_FILE=$(mktemp)
echo "0" > "$SLOT_FILE"
SLOT_LOCK=$(mktemp)

FILELIST=$(mktemp)
find "$DIR" -type f \( "${IMG_EXTS[@]}" \) > "$FILELIST"

echo ""
echo -e "  \033[1;31m============================================\033[0m"
echo -e "  \033[1;31mconv-img2png.sh - Conversor de imagens para PNG\033[0m"
echo -e "  \033[1;31m============================================\033[0m"
echo ""
echo ""
echo ""

ORIG_ROW=$(($(tput lines) - 5))

cleanup() {
    kill "$MONITOR_PID" 2>/dev/null
    rm -f "$PROGRESS_FILE" "$LOCK_FILE" "$FILELIST" "$SLOT_FILE" "$SLOT_LOCK"
    echo -ne "\033[${ORIG_ROW};1H\033[2K"
    echo -ne "\033[$((${ORIG_ROW}+1));1H\033[2K"
    echo -ne "\033[$((${ORIG_ROW}+2));1H\033[2K"
    echo -ne "\033[?25h"
}

trap 'cleanup; exit' INT TERM
trap cleanup EXIT

increment_progress() {
    (
        flock 9
        echo $(( $(cat "$PROGRESS_FILE") + 1 )) > "$PROGRESS_FILE"
    ) 9>"$LOCK_FILE"
}

acquire_slot() {
    while true; do
        flock "$SLOT_LOCK" -c "
            c=\$(cat '$SLOT_FILE')
            if [ \"\$c\" -lt $MAX_JOBS ]; then
                echo \$(( c + 1 )) > '$SLOT_FILE'
                exit 0
            fi
            exit 1
        " && return
        sleep 0.1
    done
}

release_slot() {
    flock "$SLOT_LOCK" -c "echo \$(( \$(cat '$SLOT_FILE') - 1 )) > '$SLOT_FILE'"
}

convert_one() {
    local img="$1"
    local base="${img%.*}"
    local png="${base}.png"
    if [ -f "$png" ] && [ "$png" -nt "$img" ]; then
        increment_progress
        return 0
    fi
    inkscape "$img" --export-filename="$png" </dev/null &>/dev/null || true
    increment_progress
}

(
    trap 'exit' INT TERM
    while true; do
        DONE=$(cat "$PROGRESS_FILE" 2>/dev/null)
        DONE=${DONE:-0}
        if [[ "$DONE" =~ ^[0-9]+$ ]] && [ "$DONE" -gt 0 ] && [ -f "$FILELIST" ]; then
            LAST=$(sed -n "${DONE}p" "$FILELIST")
            LAST_BASE="${LAST%.*}"
            LAST_PNG="${LAST_BASE}.png"
        else
            LAST="aguardando..."
            LAST_PNG=""
        fi
        echo -ne "\033[${ORIG_ROW};1H\033[2K"
        echo -e "  \033[1;32mConvertendo: $LAST\033[0m"
        echo -ne "\033[$((${ORIG_ROW}+1));1H\033[2K"
        echo -e "  \033[1;32mPara:        $LAST_PNG\033[0m"
        echo -ne "\033[$((${ORIG_ROW}+2));1H\033[2K"
        echo -e "  \033[1;33mProgresso:   $DONE / $COUNT\033[0m"
        sleep 0.3
    done
) &
MONITOR_PID=$!
disown "$MONITOR_PID" 2>/dev/null

while IFS= read -r img; do
    acquire_slot
    (
        trap release_slot EXIT
        convert_one "$img"
    ) &
done < "$FILELIST"

wait

kill "$MONITOR_PID" 2>/dev/null

echo -ne "\033[$((${ORIG_ROW}));1H\033[2K"
echo -ne "\033[$((${ORIG_ROW}+1));1H\033[2K"
echo -ne "\033[$((${ORIG_ROW}+2));1H\033[2K"

echo -ne "\033[$((${ORIG_ROW}+4));1H\033[2K"
echo -e "  \033[1;36m============================================\033[0m"
echo -ne "\033[$((${ORIG_ROW}+5));1H\033[2K"
echo -e "  \033[1;36m          TERMINEI! ($COUNT arquivos)\033[0m"
echo -ne "\033[$((${ORIG_ROW}+6));1H\033[2K"
echo -e "  \033[1;36m============================================\033[0m"
echo ""
