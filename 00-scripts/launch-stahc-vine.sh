#!/bin/bash
# Relança o nó join stahc3 no vine (roda como root).
# State/chaves ficam em /root/.config/stahc/member-vine.json (fora do repo).
set -u
pkill -f "bin/stahc join" 2>/dev/null
sleep 2
cd /home/Dados/projetos/stahc
setsid nohup ./bin/stahc join \
  -state /root/.config/stahc/member-vine.json \
  -name stahc3 \
  -listen 51824 \
  -endpoint 100.100.51.5:51824 \
  -mesh 7777 \
  -ui > /tmp/stahc-vine.log 2>&1 &
sleep 4
echo "=== log ==="
tail -15 /tmp/stahc-vine.log
echo "=== listeners ==="
ss -tlnp | grep stahc
