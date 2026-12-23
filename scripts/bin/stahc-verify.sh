#!/usr/bin/env bash
# stahc-verify.sh — checagem pós-mudança (UI, scripts, malha, WG).
# Valida: git limpo, nós -ui nos dois lados, web UI no ar, shell único
# por máquina, geom.json são, binários mais novos que o código-fonte,
# presença bidirecional, overlay WireGuard com dados e o encerramento
# do app (diálogo "Deseja realmente sair?" + /api/quit).
# Uso: bash scripts/bin/stahc-verify.sh   (roda no vine; uno via ssh)
set -uo pipefail
cd "$(dirname "$0")/../.." || exit 1

PASS=0; FAIL=0; WARN=0
ok()   { PASS=$((PASS+1)); echo "  ✅ $1"; }
bad()  { FAIL=$((FAIL+1)); echo "  ❌ $1"; }
warn() { WARN=$((WARN+1)); echo "  ⚠️  $1"; }
hdr()  { echo "== $1 =="; }

echo "stahc-verify — $(date '+%F %T')"

# ---------- 1. Git: mudanças relevantes devem estar commitadas ----------
# STAHC_VERIFY_SKIP_GIT=1 pula esta seção (usado pelo stahc-ship.sh,
# que commita DEPOIS do verify — tree suja é o estado esperado ali)
if [ -z "${STAHC_VERIFY_SKIP_GIT:-}" ]; then
hdr "git"
dirty=$(git status --porcelain | grep -v '__pycache__' || true)
if [ -z "$dirty" ]; then
  ok "working tree limpo (sem mudanças não commitadas)"
else
  bad "mudanças não commitadas:"
  echo "$dirty" | sed 's/^/       /'
fi
behind=$(git rev-list --count HEAD..@{u} 2>/dev/null || echo "?")
ahead=$(git rev-list --count @{u}..HEAD 2>/dev/null || echo "?")
[ "$behind" = "0" ] && [ "$ahead" = "0" ] && ok "sincronizado com origin" \
  || warn "divergência com origin (behind=$behind ahead=$ahead) — push pendente?"
fi

# ---------- 2. Piso mínimo fixo presente no código e na doc ----------
hdr "tamanhos mínimos"
grep -q 'PANE_MIN' internal/ui/shell.py \
  && ok "PANE_MIN definido em shell.py" \
  || bad "PANE_MIN ausente em shell.py"
grep -q 'Mínimo' docs/ui-especificacoes.md \
  && ok "mínimos documentados em docs/ui-especificacoes.md" \
  || bad "docs/ui-especificacoes.md sem tabela de mínimos"
# pilha de toasts "baralho": passo diagonal de 10px por nível
# (TOAST_STEP em shell.py + descrição na doc)
grep -q 'TOAST_STEP = 10' internal/ui/shell.py \
  && grep -q 'restack_toasts' internal/ui/shell.py \
  && ok "pilha de toasts com passo de 10px (TOAST_STEP)" \
  || bad "shell.py sem TOAST_STEP=10/restack_toasts (pilha baralho)"
grep -q '10px' docs/ui-especificacoes.md \
  && ok "pilha de toasts documentada (10px)" \
  || bad "docs/ui-especificacoes.md sem a regra de 10px da pilha"

# ---------- 3. Binários mais novos que o fonte ----------
hdr "build"
for b in bin/stahc-vine bin/stahc-uno; do
  [ -f "$b" ] || { bad "$b não existe"; continue; }
  stale=$( { find cmd internal -name '*.go'; find internal/ui/static -type f; echo internal/ui/shell.py; } \
    2>/dev/null | while read -r f; do [ "$f" -nt "$b" ] && echo "$f"; done | tr '\n' ' ')
  [ -z "$stale" ] && ok "$b atualizado" || bad "$b MAIS VELHO que: $stale— rebuild pendente"
done

# ---------- 3b. Portabilidade: compilação cruzada ----------
# O core é multi-plataforma; símbolo de outro GOOS sem build tag
# quebra o cross-build (foi o caso do consoleLoop/termios).
hdr "portabilidade (cross-compile)"
mkdir -p /tmp/stahc-xbuild
for target in "windows amd64" "darwin arm64" "android arm64"; do
  set -- $target
  if GOOS=$1 GOARCH=$2 CGO_ENABLED=0 go build -o "/tmp/stahc-xbuild/stahc-$1-$2" ./cmd/stahc 2>/tmp/stahc-xbuild/err.log; then
    ok "compila para $1/$2"
  else
    bad "cross-build $1/$2 falhou: $(head -3 /tmp/stahc-xbuild/err.log | tr '\n' ' ')"
  fi
