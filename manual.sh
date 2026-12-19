#!/usr/bin/env bash
set -euo pipefail

cd /mnt/Dados/projetos/stahc

# 1. Build no Vine + verificação do binário
mkdir -p bin
go build -o bin/stahc ./cmd/stahc
[ -s bin/stahc ]

# 2. Copiar para staging no UnoServer (evita ETXTBSY e conflito de sticky bit em /tmp)
ssh -o ConnectTimeout=8 -o BatchMode=yes unoserver \
  'cp /home/Dados/projetos/stahc/bin/stahc /tmp/stahc.new && chmod 755 /tmp/stahc.new'

# 3. Promover para /tmp/stahc como root e relançar o seed
ssh -o ConnectTimeout=8 -o BatchMode=yes unoserver \
  'sudo install -o root -g root -m 755 /tmp/stahc.new /tmp/stahc && rm -f /tmp/stahc.new && sudo /home/Dados/projetos/stahc/00-scripts/launch-stahc-uno.sh'
