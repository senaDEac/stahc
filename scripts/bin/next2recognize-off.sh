#!/bin/bash
# Para o Nextcloud de fazer reconhecimentos (app recognize)
set -e

OCC="docker exec nextcloud_app php occ"

if ! docker ps --format '{{.Names}}' | grep -qx nextcloud_app; then
    echo "ERRO: container nextcloud_app não está rodando." >&2
    exit 1
fi

echo "[next2recognize-off] Desabilitando módulos de reconhecimento..."
for mod in faces imagenet landmarks movinet musicnn geo; do
    $OCC config:app:set recognize ${mod}.enabled --value=false
done

echo "[next2recognize-off] Limpando filas e background jobs do recognize..."
$OCC recognize:clear-background-jobs

echo "[next2recognize-off] Desabilitando o app recognize..."
$OCC app:disable recognize

echo "[next2recognize-off] Reconhecimentos parados."