done
rm -rf /tmp/stahc-xbuild

# ---------- 4. Vine: nó -ui, web, shell único ----------
# Login gate: /api/* exige cookie de sessão. O nó grava um token de
# bootstrap em <storeDir>/ui-session (0600, root) — o verify autentica
# com ele em vez de manusear a senha (que vive só no auth.dat embutido).
VTOK=$(sudo -n cat /root/.config/stahc/ui-session 2>/dev/null || true)
UTOK=$(ssh -o ConnectTimeout=8 -o BatchMode=yes unoserver \
  'sudo -n cat /root/.config/stahc/ui-session 2>/dev/null' 2>/dev/null || true)
VC="Cookie: stahc_auth=${VTOK}"
UC="Cookie: stahc_auth=${UTOK}"

hdr "vine (stahc3 join)"
if pgrep -f 'bin/stahc-vine join' >/dev/null; then
  ok "processo stahc-vine join rodando"
  pgrep -af 'bin/stahc-vine join' | grep -q -- '-ui' \
    && ok "lançado com -ui" || bad "SEM flag -ui"
else
  bad "stahc-vine join NÃO está rodando"
fi
curl -sf -m 3 -H "$VC" http://127.0.0.1:38306/api/state >/dev/null \
  && ok "web UI responde em 127.0.0.1:38306" \
  || bad "web UI 38306 sem resposta"
# conta só o python do shell (o wrapper runuser também casa no -f)
nsh=$(pgrep -u sena -fc 'python3 /tmp/stahc-shell.*38306' || true)
[ "$nsh" = "1" ] && ok "1 shell GTK ativo (38306)" \
  || bad "shells GTK na 38306: $nsh (esperado 1 — duplicados competem pelas panes)"

# ---------- 5. Uno: nó -ui, web, shell único (via ssh) ----------
UNO_UI_PORT=$(ssh -o ConnectTimeout=5 -o BatchMode=yes unoserver "pid=\$(pgrep -f '[s]tahc-uno seed' | head -1); port=\$(grep -oE 'http://127\.0\.0\.1:[0-9]+' /home/sena/stahc-uno-run.log 2>/dev/null | tail -1 | grep -oE '[0-9]+$' || true); if [ -z \"\$port\" ] && [ -n \"\$pid\" ]; then   port=\$(ss -tlnp 2>/dev/null | awk -v p=\"pid=\$pid,\" '\$0 ~ p {match(\$4, /:([0-9]+)$/, m); print m[1]; exit}'); fi; echo \"\$port\"" 2>/dev/null || true)
UNO_UI_PORT=${UNO_UI_PORT:-38305}
hdr "unoserver (stahc0 seed)"
uno=$(ssh -o ConnectTimeout=8 -o BatchMode=yes unoserver "pgrep -af '[s]tahc-uno seed' | head -1; curl -sf -m 3 -H 'Cookie: stahc_auth=${UTOK}' 'http://127.0.0.1:${UNO_UI_PORT}/api/state' >/dev/null && echo WEB-OK || echo WEB-FAIL; echo \"shells:\$(pgrep -u sena -fc 'python3 /tmp/[s]tahc-shell.*${UNO_UI_PORT}' || true)\"" 2>/dev/null)
if [ -z "$uno" ]; then
  bad "ssh unoserver falhou ou sem resposta"
else
  echo "$uno" | grep -q 'stahc-uno seed' && echo "$uno" | grep -q -- '-ui' \
    && ok "stahc-uno seed rodando com -ui" || bad "nó uno ausente ou sem -ui"
  echo "$uno" | grep -q 'WEB-OK' \
    && ok "web UI responde em 127.0.0.1:${UNO_UI_PORT}" \
    || bad "web UI ${UNO_UI_PORT} sem resposta"
  nsh=$(echo "$uno" | grep -o 'shells:[0-9]*' | cut -d: -f2)
  [ "$nsh" = "1" ] && ok "1 shell GTK ativo (${UNO_UI_PORT})" \
    || bad "shells GTK na ${UNO_UI_PORT}: ${nsh:-?} (esperado 1)"
