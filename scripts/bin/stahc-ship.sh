#!/usr/bin/env bash
# stahc-ship.sh — fim de feature: checa, commita e dá push.
#
# Uso:  bash scripts/bin/stahc-ship.sh "feat(ui): descrição da mudança"
#
# Fluxo:
#   1. roda stahc-verify.sh — se falhar, NÃO commita (corrija antes);
#   2. se há mudanças não commitadas, commita tudo (menos __pycache__);
#   3. push para origin;
#   4. verify final (garante tree limpo + sincronizado).
#
# Sem argumento de mensagem e com mudanças pendentes, aborta — commit
# sem contexto é ruim. Sem mudanças, apenas verifica e dá push se
# houver commits locais à frente.
set -uo pipefail
cd "$(dirname "$0")/../.." || exit 1

msg="${1:-}"

echo "== 0/5 build =="
# rebuild ANTES do verify: assets go:embed alteram o binário e o
# check de frescor reprovaria o verify inicial sem necessidade.
bash scripts/bin/vine-build-stahc.sh >/dev/null || { echo "❌ build vine falhou"; exit 1; }
bash scripts/bin/uno-build-stahc.sh  >/dev/null || { echo "❌ build uno falhou"; exit 1; }

echo "== 1/5 verify =="
# git sujo é esperado aqui (o commit vem depois) — pula a seção git;
# o verify final, com tree limpo, roda completo
STAHC_VERIFY_SKIP_GIT=1 bash scripts/bin/stahc-verify.sh || {
  echo "❌ verify falhou — nada foi commitado. Corrija e rode de novo."
  exit 1
}

dirty=$(git status --porcelain | grep -v '__pycache__' || true)
if [ -n "$dirty" ]; then
  if [ -z "$msg" ]; then
    echo "❌ há mudanças não commitadas e nenhuma mensagem foi passada."
    echo "   Uso: bash scripts/bin/stahc-ship.sh \"tipo(escopo): descrição\""
    exit 1
  fi
  echo "== 2/4 commit =="
  git add -A -- ':!**/__pycache__' ':!**/*.pyc'
  git commit -m "$msg

Generated with [Devin](https://devin.ai)

Co-Authored-By: Devin <158243242+devin-ai-integration[bot]@users.noreply.github.com>"
else
  echo "== 2/4 commit == (nada a commitar)"
fi

echo "== 3/5 push =="
if [ "$(git rev-list --count @{u}..HEAD 2>/dev/null || echo 0)" -gt 0 ]; then
  git push || { echo "❌ push falhou"; exit 1; }
else
  echo "  (nada à frente de origin)"
fi

echo "== 4/5 deploy (relançamento dos dois nós) =="
# UI é go:embed — os binários já foram rebuildados no passo 0;
# relançar é o que faz o usuário ver a mudança na hora.
# relançamento pode falhar por race na porta/TUN — 1 retry após pausa
# sincroniza a cópia local do launcher no unoserver (a que pode ser
# executada manualmente) — drift já causou seed sem -endpoint (WG morto)
ssh -o ConnectTimeout=8 -o BatchMode=yes unoserver \
  'cp /mnt/Dados/projetos/stahc/scripts/bin/uno-launch-stahc.sh /mnt/usuarios/Dados/projetos/scripts/bin/uno-launch-stahc.sh' \
  || echo "⚠️ sync do launcher /mnt no unoserver falhou"
bash scripts/bin/vine-launch-stahc.sh >/dev/null 2>&1 \
  || { sleep 5; bash scripts/bin/vine-launch-stahc.sh >/dev/null 2>&1; } \
  || { echo "❌ relançamento vine falhou"; exit 1; }
ssh -o ConnectTimeout=8 -o BatchMode=yes unoserver \
  'bash /mnt/Dados/projetos/stahc/scripts/bin/uno-launch-stahc.sh' >/dev/null 2>&1 \
  || { sleep 5; ssh -o ConnectTimeout=8 -o BatchMode=yes unoserver \
       'bash /mnt/Dados/projetos/stahc/scripts/bin/uno-launch-stahc.sh' >/dev/null 2>&1; } \
  || { echo "❌ relançamento uno falhou"; exit 1; }
# heartbeat/presença/WG precisam de tempo após o relançamento —
# o seed (uno) sobe mais devagar que o join; 12s já flakou 2x
sleep 30

echo "== 5/5 verify final =="
bash scripts/bin/stahc-verify.sh
