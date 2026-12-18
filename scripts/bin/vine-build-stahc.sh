#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="/home/Dados/projetos/stahc"
BIN_DIR="${ROOT_DIR}/bin"
CMD_DIR="${ROOT_DIR}/cmd/stahc"

mkdir -p "${BIN_DIR}"

cd "${ROOT_DIR}"

go build -o "${BIN_DIR}/stahc-vine" "${CMD_DIR}"

# CAP_NET_ADMIN é necessário para criar a interface TUN sem ser root.
sudo setcap cap_net_admin+ep "${BIN_DIR}/stahc-vine" 2>/dev/null || true

echo "✅ Build concluído: ${BIN_DIR}/stahc-vine"