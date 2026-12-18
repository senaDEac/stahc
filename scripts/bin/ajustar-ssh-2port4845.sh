
#!/bin/bash

set -e

SSH_CONFIG="/etc/ssh/sshd_config"

echo "[1/4] Configurando porta SSH..."

sed -i '/^[#[:space:]]*Port /d' "$SSH_CONFIG"

cat >> "$SSH_CONFIG" << 'EOF'

# SSH - Porta personalizada
Port 4845
EOF

echo "[2/4] Validando configuracao..."
sshd -t

echo "[3/4] Reiniciando SSH..."
systemctl restart ssh

echo "[4/4] Verificando porta..."
ss -tlnp | grep ssh

echo "SSH configurado na porta 4845."


echo "re-inicando o servico"
sudo systemctl disable --now ssh.socket
sudo systemctl enable ssh.service
sudo systemctl restart ssh.service
