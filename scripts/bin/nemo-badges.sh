#!/bin/bash
# nemo-badges.sh - Aplica emblems (badges) em pastas montadas no Nemo
# Uso: nemo-badges.sh [--apply|--remove|--status]
# Pastas: /home/sena (bind mount), /mnt/gdrive (rclone)
#
# Emblemas disponiveis:
#   emblem-symbolic-link  (link/atalho)
#   emblem-system         (sistema)
#   emblem-favorite       (favorito)
#   emblem-important      (importante)
#   emblem-readonly       (somente leitura)
#   emblem-documents      (documentos)
#   emblem-downloads      (downloads)
#   emblem-photos         (fotos)
#   emblem-videos         (videos)
#   emblem-mail           (email)

set -euo pipefail

# === CONFIG ===
# Mapa: pasta -> emblemas (separados por virgula)
declare -A BADGES=(
    ["/home/sena"]="emblem-symbolic-link"
    ["/mnt/gdrive"]="emblem-symbolic-link"
)

LOG="/tmp/nemo-badges.log"

log() {
    echo "[$(date '+%Y-%m-%d %H:%M:%S')] $*" | tee -a "$LOG"
}

apply_badges() {
    local count=0
    local errors=0

    for path in "${!BADGES[@]}"; do
        local emblem="${BADGES[$path]}"

        if [[ ! -d "$path" ]]; then
            log "SKIP: $path nao existe"
            ((errors++))
            continue
        fi

        # Montar como array JSON
        local emblems_json="[\"$emblem\"]"

        if gio set "file://$path" metadata::emblems "$emblems_json" 2>/dev/null; then
            log "OK: $path -> $emblem"
            ((count++))
        else
            log "ERRO: falha ao aplicar emblem em $path"
            ((errors++))
        fi
    done

    log "Resumo: $count aplicados, $errors erros"
    return $errors
}

remove_badges() {
    local count=0

    for path in "${!BADGES[@]}"; do
        if [[ -d "$path" ]]; then
            if gio set "file://$path" metadata::emblems '[]' 2>/dev/null; then
                log "REMOVIDO: $path"
                ((count++))
            fi
        fi
    done

    log "Removidos emblems de $count pastas"
}

show_status() {
    echo "=== Status dos emblems ==="
    for path in "${!BADGES[@]}"; do
        if [[ -d "$path" ]]; then
            local current
            current=$(gio info --attributes=metadata::emblems "file://$path" 2>/dev/null | grep "metadata::emblems:" | awk -F': ' '{print $2}')
            echo "  $path -> esperado: ${BADGES[$path]} | atual: ${current:-nenhum}"
        else
            echo "  $path -> PASTA NAO EXISTE"
        fi
    done
}

case "${1:---apply}" in
    --apply|-a)
        log "Aplicando emblems..."
        apply_badges
        ;;
    --remove|-r)
        log "Removendo emblems..."
        remove_badges
        ;;
    --status|-s)
        show_status
        ;;
    --help|-h)
        echo "Uso: $(basename "$0") [--apply|--remove|--status]"
        echo ""
        echo "  --apply   Aplica emblems nas pastas configuradas (padrao)"
        echo "  --remove  Remove todos os emblems"
        echo "  --status  Mostra status atual dos emblems"
        echo ""
        echo "Pastas configuradas:"
        for path in "${!BADGES[@]}"; do
            echo "  $path -> ${BADGES[$path]}"
        done
        ;;
    *)
        echo "Opcao invalida: $1"
        echo "Use --help para ver opcoes"
        exit 1
        ;;
esac
