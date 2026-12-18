#!/bin/bash
set -euo pipefail

BKPS="/mnt/Dados/home/bkps"
DATA=$(date +%Y%m%d-%H%M%S)
DESTINO="$BKPS/bkp-painel-cinnamon-$DATA"

mkdir -p "$DESTINO"

get_entry() {
    local UUID="$1" ENTRY
    while IFS= read -r ENTRY; do
        if [[ "$ENTRY" == *"$UUID:"* ]] &&
           [[ "${ENTRY##*:}" =~ ^[0-9]+$ ]]; then
            printf '%s\n' "$ENTRY"
            return 0
        fi
    done < <(dconf read /org/cinnamon/enabled-applets 2>/dev/null | tr "'" '\n')
    return 1
}

get_config() {
    local UUID="$1" ID="$2" DIR
    for DIR in \
        "$HOME/.config/cinnamon/spices/$UUID" \
        "$HOME/.cinnamon/configs/$UUID"; do
        if [ -f "$DIR/$ID.json" ]; then
            printf '%s\n' "$DIR/$ID.json"
            return 0
        fi
    done
    return 1
}

# Salva todas as configuracoes do Cinnamon
dconf dump /org/cinnamon/ > "$DESTINO/cinnamon.dconf"
gsettings list-recursively org.cinnamon > "$DESTINO/gsettings.txt"
dconf read /org/cinnamon/enabled-applets > "$DESTINO/applets.txt"
dconf read /org/cinnamon/panels-enabled > "$DESTINO/paineis.txt"
dconf read /org/cinnamon/panel-launchers > "$DESTINO/lancadores.txt"

# Salva as configuracoes de todos os applets e spices
if [ -d "$HOME/.config/cinnamon/spices" ]; then
    mkdir -p "$DESTINO/configs/xdg-spices"
    cp -a "$HOME/.config/cinnamon/spices/." "$DESTINO/configs/xdg-spices/"
fi

if [ -d "$HOME/.cinnamon/configs" ]; then
    mkdir -p "$DESTINO/configs/legacy"
    cp -a "$HOME/.cinnamon/configs/." "$DESTINO/configs/legacy/"
fi

# Registra os applets instalados
find "$HOME/.local/share/cinnamon/applets" \
    -maxdepth 2 -type f -name metadata.json \
    -print > "$DESTINO/applets-instalados.txt" 2>/dev/null || true

# Salva o menu iniciar
ENTRY=$(get_entry "menu@cinnamon.org") || {
    echo "ERRO: menu iniciar nao encontrado."
    exit 1
}
ID="${ENTRY##*:}"
CONFIG=$(get_config "menu@cinnamon.org" "$ID") || {
    echo "ERRO: configuracao do menu nao encontrada."
    exit 1
}
python3 -m json.tool "$CONFIG" >/dev/null
cp "$CONFIG" "$BKPS/menu-iniciar-cinnamon-$DATA.json"

# Salva o relogio e calendario
ENTRY=$(get_entry "calendar@cinnamon.org") || {
    echo "ERRO: relogio nao encontrado."
    exit 1
}
ID="${ENTRY##*:}"
CONFIG=$(get_config "calendar@cinnamon.org" "$ID") || {
    echo "ERRO: configuracao do relogio nao encontrada."
    exit 1
}
python3 -m json.tool "$CONFIG" >/dev/null
cp "$CONFIG" "$BKPS/relogio-dos-icons-cinnamon-$DATA.json"

echo "Backup completo concluido:"
echo "$DESTINO"
echo "Menu e relogio salvos em $BKPS"
