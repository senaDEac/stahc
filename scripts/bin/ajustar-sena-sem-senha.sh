#!/usr/bin/env bash
# Remove a senha do usuário sena para login e sudo.
# Uso: ./ajustar-sena-sen-senha.sh   (auto-eleva com sudo se preciso)
set -euo pipefail

if [ "$(id -u)" -ne 0 ]; then
  exec sudo -n "$0" "$@" 2>/dev/null || exec sudo "$0" "$@"
fi

TARGET_USER="${SUDO_USER:-sena}"
id -u "$TARGET_USER" >/dev/null

TMP=$(mktemp)
trap 'rm -f "$TMP"' EXIT

echo "$TARGET_USER ALL=(ALL) NOPASSWD: ALL" > "$TMP"

if ! visudo -cf "$TMP" >/dev/null; then
  echo "ERRO: sudoers gerado inválido. Abortando." >&2
  exit 1
fi

install -m 440 -o root -g root "$TMP" /etc/sudoers.d/sena
passwd -d "$TARGET_USER"

echo "OK: senha removida para $TARGET_USER (login e sudo sem senha)"
