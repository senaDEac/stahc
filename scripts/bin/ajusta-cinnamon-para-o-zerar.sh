#!/bin/bash
set -e

# Backup da configuracao atual
BACKUP="$HOME/cinnamon-backup-$(date +%Y%m%d-%H%M%S).dconf"
dconf dump /org/cinnamon/ > "$BACKUP"

# Restaura o painel padrao do Cinnamon
gsettings reset org.cinnamon enabled-applets
gsettings reset org.cinnamon panels-enabled
gsettings reset org.cinnamon panel-launchers

# Reinicia o Cinnamon
if pgrep -x cinnamon &>/dev/null; then
    cinnamon --replace &>/dev/null &
fi

echo "Backup salvo em: $BACKUP"
echo "Configuracoes padrao restauradas."
