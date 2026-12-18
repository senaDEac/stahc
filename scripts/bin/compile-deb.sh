#!/bin/bash
#
# compile-deb.sh - compila o Sfregows e gera .deb + pacote pacman (.pkg.tar.zst)
# Os dois artefatos sao copiados para a raiz do projeto.
# Nao instala nada.
#
set -euo pipefail

ROOT=/mnt/Dados/projetos/sfregows
TAURI_DIR=$ROOT/sfregows/src-tauri
DEB_NAME=sfregows_1.0.0_amd64.deb
PKG_NAME=sfregows-1.0.0-1-x86_64.pkg.tar.zst

cd "$TAURI_DIR"
cargo tauri build

cp "target/release/bundle/deb/$DEB_NAME" "$ROOT/$DEB_NAME"

cd "$ROOT"
makepkg -f

# makepkg gera nome com pkgrel possivel; garante o nome esperado
[ -f "$PKG_NAME" ] || ls -t sfregows-*.pkg.tar.zst | head -1 | xargs -I{} cp {} "$PKG_NAME"

echo
echo "Artefatos em $ROOT:"
ls -lh "$ROOT/$DEB_NAME" "$ROOT/$PKG_NAME"
