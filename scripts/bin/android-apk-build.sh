#!/usr/bin/env bash
# Gera o APK debug do stahc para Android:
#   1. gomobile bind stahc/mobile -> app/libs/stahc.aar
#   2. gradle :app:assembleDebug -> app-debug.apk
#
# Requer: Go, gomobile+gobind (~/go/bin), Android SDK com NDK
# (/home/android-sdk) e Gradle 8.13 (/tmp/gradle-8.13 ou GRADLE_BIN).
#
# Uso: bash scripts/bin/android-apk-build.sh
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/../.." && pwd)"
ANDROID_DIR="${ROOT_DIR}/android"
SDK="${ANDROID_HOME:-/home/android-sdk}"
NDK="$(ls -d "${SDK}"/ndk/*/ 2>/dev/null | sort -V | tail -1)"
GRADLE_BIN="${GRADLE_BIN:-/tmp/gradle-8.13/bin/gradle}"
export PATH="$HOME/go/bin:$PATH"
export ANDROID_HOME="$SDK" ANDROID_SDK_ROOT="$SDK"
export ANDROID_NDK_HOME="${NDK%/}"

command -v gomobile >/dev/null || { echo "❌ gomobile não encontrado (go install golang.org/x/mobile/cmd/gomobile@latest)"; exit 1; }
command -v gobind >/dev/null || { echo "❌ gobind não encontrado (rode 'gomobile init')"; exit 1; }
[ -x "$GRADLE_BIN" ] || { echo "❌ gradle não encontrado em $GRADLE_BIN (defina GRADLE_BIN)"; exit 1; }
[ -n "$NDK" ] || { echo "❌ NDK não encontrado em $SDK/ndk"; exit 1; }

echo "== 1/3 gomobile bind =="
mkdir -p "${ANDROID_DIR}/app/libs"
gomobile bind -target android -o "${ANDROID_DIR}/app/libs/stahc.aar" stahc/mobile

echo "== 2/3 gradle assembleDebug =="
cd "$ANDROID_DIR"
"$GRADLE_BIN" :app:assembleDebug --console=plain

echo "== 3/3 resultado =="
APK="${ANDROID_DIR}/app/build/outputs/apk/debug/app-debug.apk"
ls -la "$APK"
echo "✅ APK: $APK"
