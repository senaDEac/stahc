#!/bin/bash
# Monta o diretório /mnt do server unoserver em /mnt/mnt (vine)
# Uso: ./scripts/bin/mount-mnt.sh
set -euo pipefail

# Verifica se já está montado
if mountpoint -q /mnt/mnt 2>/dev/null; then
    echo "Diretório /mnt/mnt já está montado."
    exit 0
fi

# Monta via SSHFS do server unoserver para o local (vine)
echo "Montando /mnt do unoserver em /mnt/mnt (vine)..."
sshfs sena@unoserver:/mnt /mnt/mnt -o reconnect,ServerAliveInterval=30,ServerAliveCountMax=3

echo "Montagem concluída."
