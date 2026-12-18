#!/bin/bash
set -euo pipefail

BKPS="/mnt/Dados/home/bkps"

PASTA=$(find "$BKPS" -mindepth 1 -maxdepth 1 -type d \
    -name 'bkp-painel-cinnamon-*' -printf '%f\n' |
    sort -r | head -n 1)

[ -n "$PASTA" ] || {
    echo "ERRO: backup do painel nao encontrado."
    exit 1
}

PASTA="$BKPS/$PASTA"

for ARQ in cinnamon.dconf applets.txt; do
    [ -f "$PASTA/$ARQ" ] || {
        echo "ERRO: $ARQ nao encontrado."
        exit 1
    }
done

get_entry() {
    python3 - "$1" "$2" <<'PY'
import re
import sys

with open(sys.argv[1], encoding="utf-8") as f:
    data = f.read()

uuid = sys.argv[2]

for item in re.findall(r"""['"]([^'"]+)['"]""", data):
    if uuid in item and item.rsplit(":", 1)[-1].isdigit():
        print(item)
        break
PY
}

MENU_ENTRY=$(get_entry "$PASTA/applets.txt" "menu@cinnamon.org")
CLOCK_ENTRY=$(get_entry "$PASTA/applets.txt" "calendar@cinnamon.org")

[ -n "$MENU_ENTRY" ] || {
    echo "ERRO: menu nao consta no backup do painel."
    exit 1
}

[ -n "$CLOCK_ENTRY" ] || {
    echo "ERRO: relogio nao consta no backup do painel."
    exit 1
}

MENU_ID="${MENU_ENTRY##*:}"
CLOCK_ID="${CLOCK_ENTRY##*:}"

MENU=$(find "$BKPS" -maxdepth 1 -type f \
    -name 'menu-iniciar-cinnamon-*.json' -printf '%f\n' |
    sort -r | head -n 1)

CLOCK=$(find "$BKPS" -maxdepth 1 -type f \
    -name 'relogio-dos-icons-cinnamon-*.json' -printf '%f\n' |
    sort -r | head -n 1)

# Localiza a configuracao mais recente guardada no backup completo
get_backup_config() {
    local UUID="$1" ID="$2" RESULT
    local DIR1="$PASTA/configs/xdg-spices/$UUID"
    local DIR2="$PASTA/configs/legacy/$UUID"

    RESULT=$(find "$DIR1" "$DIR2" -maxdepth 1 \
        -type f -name "$ID.json" -printf '%T@ %p\n' 2>/dev/null |
        sort -nr | head -n 1)

    if [ -z "$RESULT" ]; then
        RESULT=$(find "$DIR1" "$DIR2" -maxdepth 1 \
            -type f -name '*.json' ! -name 'settings-schema.json' \
            -printf '%T@ %p\n' 2>/dev/null |
            sort -nr | head -n 1)
    fi

    [ -n "$RESULT" ] && printf '%s\n' "${RESULT#* }"
}

MENU_SRC=$(get_backup_config "menu@cinnamon.org" "$MENU_ID" || true)
CLOCK_SRC=$(get_backup_config "calendar@cinnamon.org" "$CLOCK_ID" || true)

# Usa o JSON externo se nao houver configuracao no backup completo
if [ -z "$MENU_SRC" ] && [ -n "$MENU" ]; then
    MENU_SRC="$BKPS/$MENU"
fi

if [ -z "$CLOCK_SRC" ] && [ -n "$CLOCK" ]; then
    CLOCK_SRC="$BKPS/$CLOCK"
fi

[ -n "$MENU_SRC" ] && [ -f "$MENU_SRC" ] || {
    echo "ERRO: JSON do menu nao encontrado."
    exit 1
}

[ -n "$CLOCK_SRC" ] && [ -f "$CLOCK_SRC" ] || {
    echo "ERRO: JSON do relogio nao encontrado."
    exit 1
}

python3 -m json.tool "$MENU_SRC" >/dev/null
python3 -m json.tool "$CLOCK_SRC" >/dev/null

# Restaura primeiro todos os arquivos de configuracao
mkdir -p "$HOME/.config/cinnamon/spices"
mkdir -p "$HOME/.cinnamon/configs"

if [ -d "$PASTA/configs/xdg-spices" ]; then
    cp -a "$PASTA/configs/xdg-spices/." \
        "$HOME/.config/cinnamon/spices/"
fi

if [ -d "$PASTA/configs/legacy" ]; then
    cp -a "$PASTA/configs/legacy/." \
        "$HOME/.cinnamon/configs/"
fi

# Instala os JSON antes de ativar novamente o painel
for DIR in \
    "$HOME/.config/cinnamon/spices" \
    "$HOME/.cinnamon/configs"; do

    mkdir -p "$DIR/menu@cinnamon.org"
    mkdir -p "$DIR/calendar@cinnamon.org"

    cp "$MENU_SRC" \
        "$DIR/menu@cinnamon.org/$MENU_ID.json"

    cp "$CLOCK_SRC" \
        "$DIR/calendar@cinnamon.org/$CLOCK_ID.json"
done

# Restaura por ultimo o painel e suas instancias
dconf load /org/cinnamon/ < "$PASTA/cinnamon.dconf"

echo "Painel, menu e relogio restaurados."
echo "Reiniciando o Cinnamon para carregar as configuracoes..."

if pgrep -x cinnamon >/dev/null 2>&1; then
    nohup cinnamon --replace \
        > "$HOME/cinnamon-restauracao.log" 2>&1 &
else
    echo "Encerre a sessao e entre novamente no Cinnamon."
fi

echo "Restauracao concluida."
