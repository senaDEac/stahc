#!/bin/bash
# install-nemo-badges.sh - Instala o servico nemo-badges
# Execute: ./install-nemo-badges.sh

set -euo pipefail

SCRIPT="/mnt/Dados/projetos/scripts/bin/nemo-badges.sh"
SERVICE="/etc/systemd/system/nemo-badges.service"

echo "=== Instalando nemo-badges ==="

# Verificar se o script existe
if [[ ! -f "$SCRIPT" ]]; then
    echo "ERRO: Script nao encontrado: $SCRIPT"
    exit 1
fi

# Copiar servico
echo "Copiando servico para $SERVICE..."
sudo cp /tmp/nemo-badges.service "$SERVICE"
sudo chmod 644 "$SERVICE"

# Habilitar e iniciar
echo "Habilitando servico..."
sudo systemctl daemon-reload
sudo systemctl enable nemo-badges.service
sudo systemctl start nemo-badges.service

echo "=== Instalacao concluida! ==="
echo ""
echo "O servico sera executado automaticamente a cada boot."
echo "Para executar manualmente: $SCRIPT --apply"
echo "Para verificar status: $SCRIPT --status"
echo "Para remover badges: $SCRIPT --remove"
