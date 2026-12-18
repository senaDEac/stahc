#!/bin/bash
#
# compile-apk.sh - compila o Sfregows para Android (APK + AAB por padrão)
#
# O ambiente (JAVA_HOME, ANDROID_HOME, NDK_HOME, PATH) e carregado aqui dentro
# de proposito: o ~/.bashrc tem `return` para shells nao-interativos (linha 8),
# entao as exports do final do .bashrc NAO sao lidas quando este script roda.
# Sem isso o tauri falha com:
#   "Java not found in PATH ... and JAVA_HOME environment variable not set"
#
# Argumentos sao repassados ao cargo, ex.:
#   compile-apk.sh --apk                     # so APK
#   compile-apk.sh --apk --target aarch64    # so arm64 (APK menor)
#   compile-apk.sh --aab --target aarch64    # so AAB, so arm64
#
set -euo pipefail

ENV_FILE=/mnt/Dados/android-sdk/env.sh

if [ ! -f "$ENV_FILE" ]; then
  echo "ERRO: $ENV_FILE nao encontrado." >&2
  echo "O SDK Android esta instalado em /mnt/Dados/android-sdk." >&2
  exit 1
fi

# shellcheck source=/dev/null
source "$ENV_FILE"
export PATH="$HOME/.cargo/bin:$PATH"

if ! command -v java >/dev/null 2>&1; then
  echo "ERRO: java nao encontrado apos carregar o env." >&2
  exit 1
fi

cd /mnt/Dados/projetos/sfregows/sfregows/src-tauri

echo "java:   $(java -version 2>&1 | head -1)"
echo "ndk:    $NDK_HOME"
echo "cargo:  $(cargo tauri --version)"
echo

cargo tauri android build "$@"
