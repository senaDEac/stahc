#!/bin/bash
# Nome: extract_audio.sh
# Funcao: Extrai o audio de todos os videos em um diretorio, aplica tags e move o video original.

# Variaveis de configuracao
# Nomes de arquivos e diretorios devem ser em ingles, exceto comentarios que devem ser em portugues (sem acentos).
INPUT_DIR="/mnt/usuarios/Musicas/zz_process"
OUTPUT_DIR="/mnt/usuarios/Musicas/zz_triagem"
PROCESSED_DIR="${INPUT_DIR}/processados"
LOG_FILE="extract_audio_log.txt"

# Nome do arquivo de log principal (mantendo o padrao: nome_principal_nome_secundario)
MAIN_LOG_FILE="${INPUT_DIR}/${LOG_FILE}"

# nu.01. Cria os diretorios de saida e processados se nao existirem.
mkdir -p "$OUTPUT_DIR"
mkdir -p "$PROCESSED_DIR"

# nu.02. Itera sobre todos os arquivos de video (mp4, mkv, avi, etc.) no diretorio de entrada.
# O -type f garante que sao arquivos e o find -name '*' caseia com qualquer coisa
find "$INPUT_DIR" -maxdepth 1 -type f \( -iname \*.mp4 -o -iname \*.mkv -o -iname \*.avi -o -iname \*.webm -o -iname \*.mov \) | while read VIDEO_FILE; do

    # Extrai o nome do arquivo (sem o caminho)
    FILENAME=$(basename "$VIDEO_FILE")
    # Remove a extensao para usar como nome base do MP3
    BASE_NAME="${FILENAME%.*}"
    # Define o caminho completo do arquivo MP3 de saida
    OUTPUT_MP3="${OUTPUT_DIR}/${BASE_NAME}.mp3"
    # Define o nome do arquivo de saida no diretorio de processados
    PROCESSED_VIDEO="${PROCESSED_DIR}/${FILENAME}"

    echo "nu.03. Processando: $FILENAME" | tee -a "$MAIN_LOG_FILE"
    
  
    # nu.04. Comando FFmpeg CORRIGIDO para garantir o stream de audio e a capa (0:1 e 0:2) no MP3.
# -map 0:1: Seleciona EXPLICITAMENTE o stream de AUDIO (0:1).
# -map 0:2: Seleciona EXPLICITAMENTE o stream da CAPA (0:2, a imagem anexada 'attached pic').
# -c:v copy: Copia a imagem (MJPEG) sem recodificar.
# -id3v2_version 3: FORCA o uso de ID3v2.3, ESSENCIAL para que o MP3 aceite a capa.
# -metadata:s:v comment="Cover (front)": Marca o stream de video (a capa) como a imagem principal para o MP3.

ffmpeg -i "$VIDEO_FILE" \
       -map 0:1 -map 0:2 \
       -c:a libmp3lame -q:a 0 \
       -c:v copy \
       -id3v2_version 3 \
       -metadata:s:v comment="Cover (front)" \
       -map_metadata 0 \
       -metadata title="${BASE_NAME}" \
       -metadata artist="Video Extracted" \
       -y "$OUTPUT_MP3" 2>> "$MAIN_LOG_FILE"

    
    

    # $?: Verifica o status de saida do ultimo comando (ffmpeg)
    if [ $? -eq 0 ]; then
        echo "nu.05. Audio extraido e tags aplicadas com sucesso para: $OUTPUT_MP3" | tee -a "$MAIN_LOG_FILE"
        
        # nu.06. Move o arquivo de video original.
        mv "$VIDEO_FILE" "$PROCESSED_VIDEO"
        
        if [ $? -eq 0 ]; then
            echo "nu.07. Video movido para: $PROCESSED_DIR" | tee -a "$MAIN_LOG_FILE"
        else
            echo "ERRO ao mover o video: $FILENAME" | tee -a "$MAIN_LOG_FILE"
        fi
    else
        echo "ERRO ao processar o video: $FILENAME" | tee -a "$MAIN_LOG_FILE"
    fi

    echo "---" | tee -a "$MAIN_LOG_FILE"
 
done

echo "Processamento concluido. Verifique $MAIN_LOG_FILE para detalhes." | tee -a "$MAIN_LOG_FILE"

 