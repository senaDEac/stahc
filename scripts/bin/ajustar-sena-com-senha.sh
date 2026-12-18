#!/usr/bin/env bash
# Restaura a senha do usuário sena e volta o sudo a exigir senha.
# Uso: ./ajustar-sena-com-senha.sh   (auto-eleva com sudo se preciso)
set -euo pipefail

if [ "$(id -u)" -ne 0 ]; then
  exec sudo -n "$0" "$@" 2>/dev/null || exec sudo "$0" "$@"
fi

TARGET_USER="${SUDO_USER:-sena}"
id -u "$TARGET_USER" >/dev/null

passwd "$TARGET_USER"
rm -f /etc/sudoers.d/sena

echo "OK: senha restaurada para $TARGET_USER e sudo voltou a exigir senha"
