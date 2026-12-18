#!/usr/bin/env bash
set -euo pipefail
shopt -s nullglob

clear

# ============================================================
# to_scalable2.sh
# Reestrutura tema de ícones para formato scalable/
#
# Uso: ./to_scalable2.sh [caminho_do_tema]
#      Se não passar argumento, usa o diretório atual.
#
# Suporta dois formatos de tema:
# 1. AGRUPADO: TEMA/GRUPO/TAMANHO/ícone (ex: actions/16/...)
# 2. PLANO:    TEMA/TAMANHO/GRUPO/ícone (ex: 16x16/actions/...)
#
# Resultado final: TEMA/scalable/GRUPO/ícone (sem pastas de tamanho)
# ============================================================

# --- Caminho base do script (para encontrar o index.theme modelo) ---
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TEMPLATE_THEME="tescla-2001"
TEMPLATE_INDEX="/home/sena/.icons/$TEMPLATE_THEME/index.theme"

# --- 1. Definir caminho do tema ---
if [[ -n "${1:-}" ]]; then
    TEMA="$(realpath "$1")"
else
    TEMA="$(pwd)"
fi

TEMA_NAME="$(basename "$TEMA")"

#if [[ ! -f "$TEMA/index.theme" ]]; then
#    echo -e "\033[0;31m[ERRO]\033[0m index.theme não encontrado em: $TEMA"
#    exit 1
#fi

echo -e "\033[0;32m[INFO]\033[0m Tema: $TEMA ($TEMA_NAME)"

# --- 2. Array de tamanhos (menor → maior) ---
TAMANHOS=(
    8 8@2x
    10 10@2x
    12 12@2x
    16 16@2x 16@3x
    18 18@2x
    20 20@2x 20@3x
    22 22@2x 22@3x
    24 24@2x 24@3x
    25 25@2x 25@3x
    28 28@2x
    32 32@2x
    34 34@2x
    48 48@2x
    52 52@2x
    64 64@2x
    72 72@2x
    76 76@2x
    84x84
    96 96@2x
    128 128@2x
    160 160@2x
    192 192@2x
    256 256@2x
    512 512@2x
    1024 1024@2x
    # Formatos com "x" (ex: 16x16)
    8x8
    16x16 16x16@2x
    18x18 18x18@2x
    22x22 22x22@2x
    24x24 24x24@2x
    32x32 32x32@2x
    42x42
    48x48 48x48@2x
    64x64 64x64@2x
    84x84
    96x96
    128x128 128x128@2x
    symbolic-up-to-32
    symbolic@2x
    scalable scalable@2x
    scalable@2x
    MediaPlayer
    desktop
)

# --- 3. Pastas a ignorar ---
IGNORAR=("scalable" "devices (cópia)" "_temp_icons")

# --- 4. Grupos conhecidos (para detectar formato AGRUPADO) ---
KNOWN_GROUPS=(
    "actions" "applets" "categories" "emblems" "mimetypes" "preferences" "status"
    "animations" "apps" "devices" "emotes" "places" "preview" "legacy"
    "panel" "stock" "toolbar" "notifications" "cursors" "filesystems" "intl"
    "files" "mimes" "categories" "devices"
)

# --- 5. Detectar formato do tema ---
IS_GROUPED_FORMAT=0
for group_name in "${KNOWN_GROUPS[@]}"; do
    if [[ -d "$TEMA/$group_name" ]]; then
        IS_GROUPED_FORMAT=1
        break
    fi
done

# Se não encontrou grupos conhecidos, verificar se tem symbolic/ ou pastas de tamanho
if [[ $IS_GROUPED_FORMAT -eq 0 ]]; then
    HAS_SIZE_DIRS=0
    for size_name in "${TAMANHOS[@]}" "symbolic"; do
        if [[ -d "$TEMA/$size_name" ]]; then
            HAS_SIZE_DIRS=1
            break
        fi
    done
    if [[ $HAS_SIZE_DIRS -eq 0 ]]; then
        echo -e "\033[0;31m[ERRO]\033[0m Nenhum grupo ou pasta de tamanho encontrada em: $TEMA"
        exit 1
    fi
