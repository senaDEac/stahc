#!/bin/bash
# Faz o Nextcloud voltar a fazer reconhecimentos (app recognize)
set -e

OCC="docker exec nextcloud_app php occ"

if ! docker ps --format '{{.Names}}' | grep -qx nextcloud_app; then
    echo "ERRO: container nextcloud_app não está rodando." >&2
    exit 1
fi

echo "[next2recognize-on] Habilitando o app recognize..."
$OCC app:enable recognize

echo "[next2recognize-on] Reativando módulos de reconhecimento..."
$OCC config:app:set recognize faces.enabled --value=true
$OCC config:app:set recognize imagenet.enabled --value=true

echo "[next2recognize-on] Reenfileirando todos os arquivos para reconhecimento..."
$OCC recognize:recrawl

echo "[next2recognize-on] Reconhecimentos ativos."
