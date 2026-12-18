#!/bin/bash
clear

source colorific.sh
# spinner_NigthRider.sh &
# NIGHT_PID=$!

echoc PINK_LITEB "

=====================================================
         Rodando o OpenServer HeadLess  port 40961 
=====================================================

"
OPENCODE_SERVER_USERNAME=sena OPENCODE_SERVER_PASSWORD=484501 ~/.opencode/bin/opencode serve --port 40961 --hostname 0.0.0.0 --mdns &





read -p "Pressione ENTER para parar este serviço.        "
# kill "$NIGHT_PID" 2>/dev/null
# wait "$NIGHT_PID" 2>/dev/null
clear
echo "serviço parado."