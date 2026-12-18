#!/bin/bash
clear

echo -e "  \033[1;36m============================================\033[0m"
echo -e "  \033[1;36m7z-unzip.sh - Descompactar arquivos\033[0m"
echo -e "  \033[1;36m============================================\033[0m"
echo ""

DIR="${1:-.}"

# Encontrar todos os arquivos compactados
ARCHIVES=$(find "$DIR" -maxdepth 1 -type f \( \
    -iname "*.7z" -o -iname "*.zip" -o -iname "*.tar" -o \
    -iname "*.tar.gz" -o -iname "*.tgz" -o -iname "*.tar.bz2" -o \
    -iname "*.tbz2" -o -iname "*.tar.xz" -o -iname "*.txz" -o \
    -iname "*.rar" -o -iname "*.gz" -o -iname "*.bz2" -o \
    -iname "*.xz" -o -iname "*.zst" -o -iname "*.lz" -o \
    -iname "*.lzma" -o -iname "*.cab" -o -iname "*.iso" -o \
    -iname "*.deb" -o -iname "*.rpm" -o -iname "*.jar" -o \
    -iname "*.apk" -o -iname "*.war" \
\) 2>/dev/null)

if [ -z "$ARCHIVES" ]; then
    echo -e "  \033[1;33mNenhum arquivo compactado encontrado em: $DIR\033[0m"
    echo -e "  \033[1;33mFormatos: 7z ZIP TAR GZ BZ2 XZ RAR ZST LZMA CAB ISO DEB RPM JAR APK WAR\033[0m"
    exit 0
fi

COUNT=$(echo "$ARCHIVES" | wc -l)
echo -e "  \033[1;33mEncontrados: $COUNT arquivos compactados\033[0m"
echo ""

echo "$ARCHIVES" | while read -r f; do
    name=$(basename "$f")

    # Remover extensões compostas primeiro
    base="${name%.tar.gz}"
    base="${base%.tar.bz2}"
    base="${base%.tar.xz}"
    base="${base%.tgz}"
    base="${base%.tbz2}"
    base="${base%.txz}"
    # Depois extensão simples
    base="${base%.7z}"
    base="${base%.zip}"
    base="${base%.tar}"
    base="${base%.rar}"
    base="${base%.gz}"
    base="${base%.bz2}"
    base="${base%.xz}"
    base="${base%.zst}"
    base="${base%.lz}"
    base="${base%.lzma}"
    base="${base%.cab}"
    base="${base%.iso}"
    base="${base%.deb}"
    base="${base%.rpm}"
    base="${base%.jar}"
    base="${base%.apk}"
    base="${base%.war}"

    out="$DIR/$base"

    if [ -d "$out" ]; then
        echo -e "  \033[1;33m[SKIP]\033[0m $name → $base/ (já existe)"
        continue
    fi

    mkdir -p "$out"
    echo -e "  \033[1;32m[OK]\033[0m   $name → $base/"
    7z x "$f" -o"$out" -y &>/dev/null || true
done

echo ""
echo -e "  \033[1;36m============================================\033[0m"
echo -e "  \033[1;36m          TERMINEI! ($COUNT arquivos)\033[0m"
echo -e "  \033[1;36m============================================\033[0m"
echo ""
