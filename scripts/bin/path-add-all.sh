#!/bin/bash

# 1) dá bit de execução em todos os .sh (era o motivo dos paths "não funcionarem")
for d in /mnt/Dados/projetos/scripts; do
	[ -d "$d" ] && find "$d" -type f -name '*.sh' -exec chmod +x {} +
done

# 2) linha do PATH — idempotente: só entra no .bashrc se ainda não existir
LINE='export PATH="/bin:/sbin:/usr/bin:/usr/sbin:/usr/local/bin:/usr/local/sbin:$HOME/bin:$HOME/.local/bin:$HOME/.opencode/bin:/usr/lib/jvm/default/bin:/mnt/Dados/projetos/scripts:/mnt/Dados/projetos/scripts/bin:/mnt/Dados/projetos/scripts/faxina:/mnt/Dados/projetos/scripts/rsync:$PATH"'

grep -qxF "$LINE" ~/.bashrc || printf '\n# by sena!\n%s\n' "$LINE" >> ~/.bashrc

# 3) se o script for *sourced*, aplica no shell atual (se executado, não há como)
if [[ ${BASH_SOURCE[0]} != "$0" ]]; then
	eval "$LINE"
fi
