#!/bin/bash

# Script para configurar permissões de disco para o usuário sena
# Permite montar drives sem senha ou como SU

USUARIO="sena"

echo "=== Configurando permissões de disco para o usuário: $USUARIO ==="

# Verificar se o usuário existe
if ! id "$USUARIO" &>/dev/null; then
    echo "Erro: Usuário '$USUARIO' não encontrado!"
    exit 1
fi

# Adicionar aos grupos necessários
echo "Adicionando aos grupos necessários..."
sudo usermod -a -G plugdev "$USUARIO"
sudo usermod -a -G storage "$USUARIO"
sudo usermod -a -G disk "$USUARIO"
sudo usermod -a -G sudo "$USUARIO"

# Configurar regras udev para dispositivos de armazenamento
echo "Configurando regras udev..."
sudo bash -c 'cat > /etc/udev/rules.d/99-storage.rules << EOF
# Regras para permitir acesso a dispositivos de armazenamento
SUBSYSTEM=="block", GROUP="storage", MODE="0660"
SUBSYSTEM=="block", ACTION=="add", ENV{ID_FS_USAGE}=="filesystem", RUN+="/bin/chgrp storage %k"
EOF'

# Recarregar regras udev
sudo udevadm control --reload-rules
sudo udevadm trigger

# Configurar PolicyKit para montagem sem senha
echo "Configurando PolicyKit para montagem sem senha..."
sudo bash -c 'cat > /etc/polkit-1/localauthority/50-local.d/10-automount.pkla << EOF
[Allow mounting for storage group]
Identity=unix-group:storage
Action=org.freedesktop.udisks2.filesystem-mount;org.freedesktop.udisks2.filesystem-mount-system
ResultAny=yes
ResultInactive=yes
ResultActive=yes

[Allow mounting for plugdev group]
Identity=unix-group:plugdev
Action=org.freedesktop.udisks2.filesystem-mount;org.freedesktop.udisks2.filesystem-mount-system
ResultAny=yes
ResultInactive=yes
ResultActive=yes
EOF'

# Configurar sudoers para comandos de disco sem senha
echo "Configurando sudoers para comandos de disco..."
sudo bash -c 'cat > /etc/sudoers.d/disk-commands << EOF
# Permitir ao grupo storage executar comandos de disco sem senha
%storage ALL=(ALL) NOPASSWD: /bin/mount, /bin/umount, /sbin/mount.*, /sbin/umount.*, /usr/bin/udisksctl
%plugdev ALL=(ALL) NOPASSWD: /bin/mount, /bin/umount, /sbin/mount.*, /sbin/umount.*, /usr/bin/udisksctl
EOF'

sudo chmod 440 /etc/sudoers.d/disk-commands

# Configurar fstab para mounts permanentes (opcional)
echo "=== Verificando se há entradas no fstab ==="
if ! grep -q "UID=" /etc/fstab; then
    echo "Nenhuma entrada UUID encontrada no fstab"
fi

# Mostrar grupos atuais do usuário
echo ""
echo "=== Grupos atuais do usuário $USUARIO ==="
groups "$USUARIO"

echo ""
echo "=== Configuração concluída! ==="
echo "O usuário $USUARIO agora pode:"
echo "- Montar dispositivos removíveis (USB, HDs externos)"
echo "- Executar comandos mount/umount sem senha"
echo "- Usar udisksctl para gerenciar discos"
echo ""
echo "IMPORTANTE: Faça logout e login novamente para aplicar as mudanças!"
