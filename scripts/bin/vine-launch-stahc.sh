#!/usr/bin/env bash
set -euo pipefail

# Relança o nó join stahc3 no vine (cria interface TUN → requer sudo).
# State/chaves ficam em /home/sena/.config/stahc/member-vine.json (fora do repo).
#
# A UI (-ui) precisa da sessão gráfica do usuário desktop: detecta
# DISPLAY/XAUTHORITY do usuário dono da sessão ativa (funciona via sudo,
# root direto ou SSH) e exporta para o nó, que repassa aos filhos
# (webview GTK ou navegador) com o ambiente correto.

STATE_DIR="/home/sena/.config/stahc"
STATE_FILE="${STATE_DIR}/member-vine.json"
LOG_FILE="/home/sena/stahc-vine.log"
WEB_ADDR="127.0.0.1:38306"

# ---------- sessão gráfica do usuário desktop ----------
# Ordem: SUDO_USER (lançamento via sudo) → loginctl (sessão gráfica
# ativa) → primeiro usuário com /run/user/<uid>/bus → id -un.
desktop_user="${SUDO_USER:-}"
if [ -z "${desktop_user}" ] || [ "${desktop_user}" = "root" ]; then
  desktop_user="$(loginctl list-sessions --no-legend 2>/dev/null \
    | awk 'NF>=3 {print $3}' | grep -vx root | head -n1 || true)"
fi
[ -n "${desktop_user}" ] || desktop_user="$(id -un)"
desktop_home="$(getent passwd "${desktop_user}" | cut -d: -f6)"
desktop_uid="$(id -u "${desktop_user}")"
desktop_runtime="/run/user/${desktop_uid}"

# DISPLAY: herda se já veio no ambiente; senão detecta o Xorg/Xvfb do
# usuário da sessão. Duas passadas — displays != :0 primeiro (o :0 pode
# ser greeter/lightdm ou sessão antiga).
if [ -z "${DISPLAY:-}" ]; then
  DISPLAY=":0"
  for want_zero in 0 1; do
    for sock in /tmp/.X11-unix/X[0-9]*; do
      [ -S "${sock}" ] || continue
      num="${sock##*/X}"
      if [ "${num}" = "0" ] && [ "${want_zero}" = "0" ]; then continue; fi
      if pgrep -u "${desktop_user}" -f "(Xorg|Xvfb|Xephyr) :${num}( |$)" >/dev/null 2>&1; then
        DISPLAY=":${num}"
        break 2
      fi
    done
  done
fi
export DISPLAY

# XAUTHORITY: herda se válido; senão ~/.Xauthority do usuário (padrão
# lightdm/xrdp). Vazio → o binário resolve via -auth do Xorg.
if [ -z "${XAUTHORITY:-}" ] && [ -f "${desktop_home}/.Xauthority" ]; then
  XAUTHORITY="${desktop_home}/.Xauthority"
fi
export XAUTHORITY

echo "🚀 Iniciando relançamento do nó stahc3..."
echo "   State: ${STATE_FILE}"
echo "   Log: ${LOG_FILE}"
echo "   UI: ${WEB_ADDR} (DISPLAY=${DISPLAY} user=${desktop_user})"

# Verifica estado atual
if pgrep -f "bin/stahc-vine join" >/dev/null 2>&1; then
  echo "⚠️  Processo já está rodando. Parando..."
  sudo pkill -f "bin/stahc-vine join"
  sleep 2
fi

# Limpa interface TUN se existir
sudo ip link delete stahc3 2>/dev/null || true
sleep 1

# Garante diretórios existem
mkdir -p "${STATE_DIR}" /mnt/Dados/projetos/stahc/bin

# Verifica se arquivo de state existe
if [[ ! -f "${STATE_FILE}" ]]; then
  echo "❌ Arquivo de state não encontrado: ${STATE_FILE}"
  echo "   Crie ou restaure o arquivo de state primeiro."
  exit 1
fi
echo "✅ State file encontrado"

# Relança o nó join stahc3 com -ui (sudo p/ interface TUN).
# HOME não é exportado: o nó roda como root e usa /root/.config/stahc
# (identidade/contatos do membro) — a sessão gráfica vai só nos filhos.
cd /mnt/Dados/projetos/stahc
sudo setsid nohup env \
  DISPLAY="${DISPLAY}" \
  XAUTHORITY="${XAUTHORITY}" \
  XDG_RUNTIME_DIR="${desktop_runtime}" \
  DBUS_SESSION_BUS_ADDRESS="unix:path=${desktop_runtime}/bus" \
  STAHC_WEB_ADDR="${WEB_ADDR}" \
  ./bin/stahc-vine join \
    -state "${STATE_FILE}" \
    -name stahc3 \
    -listen 51824 \
    -endpoint 100.100.51.5:51824 \
    -mesh 7777 \
    -ui \
  > "${LOG_FILE}" 2>&1 &

# Aguarda inicialização
echo "⏳ Aguardando inicialização..."
sleep 5

# Verifica se processo está ativo
if ! pgrep -f "bin/stahc-vine join" >/dev/null 2>&1; then
  echo "❌ Processo não iniciou corretamente"
  echo "=== log (últimas 20 linhas) ==="
  tail -20 "${LOG_FILE}"
  exit 1
fi
echo "✅ Nó iniciado com sucesso"

# Verifica se a UI reportou endereço (o log traz "ui web em <url>")
UI_URL=""
for _ in 1 2 3 4 5 6 7 8; do
  UI_URL="$(grep -oE 'ui web em http://[^ ]+' "${LOG_FILE}" 2>/dev/null | tail -n1 | awk '{print $4}' || true)"
  [ -n "${UI_URL}" ] && break
  sleep 1
done
if [ -n "${UI_URL}" ]; then
  if curl -sf -m 3 -o /dev/null "${UI_URL}/api/state"; then
    echo "✅ UI no ar: ${UI_URL}"
  else
    echo "⚠️  UI reportou ${UI_URL} mas /api/state não respondeu — veja ${LOG_FILE}"
  fi
else
  echo "⚠️  UI não reportou endereço — verifique ${LOG_FILE}"
fi

echo "=== log (últimas 15 linhas) ==="
tail -15 "${LOG_FILE}"
echo "=== listeners ==="
ss -tlnp | grep -E 'stahc|38306' || echo "Nenhum listener TCP encontrado"
