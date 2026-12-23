#!/bin/bash
# Relança o seed stahc0 no unoserver (roda como root via sudo).
# Segredos (-priv/-peer/-member) NÃO ficam neste script: estão em
# /home/sena/.config/stahc/seed-uno.secrets (chmod 600, fora do repo),
# no formato:  STAHC_PRIV='...'  STAHC_PEER='...'  STAHC_MEMBER='...'
set -u
# VM do uno sem aceleração de GPU (vmwgfx/SVGA, glxinfo "Accelerated: no"):
# o compositor do WebKit2 falha em silêncio e a janela webview fica 100%
# transparente. Desativa compositing → UI pinta em software (o efeito
# glass/backdrop-filter do CSS não funciona aqui; no vine com GPU boa não
# é preciso). O nó herda este env e repassa ao shell via runuser/env.
export WEBKIT_DISABLE_COMPOSITING_MODE=1
# sessão gráfica do usuário é xrdp :10 (Remmina); :0 é o X do lightdm/root
# e não aceita a auth do sena — janela aberta lá fica invisível
export DISPLAY=${STAHC_DISPLAY:-:10}
export XAUTHORITY=/home/sena/.Xauthority
export XDG_RUNTIME_DIR=/tmp/xdg-root
SECRETS=/home/sena/.config/stahc/seed-uno.secrets
[ -f "$SECRETS" ] || { echo "falta $SECRETS"; exit 1; }
# shellcheck disable=SC1090
. "$SECRETS"
pkill -f '/tmp/stahc seed' 2>/dev/null
sleep 2
setsid env DISPLAY="$DISPLAY" XAUTHORITY="$XAUTHORITY" XDG_RUNTIME_DIR="$XDG_RUNTIME_DIR" \
  /tmp/stahc seed \
  -name stahc0 \
  -priv "$STAHC_PRIV" \
  -listen 51820 \
  -addr 'fd00:57ac::2/128' \
  -redeem :0 \
  -state /home/sena/.config/stahc/seed-uno.json \
  -peer "$STAHC_PEER" \
  -member "$STAHC_MEMBER" \
  -ui > /tmp/stahc-uno-run.log 2>&1 &
sleep 6
echo '=== log ==='
head -15 /tmp/stahc-uno-run.log
echo '=== listeners ==='
ss -tlnp | grep stahc
