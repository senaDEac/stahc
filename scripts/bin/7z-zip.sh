#!/bin/bash

# Script para compactar cada arquivo ou pasta individualmente em um arquivo .7z

# Verifica se o 7z está instalado
if ! command -v 7z &> /dev/null
then
    echo "O comando 7z não foi encontrado. Por favor, instale-o (ex: sudo apt install p7zip-full)."
    exit 1
fi

echo "Iniciando compactação de itens no diretório atual..."

# Itera sobre cada item (arquivo ou diretório) no diretório atual
for item in *; do
    if [ -e "$item" ]; then # Verifica se o item existe
        output_file="${item}.7z"
        echo "Compactando '$item' para '$output_file'..."
        7z a "$output_file" "$item"
        if [ $? -eq 0 ]; then
            echo "Compactação de '$item' concluída com sucesso. ✨"
        else
            echo "❌ Erro ao compactar '$item'."
        fi
    fi
done

echo "Processo de compactação finalizado. ✅"
