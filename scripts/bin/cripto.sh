#!/bin/bash

# 0️⃣1️⃣ VARIAVEIS PRINCIPAIS
SOURCE_DIR="/mnt/usuarios/00_Transporte/Pasta_sem_titulo"
DEST_DIR="/mnt/d/Pasta_sem_titulo.7z"
PASS="GozTarrDoAzedo@484501*"

# 0️⃣2️⃣ CRIA O DESTINO SE NAO EXISTIR
mkdir -p "$DEST_DIR"

# 0️⃣3️⃣ VARRE TODOS OS ARQUIVOS
find "$SOURCE_DIR" -type f | while read -r FILE_PATH; do
    
    # 0️⃣4️⃣ GERA O CAMINHO E NOME CRIPTOGRAFADO COM MD5
    # USANDO A SENHA COMO SALT PARA O HASH DOS NOMES
    DIR_NAME=$(dirname "$FILE_PATH")
    BASE_NAME=$(basename "$FILE_PATH")
    
    ENC_DIR=$(echo -n "$DIR_NAME$PASS" | md5sum | cut -d' ' -f1)
    ENC_FILE=$(echo -n "$BASE_NAME$PASS" | md5sum | cut -d' ' -f1)
    
    FINAL_DEST_DIR="$DEST_DIR/$ENC_DIR"
    mkdir -p "$FINAL_DEST_DIR"
    
    # 0️⃣5️⃣ COMPRIME COM SENHA E OCULTA LISTA DE ARQUIVOS (-mhe=on)
    7z a -p"$PASS" -mhe=on "$FINAL_DEST_DIR/$ENC_FILE.7z" "$FILE_PATH"

done