fi

echo ""

# ================================================================
# FORMATO AGRUPADO: TEMA/GRUPO/TAMANHO/ícones
# ================================================================
if [[ $IS_GROUPED_FORMAT -eq 1 ]]; then
    echo -e "\033[0;32m[INFO]\033[0m Formato detectado: AGRUPADO (TEMA/GRUPO/TAMANHO)"
    echo ""

    # --- Passo 1: Mover ícones das pastas de tamanho para a pasta do grupo ---
    echo -e "\033[0;32m[INFO]\033[0m Passo 1: Mesclando pastas de tamanho nos grupos..."
    echo ""

    for GRUPO_DIR in "$TEMA"/*/; do
        GRUPO="$(basename "$GRUPO_DIR")"

        pular=0
        for ign in "${IGNORAR[@]}"; do
            [[ "$GRUPO" == "$ign" ]] && pular=1 && break
        done
        [[ $pular -eq 1 ]] && continue
        [[ ! -d "$TEMA/$GRUPO" ]] && continue

        tem_tamanho=0
        for TAM in "${TAMANHOS[@]}"; do
            if [[ -d "$TEMA/$GRUPO/$TAM" ]]; then
                tem_tamanho=1
                break
            fi
        done

        if [[ $tem_tamanho -eq 0 ]]; then
            echo -e "  \033[1;33m$GRUPO\033[0m — sem subpastas de tamanho (já ok)"
            continue
        fi

        total=0
        for TAM in "${TAMANHOS[@]}"; do
            TAM_DIR="$TEMA/$GRUPO/$TAM"
            if [[ -d "$TAM_DIR" ]]; then
                count=$(find "$TAM_DIR" -maxdepth 1 -type f 2>/dev/null | wc -l)
                if [[ $count -gt 0 ]]; then
                    cp -f "$TAM_DIR"/* "$TEMA/$GRUPO/" 2>/dev/null || true
                    total=$((total + count))
                fi
                rm -rf "$TAM_DIR"
            fi
        done

        echo -e "  \033[0;32m$GRUPO\033[0m — $total ícones mesclados"
    done

    # --- Passo 2: Mover conteúdo de symbolic/ para a pasta do grupo ---
    echo ""
    echo -e "\033[0;32m[INFO]\033[0m Passo 2: Movendo symbolic/ para os grupos..."
    echo ""

    sym_total=0
    for GRUPO_DIR in "$TEMA"/*/; do
        GRUPO="$(basename "$GRUPO_DIR")"

        pular=0
        for ign in "${IGNORAR[@]}"; do
            [[ "$GRUPO" == "$ign" ]] && pular=1 && break
        done
        [[ $pular -eq 1 ]] && continue

        SYM_DIR="$TEMA/$GRUPO/symbolic"
        if [[ -d "$SYM_DIR" ]]; then
            count=$(find "$SYM_DIR" -maxdepth 1 -type f 2>/dev/null | wc -l)
            if [[ $count -gt 0 ]]; then
                cp -f "$SYM_DIR"/* "$TEMA/$GRUPO/" 2>/dev/null || true
                sym_total=$((sym_total + count))
                echo -e "  \033[0;32m$GRUPO\033[0m — $count ícones de symbolic/ movidos"
            fi
            rm -rf "$SYM_DIR"
        fi
    done

    # --- Passo 3: Criar scalable/ e mover pastas de grupo ---
    echo ""
    echo -e "\033[0;32m[INFO]\033[0m Passo 3: Criando scalable/ e movendo grupos..."
    echo ""

    SCALABLE="$TEMA/scalable"
    rm -rf "$SCALABLE"
    mkdir -p "$SCALABLE"

    movidos=0
    for GRUPO_DIR in "$TEMA"/*/; do
        GRUPO="$(basename "$GRUPO_DIR")"

        pular=0
        for ign in "${IGNORAR[@]}"; do
            [[ "$GRUPO" == "$ign" ]] && pular=1 && break
        done
        [[ $pular -eq 1 ]] && continue
        [[ ! -d "$TEMA/$GRUPO" ]] && continue

        mv "$TEMA/$GRUPO" "$SCALABLE/"
        echo -e "  \033[0;32m$GRUPO\033[0m → scalable/$GRUPO"
        movidos=$((movidos + 1))
    done

    # --- Passo 4: Limpar subpastas vazias dentro de scalable/ ---
    echo ""
    echo -e "\033[0;32m[INFO]\033[0m Passo 4: Limpando subpastas vazias..."
    echo ""

    limpos=0
    for GRUPO_DIR in "$SCALABLE"/*/; do
        GRUPO="$(basename "$GRUPO_DIR")"
        for TAM in "${TAMANHOS[@]}"; do
            TAM_DIR="$SCALABLE/$GRUPO/$TAM"
            if [[ -d "$TAM_DIR" ]]; then
                if [[ -z "$(ls -A "$TAM_DIR" 2>/dev/null)" ]]; then
                    rmdir "$TAM_DIR" 2>/dev/null || true
                    limpos=$((limpos + 1))
                fi
            fi
        done
    done
    echo -e "  $limpos subpastas vazias removidas"

# ================================================================
# FORMATO PLANO: TEMA/TAMANHO/GRUPO/ícones
# ================================================================
else
    echo -e "\033[0;32m[INFO]\033[0m Formato detectado: PLANO (TEMA/TAMANHO/GRUPO)"
    echo ""

    # --- Passo 1: Renomear symbolic/ para scalable/ ---
    echo -e "\033[0;32m[INFO]\033[0m Passo 1: Renomeando symbolic/ → scalable/..."
    echo ""

    SCALABLE="$TEMA/scalable"
    if [[ -d "$TEMA/symbolic" ]]; then
        if [[ -d "$SCALABLE" ]]; then
            rm -rf "$SCALABLE"
        fi
        mv "$TEMA/symbolic" "$SCALABLE"
        echo -e "  \033[0;32msymbolic/\033[0m → scalable/"
    else
        mkdir -p "$SCALABLE"
        echo -e "  \033[1;33msymbolic/ não encontrado\033[0m — criando scalable/ vazio"
    fi

    # --- Passo 2: Copiar ícones das pastas de tamanho (menor → maior) para scalable/ ---
    echo ""
    echo -e "\033[0;32m[INFO]\033[0m Passo 2: Copiando ícones das pastas de tamanho para scalable/ (menor → maior)..."
    echo ""

    total_copiado=0
    for TAM in "${TAMANHOS[@]}"; do
        TAM_DIR="$TEMA/$TAM"
        if [[ ! -d "$TAM_DIR" ]]; then
            continue
        fi

        # Para cada subpasta (grupo) dentro da pasta de tamanho
        count_tam=0
        for GRUPO_DIR in "$TAM_DIR"/*/; do
            GRUPO="$(basename "$GRUPO_DIR")"

            # Pular pastas ignoradas
            pular=0
            for ign in "${IGNORAR[@]}"; do
                [[ "$GRUPO" == "$ign" ]] && pular=1 && break
            done
            [[ $pular -eq 1 ]] && continue

            # Criar grupo em scalable/ se não existir
            mkdir -p "$SCALABLE/$GRUPO"

            # Copiar arquivos (cp -f sobrescreve = mantém maior qualidade)
            count_files=$(find "$GRUPO_DIR" -maxdepth 1 -type f 2>/dev/null | wc -l)
            if [[ $count_files -gt 0 ]]; then
                cp -f "$GRUPO_DIR"/* "$SCALABLE/$GRUPO/" 2>/dev/null || true
                count_tam=$((count_tam + count_files))
            fi
        done

        # Também copiar arquivos soltos na pasta de tamanho (fora de subpastas)
        count_root=$(find "$TAM_DIR" -maxdepth 1 -type f 2>/dev/null | wc -l)
        if [[ $count_root -gt 0 ]]; then
            cp -f "$TAM_DIR"/* "$SCALABLE/" 2>/dev/null || true
            count_tam=$((count_tam + count_root))
        fi

        if [[ $count_tam -gt 0 ]]; then
            echo -e "  \033[0;32m$TAM/\033[0m — $count_tam ícones copiados"
            total_copiado=$((total_copiado + count_tam))
        fi
    done

    # --- Passo 3: Remover pastas de tamanho originais ---
    echo ""
    echo -e "\033[0;32m[INFO]\033[0m Passo 3: Removendo pastas de tamanho originais..."
    echo ""

    removidos=0
    for TAM in "${TAMANHOS[@]}"; do
        TAM_DIR="$TEMA/$TAM"
        if [[ -d "$TAM_DIR" ]] && [[ "$TAM" != "scalable" ]] && [[ "$TAM" != "scalable@2x" ]]; then
            rm -rf "$TAM_DIR"
            echo -e "  \033[0;31mremovido:\033[0m $TAM/"
            removidos=$((removidos + 1))
        fi
    done

    # Também remover pastas que não estão na lista de tamanhos
    for ITEM in "$TEMA"/*/; do
        ITEM_NAME="$(basename "$ITEM")"
        pular=0
        for ign in "${IGNORAR[@]}"; do
            [[ "$ITEM_NAME" == "$ign" ]] && pular=1 && break
        done
        [[ $pular -eq 1 ]] && continue

        # Se não é scalable e não é um arquivo especial, remover
        if [[ "$ITEM_NAME" != "scalable" && -d "$ITEM" ]]; then
            # Verificar se parece uma pasta de tamanho (contém dígitos)
            if [[ "$ITEM_NAME" =~ ^[0-9] ]]; then
                rm -rf "$ITEM"
                echo -e "  \033[0;31mremovido:\033[0m $ITEM_NAME/"
                removidos=$((removidos + 1))
            fi
        fi
    done
    echo -e "  $removidos pastas de tamanho removidas"

    echo -e "  Total de ícones copiados para scalable/: $total_copiado"
