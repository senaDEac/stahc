#!/usr/bin/env bash
# Compila o stahc para Android (arm64) — binário estático para Termux.
#
# Uso: bash scripts/bin/android-build-stahc.sh
#
# O binário roda em Android via Termux. Limitações conhecidas:
#   - TUN exige root (tun.CreateTUN abre /dev/net/tun); sem root o nó
#     sobe mas o overlay WG não configura — app nativo com VpnService
#     é o caminho definitivo (pendencias.md).
#   - UI cai no fallback de navegador: termux-open-url ou `am start`.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/../.." && pwd)"
BIN_DIR="${ROOT_DIR}/bin"
CMD_DIR="${ROOT_DIR}/cmd/stahc"

mkdir -p "${BIN_DIR}"
cd "${ROOT_DIR}"

GOOS=android GOARCH=arm64 CGO_ENABLED=0 \
  go build -trimpath -o "${BIN_DIR}/stahc-android" "${CMD_DIR}"

echo "✅ Build concluído: ${BIN_DIR}/stahc-android (android/arm64)"
