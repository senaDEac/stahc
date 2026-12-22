#!/usr/bin/env bash
set -euo pipefail

# Relança o seed stahc0 no unoserver (requer root para interface TUN).
# Aceita ser chamado como usuário normal — re-executa via sudo.
#
# Segredos (-priv/-peer/-member) NÃO ficam neste script: estão em
# /home/sena/.config/stahc/seed-uno.secrets (chmod 600, fora do repo),
# no formato:  STAHC_PRIV='...'  STAHC_PEER='...'  STAHC_MEMBER='...'
#
# A UI (-ui) precisa da sessão gráfica do usuário desktop: detecta
# DISPLAY/XAUTHORITY do usuário dono da sessão ativa (SUDO_USER →
# loginctl → /run/user) e exporta para o nó. A VM não tem GPU
# (vmwgfx/SVGA), então WEBKIT_DISABLE_COMPOSITING_MODE=1 faz o shell
# GTK entrar no modo NO_COMP (fundo opaco + aceleração NEVER) e
# renderizar em software — a UI abre na janela nativa do stahc.

SECRETS=/home/sena/.config/stahc/seed-uno.secrets
STATE=/home/sena/.config/stahc/seed-uno.json
LOG_FILE=/home/sena/stahc-uno-run.log
WEB_ADDR="127.0.0.1:38305"

# Re-executa como root se necessário (sudo preserva SUDO_USER).
if [ "$(id -u)" -ne 0 ]; then
  exec sudo "$0" "$@"
fi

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
# usuário da sessão. Duas passadas — displays != :0 primeiro (o :0 é a
# sessão lightdm/tty7; a sessão real costuma ser xrdp :10).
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

echo "🚀 Iniciando relançamento do nó stahc0..."
echo "   Secrets: ${SECRETS}"
echo "   State: ${STATE}"
echo "   UI: ${WEB_ADDR} (DISPLAY=${DISPLAY} user=${desktop_user})"

# Valida pré-requisitos
if [[ ! -f "${SECRETS}" ]]; then
  echo "❌ Arquivo de secrets não encontrado: ${SECRETS}"
  exit 1
fi
echo "✅ Secrets file encontrado"

if [[ ! -f "${STATE}" ]]; then
  echo "⚠️  Arquivo de state não encontrado: ${STATE}"
  echo "   O nó será criado com novo state."
fi

# Mata qualquer nó stahc prévio do uno e libera a interface TUN stahc0.
pkill -f 'stahc.*seed' 2>/dev/null || true
pkill -f 'stahc.*join' 2>/dev/null || true
sleep 2
ip link delete stahc0 2>/dev/null || true

# Fix TUN device permission: "create tun: operation not permitted"
TUN_DEV=/dev/net/tun
if [ ! -c "$TUN_DEV" ]; then
  mknod "$TUN_DEV" c 10 200
fi
chmod 666 "$TUN_DEV"

# shellcheck disable=SC1090
. "$SECRETS"

# Verifica se variáveis de segredo foram carregadas
if [[ -z "${STAHC_PRIV:-}" ]] || [[ -z "${STAHC_PEER:-}" ]]; then
  echo "❌ Variáveis de segredo não carregadas corretamente"
  echo "   Conteúdo de ${SECRETS}:"
  cat "$SECRETS"
  exit 1
fi

echo "✅ Segredos carregados"

# Endpoint WG reportado aos peers no PeerInfo: o ip_fixo do seed
# (fd00:57ac::2) só é alcançável DENTRO do túnel WG — sem endpoint os
# peers não configuram o peer (AddPeer exige endpoint) e a rota vira
# buraco negro (presença/mensagens = timeout). Tailscale é o
# transporte real entre as máquinas.
WG_ENDPOINT=""
TS_IP="$(tailscale ip -4 2>/dev/null | head -n1 || true)"
if [ -n "${TS_IP}" ]; then
  WG_ENDPOINT="${TS_IP}:51820"
fi
echo "   WG endpoint reportado: ${WG_ENDPOINT:-<vazio — peers não configuram WG até o seed>}"

sleep 2

# Relança o nó seed stahc0 com -ui.
# HOME não é exportado: o nó roda como root e usa /root/.config/stahc
# (identidade/contatos do membro) — a sessão gráfica vai só nos filhos.
setsid env \
  DISPLAY="${DISPLAY}" \
  XAUTHORITY="${XAUTHORITY}" \
  XDG_RUNTIME_DIR="${desktop_runtime}" \
  DBUS_SESSION_BUS_ADDRESS="unix:path=${desktop_runtime}/bus" \
  WEBKIT_DISABLE_COMPOSITING_MODE=1 \
  LIBGL_ALWAYS_SOFTWARE=1 \
  GDK_BACKEND=x11 \
  STAHC_WEB_ADDR="${WEB_ADDR}" \
  /mnt/Dados/projetos/stahc/bin/stahc-uno seed \
    -name stahc0 \
    -priv "$STAHC_PRIV" \
    -listen 51820 \
    -addr 'fd00:57ac::2/128' \
    -redeem :0 \
    -state "${STATE}" \
    -peer "$STAHC_PEER" \
    -member "$STAHC_MEMBER" \
    -endpoint "${WG_ENDPOINT}" \
    -ui > "${LOG_FILE}" 2>&1 &

echo "⏳ Aguardando inicialização..."
sleep 6

# Verifica se processo está ativo
if ! pgrep -f 'stahc-uno seed' >/dev/null 2>&1; then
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

echo "=== log ==="
head -15 "${LOG_FILE}"
echo "=== listeners ==="
ss -tlnp | grep stahc || true
ss -ulnp | grep -E 'stahc|51820' || true
