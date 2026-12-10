#!/usr/bin/env bash
# E2E local do stahc: sobe seed + join em prefixo IPv6 próprio
# (fd00:57ae:: — não colide com a malha fd00:57ac:: de produção),
# valida resgate, túnel WG, malha e chat 1:1 assinado.
# Cada nó tem HOME próprio (identidade Ed25519 isolada).
#
# Uso: sudo test/e2e.sh   (precisa de root p/ criar interfaces TUN)
set -euo pipefail
cd "$(dirname "$0")/.."

BIN=/tmp/stahc-e2e
PFX=fd00:57ae::
E2E=/tmp/e2e-home
HSEED=$E2E/seed
HJOIN=$E2E/join
SPORT=53920   # WG UDP do seed
JPORT=53921   # WG UDP do join
RPORT=53997   # redeem TCP do seed
MESH=7799     # malha TCP (mesma porta nos dois nós)
SEED_IP=${PFX}2
JNAME=e2e0
MNAME=e2e1

cleanup() {
  [ -n "${SEED_PID:-}" ] && kill "$SEED_PID" 2>/dev/null || true
  [ -n "${JOIN_PID:-}" ] && kill "$JOIN_PID" 2>/dev/null || true
  ip link del "$JNAME" 2>/dev/null || true
  ip link del "$MNAME" 2>/dev/null || true
  rm -f /tmp/e2e-seed.json /tmp/e2e-join.json /tmp/e2e.pkg
}
trap cleanup EXIT

[ "$(id -u)" = 0 ] || { echo "rode com sudo (TUN)"; exit 1; }

go build -o "$BIN" ./cmd/stahc
rm -rf "$E2E"; mkdir -p "$HSEED/.config/stahc" "$HJOIN/.config/stahc"

# --- seed ---
read -r SEED_PRIV SEED_PUB < <("$BIN" wgkey | awk '/private/{p=$3}/public/{print p, $3}')
HOME="$HSEED" "$BIN" seed -name "$JNAME" -priv "$SEED_PRIV" \
  -listen "$SPORT" -addr "${SEED_IP}/128" \
  -redeem "127.0.0.1:$RPORT" -prefix "$PFX" -mesh "$MESH" \
  -presence 2s -state /tmp/e2e-seed.json \
  -member "$SEED_PUB,127.0.0.1:$SPORT,$SEED_IP" \
  > /tmp/e2e-seed.log 2>&1 &
SEED_PID=$!
sleep 2

# --- convite + join ---
HOME="$HSEED" "$BIN" pack -endpoints "127.0.0.1:$RPORT" -out /tmp/e2e.pkg 2> /tmp/e2e-pack.log
KEY=$(grep -o 'stahc-key1\.[A-Za-z0-9_-]*' /tmp/e2e-pack.log | head -1)
HOME="$HJOIN" "$BIN" join -pkg /tmp/e2e.pkg -key "$KEY" \
  -name "$MNAME" -listen "$JPORT" -endpoint "127.0.0.1:$JPORT" \
  -mesh "$MESH" -presence 2s -state /tmp/e2e-join.json \
  > /tmp/e2e-join.log 2>&1 &
JOIN_PID=$!
sleep 6

JOIN_IP=$(grep -o "${PFX}[0-9a-f]*" /tmp/e2e-join.log | head -1)
[ -n "$JOIN_IP" ] || { echo "FAIL: join não obteve ip_fixo"; tail -15 /tmp/e2e-join.log; exit 1; }
echo "seed=${SEED_IP} join=${JOIN_IP}"

# ping no túnel
ping -6 -c2 -W2 "$SEED_IP" >/dev/null || { echo "FAIL: ping seed"; exit 1; }
echo "OK: túnel WG"

# chat assinado seed -> join
HOME="$HSEED" "$BIN" send -me "$SEED_IP" -to "[${JOIN_IP}]:$MESH" -msg "e2e ola" >/dev/null 2>&1 \
  || { echo "FAIL: send seed->join"; exit 1; }
sleep 2
grep -q "e2e ola" /tmp/e2e-join.log || { echo "FAIL: msg não chegou"; tail -10 /tmp/e2e-join.log; exit 1; }
echo "OK: chat 1:1"

# chat join -> seed
HOME="$HJOIN" "$BIN" send -me "$JOIN_IP" -to "[${SEED_IP}]:$MESH" -msg "e2e tchau" >/dev/null 2>&1 \
  || { echo "FAIL: send join->seed"; exit 1; }
sleep 2
grep -q "e2e tchau" /tmp/e2e-seed.log || { echo "FAIL: msg reversa"; tail -10 /tmp/e2e-seed.log; exit 1; }
echo "OK: chat reverso"

# asset P2P: seed importa, join baixa via diretório
head -c 100000 /dev/urandom > /tmp/e2e-asset.bin
HASH=$(HOME="$HSEED" "$BIN" asset -import /tmp/e2e-asset.bin | awk '{print $3}')
sleep 2 # deixa o offer propagar
HOME="$HJOIN" "$BIN" asset -get "$HASH" -via "$SEED_IP" -me "$JOIN_IP" -port "$MESH" >/dev/null 2>&1 \
  || { echo "FAIL: asset get"; exit 1; }
HOME="$HJOIN" "$BIN" asset -list | grep -q "$HASH" \
  || { echo "FAIL: asset não está no store do join"; exit 1; }
echo "OK: asset P2P ($HASH)"

echo "E2E PASS"
