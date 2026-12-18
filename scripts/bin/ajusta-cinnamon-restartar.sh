#!/bin/bash
# ===================================================================
# Script: restartar-cinnamon.sh
# Descricao: Limpa o cache do Cinnamon e do GTK, depois reinicia
#            o ambiente grafico Cinnamon.
#
# Uso: ./restartar-cinnamon.sh
# ===================================================================

# --- Limpar cache do Cinnamon ---
# O Cinnamon armazena estilos e configuracoes em cache.
# Se nao limpar, mudancas em temas CSS podem nao ser refletidas.
rm -rf ~/.cache/cinnamon/*

# --- Limpar cache do GTK ---
# O Cinnamon usa GTK para renderizar widgets (botoes, barras, etc).
# O cache do GTK-3.0 e GTK-4.0 contem versoes compiladas dos estilos.
# Limpar garante que novas cores e gradientes sejam carregados.
rm -rf ~/.cache/gtk-3.0/ ~/.cache/gtk-4.0/

# --- Reiniciar o Cinnamon ---
# killall cinnamon: fecha a sessao atual do Cinnamon
# sleep 2: espera 2 segundos para o processo anterior encerrar
# cinnamon --replace &: inicia uma nova sessao em substituicao
# O '&' roda o comando em background para nao bloquear o terminal
killall cinnamon 2>/dev/null
sleep 2
cinnamon --replace &