fi

# script de launch no uno roda de /mnt/usuarios/... (cópia local
# no unoserver, não o repo via SSHFS) — drift já causou seed sem
# -endpoint (WG morto). Compara o repo com a cópia que executa.
local_sum=$(md5sum scripts/bin/uno-launch-stahc.sh | cut -d' ' -f1)
remote_sum=$(ssh -o ConnectTimeout=8 -o BatchMode=yes unoserver \
  'md5sum /mnt/usuarios/Dados/projetos/scripts/bin/uno-launch-stahc.sh 2>/dev/null | cut -d" " -f1' 2>/dev/null)
[ -n "$remote_sum" ] && [ "$local_sum" = "$remote_sum" ] \
  && ok "uno-launch-stahc.sh sincronizado com /mnt" \
  || bad "uno-launch-stahc.sh diverge da cópia /mnt (local=$local_sum remoto=${remote_sum:-?}) — o launch usa a cópia local!"

# ---------- 5b. Paridade de estado (grupos) ----------
# groups.json vive no storeDir ($HOME/.config/stahc do nó = /root nos
# dois lados); sem ele o grupo existe no ACL mas não aparece na UI.
# Compara a lista servida pela API dos dois nós — deve ser idêntica.
hdr "paridade de estado (uno)"
vgroups=$(curl -sf -m 4 -H "$VC" http://127.0.0.1:38306/api/state 2>/dev/null \
  | python3 -c 'import json,sys; print(json.load(sys.stdin).get("groups"))' 2>/dev/null)
ugroups=$(ssh -o ConnectTimeout=8 -o BatchMode=yes unoserver \
  "curl -sf -m 4 -H 'Cookie: stahc_auth=${UTOK}' http://127.0.0.1:${UNO_UI_PORT}/api/state" 2>/dev/null \
  | python3 -c 'import json,sys; print(json.load(sys.stdin).get("groups"))' 2>/dev/null)
[ -n "$vgroups" ] && [ "$vgroups" = "$ugroups" ] \
  && ok "grupos idênticos nos dois nós ($vgroups)" \
  || bad "grupos divergem: vine=$vgroups uno=$ugroups (groups.json ausente no storeDir do uno?)"