fi

# ================================================================
# PASSO FINAL: Substituir index.theme e limpar cache
# ================================================================
echo ""
echo -e "\033[0;32m[INFO]\033[0m Passo final: Atualizando index.theme e limpando cache..."
echo ""

# Copiar index.theme do template
if [[ -f "$TEMPLATE_INDEX" ]]; then
    cp -f "$TEMPLATE_INDEX" "$TEMA/index.theme"
    echo -e "  \033[0;32mindex.theme\033[0m copiado de $TEMPLATE_THEME"

    # Ajustar o nome dentro do arquivo para ser o nome da pasta do tema
    if [[ "$TEMA_NAME" != "$TEMPLATE_THEME" ]]; then
        sed -i "s/^Name=.*/Name=$TEMA_NAME/" "$TEMA/index.theme"
        echo -e "  \033[0;32mName=\033[0m ajustado para '$TEMA_NAME'"
    fi
else
    echo -e "  \033[1;33mATENÇÃO:\033[0m Template index.theme não encontrado em: $TEMPLATE_INDEX"
    echo -e "  O index.theme atual foi mantido."
fi

# Apagar .icon-theme.cache
CACHE_FILE="$TEMA/.icon-theme.cache"
if [[ -f "$CACHE_FILE" ]]; then
    rm -f "$CACHE_FILE"
    echo -e "  \033[0;31m.removido:\033[0m .icon-theme.cache"
else
    echo -e "  \033[1;33m.info:\033[0m .icon-theme.cache não encontrado"
fi

# ================================================================
# RESUMO FINAL
# ================================================================
echo ""
echo -e "\033[0;32m=========================================="
echo -e " Reestruturação concluída!"
echo -e "==========================================\033[0m"
echo ""
echo -e "  Tema: $TEMA ($TEMA_NAME)"
echo ""
echo -e "  Estrutura final em scalable/:"
if [[ -d "$SCALABLE" ]]; then
    ls -1 "$SCALABLE" | while read -r d; do
        echo -e "    \033[0;32m$d/\033[0m"
    done
fi
echo ""