# ---------- 5c. Login gate (/api/* exige sessão) ----------
# Sem cookie → 401; com o token de bootstrap (ui-session) → 200.
# A senha não aparece aqui: vive só no auth.dat embutido no binário.
hdr "login gate"
vcode=$(curl -s -o /dev/null -m 3 -w '%{http_code}' http://127.0.0.1:38306/api/state)
[ "$vcode" = "401" ] \
  && ok "vine: /api/state sem cookie → 401" \
  || bad "vine: /api/state sem cookie retornou $vcode (gate ausente?)"
ucode=$(ssh -o ConnectTimeout=8 -o BatchMode=yes unoserver \
  "curl -s -o /dev/null -m 3 -w '%{http_code}' http://127.0.0.1:${UNO_UI_PORT}/api/state" 2>/dev/null)
[ "$ucode" = "401" ] \
  && ok "uno: /api/state sem cookie → 401" \
  || bad "uno: /api/state sem cookie retornou ${ucode:-ssh falhou} (gate ausente?)"
for t in VTOK UTOK; do
  [ -n "${!t}" ] && ok "token ui-session presente ($t)" \
    || bad "ui-session vazio ($t) — nó sem login gate novo?"
done
curl -s -o /dev/null -m 3 -w '%{http_code}' http://127.0.0.1:38306/login.html \
  | grep -q 200 && ok "login.html servido" || bad "login.html sem resposta"
grep -q 'authGate' internal/ui/webui.go \
  && grep -q 'go:embed auth.dat' internal/ui/auth.go \
  && grep -q 'loginIn' internal/ui/static/default/login.html \
  && ok "authGate + auth.dat embutido + fade CSS no código" \
  || bad "peças do login gate ausentes no fonte"
# Presença só fica verde após login na UI (uiAuthed). O verify
# autentica via token bootstrap (ui-session) — senha nunca em script.
# warn (não bad): binário anterior ao bootstrap-login ainda não tem
# o endpoint; a checagem de presença seguinte é quem reprova de vez.
vb=$(curl -s -o /dev/null -m 3 -w '%{http_code}' -X POST \
  -H 'Content-Type: application/json' -d "{\"bootstrap\":\"$VTOK\"}" \
  http://127.0.0.1:38306/api/login)
[ "$vb" = "200" ] \
  && ok "vine: bootstrap login (UI autenticada → presença online)" \
  || warn "vine: bootstrap login → $vb (binário antigo? nó pode ficar offline p/ peers)"
ub=$(ssh -o ConnectTimeout=8 -o BatchMode=yes unoserver \
  "curl -s -o /dev/null -m 3 -w '%{http_code}' -X POST -H 'Content-Type: application/json' -d '{\"bootstrap\":\"${UTOK}\"}' http://127.0.0.1:${UNO_UI_PORT}/api/login" 2>/dev/null)
[ "$ub" = "200" ] \
  && ok "uno: bootstrap login (UI autenticada → presença online)" \
  || warn "uno: bootstrap login → ${ub:-ssh falhou} (binário antigo? nó pode ficar offline p/ peers)"

# ---------- 6. Persistência de posição+tamanho das janelas ----------
# shell.geom.json deve ter, por pane, [x, y, w, h] (ou +flag de
# maximizado): coordenadas em faixa sã e tamanho >= piso absoluto.
# O shell.py precisa ter o código de restore (move/resize do geom).
hdr "persistência de geometria"
grep -q 'geom.get(pid' internal/ui/shell.py \
  && grep -q 'win.resize' internal/ui/shell.py \
  && ok "shell.py restaura posição/tamanho do geom" \
  || bad "shell.py sem restore de geometria (move/resize)"

GEOM_CHECK='
import json, sys, os, time
p = sys.argv[1]
try:
    d = json.load(open(p))
except Exception as e:
    sys.exit("inválido: %s" % e)
if not d:
    sys.exit("vazio")
for pid, v in d.items():
    if not isinstance(v, list) or len(v) not in (4, 5):
        sys.exit("pane %r com formato errado: %r" % (pid, v))
    x, y, w, h = v[0], v[1], v[2], v[3]
    if not all(isinstance(n, (int, float)) for n in (x, y, w, h)):
        sys.exit("pane %r com valores não numéricos" % pid)
    if abs(x) > 20000 or abs(y) > 20000:
        sys.exit("pane %r com posição absurda: %r" % (pid, v))
    if w < 200 or h < 200:
        sys.exit("pane %r abaixo do piso absoluto: %r" % (pid, v))
age = time.time() - os.path.getmtime(p)
if age > 86400:
    print("STALE")
sys.exit(0)
'

for f in /home/sena/.config/stahc/shell.geom.json; do
  out=$(python3 -c "$GEOM_CHECK" "$f" 2>&1); rc=$?
  if [ $rc -eq 0 ]; then
    ok "geom vine persiste posição+tamanho ($(python3 -c "import json;print(len(json.load(open('$f'))))" 2>/dev/null) panes)"
    [ "$out" = "STALE" ] && warn "geom vine não gravado há >24h (janela fechada ou save_geom parado?)"
  else
    bad "geom vine: $out"
  fi
done

uout=$(ssh -o ConnectTimeout=8 -o BatchMode=yes unoserver \
  'python3 - /home/sena/.config/stahc/shell.geom.json' 2>&1 <<'PY'
import json, sys, os, time
p = sys.argv[1]
try:
    d = json.load(open(p))
except Exception as e:
    sys.exit("inválido: %s" % e)
if not d:
    sys.exit("vazio")
for pid, v in d.items():
    if not isinstance(v, list) or len(v) not in (4, 5):
        sys.exit("pane %r formato errado: %r" % (pid, v))
    x, y, w, h = v[:4]
    if not all(isinstance(n, (int, float)) for n in (x, y, w, h)):
        sys.exit("pane %r não numérico" % pid)
    if abs(x) > 20000 or abs(y) > 20000:
        sys.exit("pane %r posição absurda" % pid)
    if w < 200 or h < 200:
        sys.exit("pane %r abaixo do piso" % pid)
if time.time() - os.path.getmtime(p) > 86400:
    print("STALE")
PY
)
urc=$?
if [ $urc -eq 0 ]; then
  ok "geom uno persiste posição+tamanho"
  [ "$uout" = "STALE" ] && warn "geom uno não gravado há >24h"
elif [ -z "$uout" ]; then
  bad "geom uno inacessível (ssh/python)"
else
  bad "geom uno: $uout"
fi

# ---------- 7. Presença bidirecional vine <-> uno ----------
# Cada lado deve ver o ip_fixo do outro como contato ONLINE —
# sem isso a UI mostra o outro usuário vermelho (presença é
# heartbeat TCP ip_fixo:7777, com fallback p/ endpoint tailscale).
hdr "presença bidirecional"
# baixa os dois states e compara aqui
vstate=$(curl -sf -m 4 -H "$VC" http://127.0.0.1:38306/api/state 2>/dev/null)
ustate=$(ssh -o ConnectTimeout=8 -o BatchMode=yes unoserver \
  "curl -sf -m 4 -H 'Cookie: stahc_auth=${UTOK}' http://127.0.0.1:${UNO_UI_PORT}/api/state" 2>/dev/null)
if [ -z "$vstate" ] || [ -z "$ustate" ]; then
  bad "não foi possível ler /api/state dos dois lados"
else
  pres=$(python3 -c '
import json, sys
v = json.loads(sys.argv[1]); u = json.loads(sys.argv[2])
def sees(me, other):
    # present = heartbeat cru (online pode ser false por Invisível)
    return any(c.get("ip") == other["my_ip"] and c.get("present", c.get("online"))
               for c in me.get("contacts", []))
print("vine->uno:%s uno->vine:%s" % (sees(v,u), sees(u,v)))
' "$vstate" "$ustate")
  echo "  $pres"
  case "$pres" in
    *vine-\>uno:True*uno-\>vine:True*|*"vine->uno:True uno->vine:True"*) ok "presença verde nos dois sentidos" ;;
    *) bad "presença assimétrica: $pres (um lado vê o outro vermelho)" ;;
  esac

  # perfil propagado: my_name preenchido nos dois lados e o contato
  # do peer exibindo o alias recebido via PRESENCE (PeerInfo.alias)
  prof=$(python3 -c '
import json, sys
v = json.loads(sys.argv[1]); u = json.loads(sys.argv[2])
def peer_name(me, other_ip):
    for c in me.get("contacts", []):
        if c.get("ip") == other_ip:
            return c.get("name") or ""
    return ""
vn = peer_name(v, u["my_ip"]); un = peer_name(u, v["my_ip"])
# avatar: toda entrada de contato carrega a flag "avatar"
# (PeerInfo.avatar propagado no heartbeat)
av = all("avatar" in c for c in v.get("contacts", [])) and \
     all("avatar" in c for c in u.get("contacts", []))
# contatos únicos por ip_fixo (blocks.Add faz dedupe; repetição =
# regressão que já gerou "usuários fantasmas" na lista)
def dup(me):
    ips = [c.get("ip") for c in me.get("contacts", [])]
    return len(ips) != len(set(ips))
dupok = not dup(v) and not dup(u)
ok = bool(v.get("my_name")) and bool(u.get("my_name")) and bool(vn) and bool(un) and av and dupok
print("my_name:%s/%s peer-name:%s/%s avatar-key:%s dup-free:%s" % (v.get("my_name"), u.get("my_name"), vn, un, av, dupok))
sys.exit(0 if ok else 1)
' "$vstate" "$ustate") && prof_rc=0 || prof_rc=$?
  echo "  $prof"
  [ "$prof_rc" = "0" ] \
    && ok "perfil propagado (my_name + alias + flag avatar via PRESENCE)" \
    || bad "perfil não propagado: $prof"

fi

# logout via bootstrap → presença deve cair p/ offline na hora
# (markOffline no receptor). Deixa os nós no estado natural:
# "offline até alguém logar na UI de verdade". Se o usuário
# estiver logado de verdade, uiAuthed segura o online — o
# verifyAuthed saindo não derruba (SetVerifyAuthed é OR).
curl -s -o /dev/null -m 3 -X POST -H 'Content-Type: application/json' \
  -d "{\"bootstrap\":\"$VTOK\",\"logout\":true}" \
  http://127.0.0.1:38306/api/login
ssh -o ConnectTimeout=8 -o BatchMode=yes unoserver \
  "curl -s -o /dev/null -m 3 -X POST -H 'Content-Type: application/json' -d '{\"bootstrap\":\"${UTOK}\",\"logout\":true}' http://127.0.0.1:${UNO_UI_PORT}/api/login" \
  >/dev/null 2>&1
sleep 3
vstate2=$(curl -sf -m 4 -H "$VC" http://127.0.0.1:38306/api/state 2>/dev/null)
ustate2=$(ssh -o ConnectTimeout=8 -o BatchMode=yes unoserver \
  "curl -sf -m 4 -H 'Cookie: stahc_auth=${UTOK}' http://127.0.0.1:${UNO_UI_PORT}/api/state" 2>/dev/null)
if [ -n "$vstate2" ] && [ -n "$ustate2" ]; then
  off=$(python3 -c '
import json, sys
v = json.loads(sys.argv[1]); u = json.loads(sys.argv[2])
def sees(me, other):
    return any(c.get("ip") == other["my_ip"] and c.get("present", c.get("online"))
               for c in me.get("contacts", []))
print("vine->uno:%s uno->vine:%s" % (sees(v,u), sees(u,v)))
' "$vstate2" "$ustate2")
  case "$off" in
    *False*False*) ok "pós-logout bootstrap: presença offline nos dois sentidos ($off)" ;;
    *) warn "pós-logout bootstrap: presença ainda online? $off (login real ativo ou propagação lenta)" ;;
  esac
else
  warn "não foi possível reler /api/state p/ checar offline pós-logout"
fi

# ---------- 7b. Avatar propagado, file picker e toast de online ----------
hdr "avatar, file picker e toast"
grep -q 'avatar = 8' proto/stahc.proto \
  && grep -qE 'Avatar +\[\]byte' internal/protocol/pb/stahc.pb.go \
  && ok "PeerInfo.avatar (campo 8) no proto + pb.go" \
  || bad "PeerInfo.avatar ausente — regenerar pb.go (ver AGENTS.md)"
eps_ok=1
for ep in peer-avatar avatar-thumb fs/list fs/file recado; do
  grep -q "\"/api/$ep\"" internal/ui/webui.go || eps_ok=0
done
[ "$eps_ok" = "1" ] \
  && ok "endpoints /api/peer-avatar, /avatar-thumb, /fs/*, /recado" \
  || bad "endpoint de avatar/fs/recado ausente em webui.go"
grep -q 'onlineSeq' internal/ui/toast.go \
  && ok "toast de online com id único (dispara em todo retorno)" \
  || bad "toast.go sem onlineSeq — retorno pode não reavisar"
grep -q 'avatar-thumb' internal/ui/static/default/assets/js/contacts.js \
  && ok "editor de foto gera miniatura p/ propagar (PeerInfo.avatar)" \
  || bad "contacts.js não envia /api/avatar-thumb"
# agenda local: dedupe por ip no blocks.Add e SEM auto-add de
# remetente (lista só com contatos criados pelo usuário)
grep -q 'aliasedExists' internal/blocks/blocks.go \
  && ok "blocks.Add deduplica contatos por ip_fixo" \
  || bad "blocks.Add sem dedupe — contatos podem repetir na lista"
! grep -q 'AddContact(m.De)' internal/mesh/server.go \
  && ok "sem auto-add de remetente (contatos só explícitos)" \
  || bad "server.go voltou a auto-adicionar remetente como contato"

# ---------- 7b. Rail de abas e rodapé (UI contatos) ----------
hdr "rail de abas, busca e rodapé"
H=internal/ui/static/default/contacts.html
J=internal/ui/static/default/assets/js/contacts.js
C=internal/ui/static/default/assets/css/style.css
# sem caixa Recados e sem rodapé separado — busca dentro do pane
grep -q 'pane-search' "$H" && ! grep -q 'wlm-footer\|recados-box' "$H" \
  && ok "busca dentro da caixa de usuários; sem Recados/rodapé" \
  || bad "contacts.html: pane-search ausente ou Recados/rodapé voltou"
# rail retrátil: nasce fechada e tem o toggle «/»
grep -q 'railToggle' "$J" && grep -q "classList.add('collapsed')" "$J" \
  && grep -q '\.collapsed' "$C" \
  && ok "coluna de abas retrátil e nasce fechada" \
  || bad "railToggle/collapsed ausente — coluna não retrai ou nasce aberta"
# ícones: 5 slots; "Contatos" ativo (ícone colorido) e os outros 4 cinza (-off)
off=$(grep -cE 'tab-.*-off\.(svg|png)' "$H" || true)
slots=$(grep -c 'class="tab-slot' "$H" || true)
active=$(grep -c 'class="tab-slot active"' "$H" || true)
[ "$off" = "4" ] && [ "$slots" = "5" ] && [ "$active" = "1" ] \
  && ok "rail: Contatos ativo, 4 ícones cinza (-off), sem duplicado" \
  || bad "rail: off=$off slots=$slots active=$active (esperado 4/5/1)"
# caixa de usuários elástica: inner-frame é flex coluna
grep -A5 'contacts-ui .wlm-inner-frame' "$C" | grep -q 'flex-direction: column' \
  && ok "caixa de usuários elástica (inner-frame flex)" \
  || bad "wlm-inner-frame sem flex column — lista não acompanha a janela"

# ---------- 8. Overlay WireGuard carrega dados (não só handshake) ----------
# ip_fixo dos peers só é alcançável DENTRO do túnel WG stahc —
# ping ok prova que pacotes IP atravessam o TUN nos dois sentidos.
# (Presença verde sozinha não basta: o fallback tailscale a mascara.)
hdr "overlay WireGuard"
ping -6 -c1 -W3 fd00:57ac::2 >/dev/null 2>&1 \
  && ok "vine -> fd00:57ac::2 (stahc0) via WG" \
  || bad "ping fd00:57ac::2 falhou — overlay WG sem dados (vine->uno)"
ssh -o ConnectTimeout=8 -o BatchMode=yes unoserver \
  'ping -6 -c1 -W3 fd7a:115c:a1e0::b436:3306 >/dev/null 2>&1' \
  && ok "uno -> fd7a:115c:a1e0::b436:3306 (stahc3) via WG" \
  || bad "ping fd7a:115c:a1e0::b436:3306 falhou no uno — overlay WG sem dados (uno->vine)"
# ip_fixo em range tailscale precisa de ip rule -> main, senão o
# retorno sai por tailscale0 (regra 5270->tabela 52) e o túnel fica
# assimétrico. AddRoute cria a regra automaticamente (pref 5200).
ssh -o ConnectTimeout=8 -o BatchMode=yes unoserver \
  'ip -6 rule show | grep -q "to fd7a:115c:a1e0::b436:3306 .*lookup main"' \
  && ok "uno: ip rule do ip_fixo do vine -> main (roteamento WG simétrico)" \
  || bad "uno: falta ip rule p/ fd7a:115c:a1e0::b436:3306 — retorno pode sair por tailscale0"

# ---------- 9. Encerramento do app (diálogo "Deseja realmente sair?") ----------
# Fechar a janela de contatos deve perguntar (Cancelar/Sim); /api/quit
# deve existir no código (o binário ser mais novo que webui.go já é
# checado acima).
hdr "encerramento do app"
grep -q 'on_delete_contacts' internal/ui/shell.py \
  && grep -q 'Deseja realmente sair?' internal/ui/shell.py \
  && ok "shell.py tem diálogo de saída na janela contacts" \
  || bad "shell.py sem diálogo de encerramento (on_delete_contacts)"
grep -q '"/api/quit"' internal/ui/webui.go \
  && ok "/api/quit registrado em webui.go" \
  || bad "webui.go sem endpoint /api/quit"
# offline imediato: quit deve fazer BroadcastOffline e o receptor
# deve ter markOffline; a página "Deslogando!" deve existir
grep -q 'BroadcastOffline' internal/mesh/server.go \
  && grep -q 'markOffline' internal/mesh/server.go \
  && grep -q 'BroadcastOffline' internal/ui/webui.go \
  && ok "offline imediato no quit (BroadcastOffline + markOffline)" \
  || bad "sem BroadcastOffline/markOffline — quit não avisa offline na hora"
[ -f internal/ui/static/default/deslogando.html ] \
  && ok "deslogando.html presente (tela 'Deslogando!')" \
  || bad "deslogando.html ausente — tela de saída quebrada"
grep -q 'deslogando.html' internal/ui/shell.py \
  && ok "shell.py carrega deslogando.html no Sair" \
  || bad "shell.py não referencia deslogando.html"
# (sem teste vivo do /api/quit: um POST mataria o nó de propósito —
# o comportamento foi validado manualmente via curl + observação do
# offline no outro lado)

# ---------- resumo ----------
echo
echo "== resultado: $PASS ok, $WARN avisos, $FAIL falhas =="
[ "$FAIL" -eq 0 ]
