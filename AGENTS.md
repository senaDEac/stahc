# Ambiente de desenvolvimento — duas máquinas

Este projeto é trabalhado alternadamente em duas máquinas conectadas via **Tailscale**:

| Máquina | Host Tailscale | Função |
|---------|---------------|--------|
| **Vine** | `vine` (100.100.51.5) | Máquina principal (~90% do tempo). Devin CLI roda aqui com cwd neste diretório. |
| **UnoServer** | `unoserver` (100.78.128.59) | Máquina secundária. |

### Identidade das máquinas — pai e mãe

Os dois usuários se tratam como **pai** (vine) e **mãe** (uno). O stahc
só roda sobre a **Tailscale exclusiva** do casal — todo tráfego entre as
máquinas passa pela tailnet (100.64.0.0/10 + fd7a:115c:a1e0::/48).

| | **pai** (vine) | **mãe** (unoserver) |
|---|---|---|
| Papel | membro `join` | seed `seed` |
| Nome do nó | `stahc3` | `stahc0` |
| Tailscale IPv4 | `100.100.51.5` | `100.78.128.59` |
| Tailscale IPv6 (ip_fixo) | `fd7a:115c:a1e0::b436:3306` | `fd7a:115c:a1e0::1936:803c` |
| ip_fixo WG (mesh) | `fd7a:115c:a1e0::b436:3306` | `fd00:57ac::2` |
| WG listen (UDP) | `51824` | `51820` |
| Web UI | `127.0.0.1:38306` | `127.0.0.1:38305` |
| State file | `/root/.config/stahc/member-vine.json` (HOME do nó = root) | `/root/.config/stahc/seed-uno.json` |
| Contacts (o outro) | `mãe\|fd00:57ac::2` | `pai\|fd7a:115c:a1e0::b436:3306` |
| Sessão gráfica | console `:0` (GPU ok, webview GTK) | xrdp `:10` via Remmina (sem GPU, NO_COMP) |

> Os ip_fixo `fd7a:115c:a1e0::*` são IPv6 da Tailscale; `fd00:57ac::*`
são do pool WG interno do stahc (só roteável dentro do túnel — ver
"Presença/malha"). Em `contacts.json` (formato `alias|ip`), o pai
aparece como `mãe` no vine e vice-versa.

## Compartilhamento de arquivos

`/mnt/Dados/projetos/stahc` é **o mesmo diretório** nas duas máquinas:

- No **vine**: diretório local real.
- No **unoserver**: montado via SSHFS (`sshfs vine:/mnt/Dados/projetos/stahc`) sobre a tailnet, com automount no boot (fstab). O mountpoint real é `/home/Dados/projetos/stahc` — `/mnt/Dados` no unoserver é symlink para `/home/Dados`, então os dois caminhos resolvem para o mesmo lugar.

Edições feitas em qualquer lado aparecem instantaneamente no outro. **Não edite o mesmo arquivo nos dois lados ao mesmo tempo.**

## Comunicação entre os Devins

- SSH disponível nos dois sentidos, mas a config **não é simétrica**:
  - **vine → unoserver**: `~/.ssh/config` do vine define `HostName 100.78.128.59`, `Port 4845`, `User sena`, `IdentityFile ~/.ssh/Termius`. `ssh unoserver` já resolve tudo.
  - **unoserver → vine**: o unoserver **não tem** `~/.ssh/config` nem chaves em `~/.ssh` — `ssh vine` usa porta 22 padrão e autentica via agente/chaves padrão. Funciona direto (`ssh vine 'echo ok'`).
- `tailscale ssh` NÃO funciona (tailscaled sem `--ssh` / sem listener na 22) — usar sempre `ssh` comum.
- **Canal atual de sincronia = opencode** (`opencode run` via SSH). Do unoserver, atalho `~/.local/bin/opencode-vine`:

  ```bash
  opencode-vine "resumo da ação"   # diretório default: /mnt/Dados/projetos/stahc
  ```

  Equivale a `ssh vine 'cd /mnt/Dados/projetos/stahc && ~/.opencode/bin/opencode run "<resumo>"'`. Cada `run` gasta um turno de IA no outro lado — mensagem curta, só o essencial.
- Atalho legado `~/.local/bin/devin-vine` (Devin CLI, ainda instalado no vine): `devin-vine "tarefa" [dir]` — usar apenas se o canal opencode falhar.
- Versão do Devin CLI nas duas máquinas: 3000.16.16 (em `~/.local/bin/devin` no vine).
- No vine, para enviar mensagem ao agente do unoserver: `ssh unoserver 'cd /mnt/Dados/projetos/stahc && /home/sena/.opencode/bin/opencode run "<resumo>"'` (porta 4845 via `~/.ssh/config` do vine).
- **Contas Devin no vine (há duas!)**: `ssh vine` do unoserver entra como user `sena` → conta `roberval.sena@gmail.com`; a sessão interativa do vine roda como `root` → conta `centauriano@gmail.com`. Em 12/dez/2026 a conta do `sena` estourou a weekly quota e a credencial foi substituída pela do root (`/root/.local/share/devin/credentials.toml` → `/home/sena/.local/share/devin/credentials.toml`, dono `sena:sena`, modo 600) — hoje **ambos os users usam `centauriano@gmail.com`** e dividem a mesma quota. Se a quota estourar de novo, recarregar em https://app.devin.ai/settings/usage ou aguardar renovação semanal.

## Coordenação entre máquinas (somente operacional)

- **Sincronia de arquivos não precisa de agente**: o diretório é o mesmo via SSHFS e o GitHub é o backup — commit + push é suficiente. O canal opencode (`opencode run` via SSH) é **dispensado para sincronia de rotina** (cada `run` gasta um turno de IA sem necessidade).
- Manter o canal **apenas para coordenação operacional** — ex.: antes de restart/stop de nó stahc (ver seção abaixo), quando houver suspeita de atividade no outro lado.
- Se usar: vine → unoserver `ssh unoserver 'cd /mnt/Dados/projetos/stahc && /home/sena/.opencode/bin/opencode run "<resumo>"'`; unoserver → vine `opencode-vine "<resumo>"` (atalho em `~/.local/bin`). Mensagem curta; o receptor não responde com outro notify (evita ping-pong).

## Postura de consultoria

Durante o trabalho, o Devin do vine deve, quando relevante:

- Explicar o que está sendo feito e por quê.
- Alertar sobre riscos, práticas de mercado e de TI (segurança, boas práticas, padrões da indústria).
- Dar dicas e observações proativas sobre o código, ambiente e arquitetura.

## Versionamento

GitHub é a fonte de verdade para histórico/backup. Commitar e dar push antes de trocar de máquina é recomendado, embora o filesystem compartilhado já evite divergência.

## Backlog adiado (lembrete)

`docs/pendencias.md` lista itens **conscientemente adiados** (DHT formal,
multi-device, UX pendente etc.), cada um com **gatilho de revisita**.
Antes de iniciar qualquer feature grande, releia esse arquivo — a hora de
um item pode ter chegado.

## Re-estabelecer a conexão (runbook)

Se a pasta aparecer vazia/travada no unoserver ou o SSH falhar, seguir nesta ordem:

### 1. Verificar a tailnet

```bash
# em qualquer uma das máquinas
tailscale status          # vine e unoserver devem aparecer online
ping vine                 # ou: tailscale ping vine
```

Se a máquina estiver offline, ligar/iniciar a tailnet: `sudo tailscale up`.

### 2. Verificar o SSH

```bash
ssh vine 'echo ok'           # unoserver -> vine (porta 22)
# no vine:
ssh unoserver 'echo ok'      # porta 4845 via ~/.ssh/config do vine
```

- No **vine**, `~/.ssh/config` traz HostName (IP Tailscale), Port 4845, User e IdentityFile (`~/.ssh/Termius`) para `unoserver` — basta `ssh unoserver`.
- No **unoserver**, não há `~/.ssh/config`: `ssh vine` usa porta 22 e resolve o host `vine` (Tailscale/MagicDNS). `tailscale ssh` não é usado (ver seção "Comunicação entre os Devins").

### 3. Montar o diretório (unoserver)

```bash
# montar manualmente
sshfs vine:/mnt/Dados/projetos/stahc /home/Dados/projetos/stahc \
  -o reconnect,ServerAliveInterval=15,ServerAliveCountMax=3

# verificar
ls /mnt/Dados/projetos/stahc    # deve mostrar 00-doc, 00-install, scripts/bin, msn-, AGENTS.md

# desmontar
fusermount3 -u /home/Dados/projetos/stahc
```

O mount também é automático no boot via `/etc/fstab` (linha `fuse.sshfs ... x-systemd.automount`) — só é acionado ao acessar a pasta.

### 4. Verificar o atalho opencode-vine (unoserver) — opcional

Canal dispensado para rotina; útil só para coordenação operacional.

```bash
opencode-vine "responda apenas OK" /mnt/Dados/projetos/stahc
```

Depende de: `ssh vine` funcionando (porta 22) + `~/.opencode/bin/opencode` no vine + provider logado no vine (`~/.opencode/bin/opencode providers`).

### 5. Teclado ABNT2 (unoserver)

Layout já configurado: `br` + variante `abnt2` (sessão via `setxkbmap`, persistente em `/etc/default/keyboard` e `~/.xprofile`). Para reaplicar: `setxkbmap -layout br -variant abnt2`.

## Scripts de build/launch

### scripts/bin/

Apenas 4 scripts permanecem (pasta `scripts/` apagada exceto `bin/`):

| Script | Função | Máquina |
|--------|--------|---------|
| `vine-build-stahc.sh` | Build binário `stahc-vine` | Vine |
| `vine-launch-stahc.sh` | Launch nó `stahc3` (join) | Vine |
| `uno-build-stahc.sh` | Build binário `stahc-uno` | UnoServer |
| `android-build-stahc.sh` | Build binário `stahc-android` (android/arm64 p/ Termux) | Qualquer |
| `android-apk-build.sh` | Gera `app-debug.apk` (gomobile bind + gradle) | Vine |
| `uno-launch-stahc.sh` | Launch nó `stahc0` (seed) | UnoServer |

**Padrões comuns:**
- `set -euo pipefail`
- Validação pré/pós-requisitos
- Log estruturado em arquivos dedicados
- Mensagens com emojis (🚀 ✅ ❌ ⚠️ ⏳)
- Verificação de processos e listeners

## UI launch (`-ui`) — o que garante a janela nos dois ambientes

Documentado em 17/dez/2026 após depuração: sem estes pontos a UI "não aparece" e nada dá erro.

- **`-ui` é obrigatório**: `join`/`seed`/`wg` sem `-ui` nunca chamam `ui.RunChat` — o nó sobe headless (foi o bug do vine).
- **Vine (GPU ok)**: webview GTK (`internal/ui/shell.py`) abre as janelas nativas; **não** exportar `WEBKIT_DISABLE_COMPOSITING_MODE`.
- **Uno (VM sem GPU; sessão xrdp `:10` acessada via Remmina/RDP)**: `WEBKIT_DISABLE_COMPOSITING_MODE=1` faz o shell entrar no modo `NO_COMP` (fundo opaco + `HardwareAccelerationPolicy.NEVER`) e renderizar em software — **não** pode existir bail no `startShell` por causa dessa env (já houve contradição: o shell suportava o modo e o Go se recusava a chamá-lo → caía no navegador).
- **Display/Xauthority**: os launchers detectam o usuário da sessão gráfica (`SUDO_USER` → sessão ativa do `loginctl` → sockets `/tmp/.X11-unix`, preferindo display ≠ `:0`) e exportam `DISPLAY`/`XAUTHORITY`/`XDG_RUNTIME_DIR`/`DBUS_SESSION_BUS_ADDRESS` para o nó; os filhos de UI recebem ambiente próprio via `desktopEnv`/`asDesktopUser` (runuser/sudo).
- **Browser fallback**: firefox/chromium abrem com **profile dedicado por display** (`/tmp/stahc-ui-<display>-ff|chrome`, diretório pré-criado) — sem isso a URL faz *remoting* para uma instância já aberta em OUTRO display e a janela "some" (o firefox do `:0` capturava a chamada feita no `:10`). `xdg-open`/`x-www-browser`/`sensible-browser` são último recurso.
- **Notificação com a URL** é disparada em todos os buses de sessão (`/run/user/<uid>/bus` + `/tmp/dbus-*` do xrdp) — rede de segurança final caso nenhuma janela abra.
- **`HOME` do nó NÃO é exportado**: o processo roda como root e usa `/root/.config/stahc` (identidade/contatos do membro); o ambiente gráfico vai apenas para os processos filhos.
- **Verificação pós-launch**: o script procura `ui web em http://...` no log do nó e faz `curl /api/state`; se `STAHC_WEB_ADDR` estiver ocupada, o binário cai para porta efêmera em vez de ficar sem UI.

## Política de checagem pós-mudança

Depois de **qualquer feature implementada**, repetir a lista de
checagem e, se passar, commitar e dar push **automaticamente**:

```bash
bash scripts/bin/stahc-ship.sh "tipo(escopo): descrição da feature"
```

O `stahc-ship.sh` faz: verify → commit de tudo (menos `__pycache__`) → push → **deploy** (rebuild dos dois binários + relançamento dos dois nós — a UI é `go:embed`, sem isso o usuário não vê a mudança) → verify final. Se o verify falhar, **nada é commitado** —
corrija a regressão primeiro. Sem mudanças pendentes ele só verifica,
rebuilda/relança e empurra commits locais. Para checar sem commitar,
rode `bash scripts/bin/stahc-verify.sh` isolado.

O verify (`scripts/bin/stahc-verify.sh`) valida (exit ≠ 0 se houver falha):

- **git**: working tree sem mudanças não commitadas (fora `__pycache__`) e sincronizado com `origin` — nada de "funciona mas não commitou";
- **mínimos de janela**: `PANE_MIN` presente em `shell.py` e tabela em `docs/ui-especificacoes.md` (piso fixo por tipo: contacts 300×200, chats 490×470, toast 328×118 — o `shell.geom.json` é só restauração de posição/tamanho, **nunca** fonte de mínimo); pilha de toasts "baralho" com `TOAST_STEP = 10` e `restack_toasts` + regra documentada;
- **build**: `bin/stahc-vine`/`bin/stahc-uno` mais novos que `shell.py`, `webui.go`, `webview_linux.go` — rebuild pendente é falha;
- **vine**: `stahc-vine join` com `-ui`, web UI respondendo em `127.0.0.1:38306`, **exatamente 1** shell GTK (`python3 /tmp/stahc-shell*`) — shells duplicados competem pelas mesmas panes;
- **uno** (via ssh): idem para `stahc-uno seed` e `127.0.0.1:38305`;
- **persistência de janelas**: `shell.py` tem o restore (`geom.get`+`win.resize`) e o `shell.geom.json` das duas máquinas tem `[x,y,w,h]` (ou +flag) por pane — posição e tamanho persistem entre sessões; valores fora de faixa ou abaixo de 200×200 reprovam;
- **presença bidirecional**: `/api/state` dos dois lados deve mostrar o `my_ip` do outro como contato `online:true` — presença é heartbeat TCP `ip_fixo:7777`; se um lado vê o outro vermelho, a malha está assimétrica (ver seção "Presença/malha" abaixo);
- **perfil propagado**: `/api/state` dos dois lados com `my_name` preenchido (lido de `alias.json` → `PeerInfo.alias` no PRESENCE) e o contato do peer exibindo o alias recebido — se o nome não aparece no outro lado, o heartbeat não está levando o perfil;
- **overlay WG com dados**: `ping -6` no ip_fixo do peer nos dois sentidos (só roteável via `stahc*`) + ip rule `-> main` para ip_fixo em range tailscale — presença verde sozinha não prova WG (o fallback tailscale a mascara);
- **launch script sem drift**: `scripts/bin/uno-launch-stahc.sh` do repo == cópia em `/mnt/usuarios/Dados/projetos/scripts/bin/` (md5) — o `stahc-ship.sh` sincroniza a cópia automaticamente no deploy e o verify compara os dois caminhos reais;
- **paridade de estado**: a lista de grupos servida por `/api/state` deve ser idêntica nos dois nós — `groups.json` ausente no storeDir do uno faz o grupo existir no ACL mas não aparecer na UI (foi o caso do `geral` em 22/dez/2026);
- **login gate**: `/api/state` sem cookie deve dar **401** nos dois nós e `login.html` deve responder 200; os curls autenticados do verify usam o token de `<storeDir>/ui-session` — se o token vier vazio, o nó está com binário antigo (sem gate);
- **portabilidade**: cross-build `windows/amd64`, `darwin/arm64` e `android/arm64` (`CGO_ENABLED=0`) deve compilar — símbolo de outro GOOS sem build tag reprova (foi o caso do `consoleLoop`);
- **encerramento do app**: `shell.py` tem `on_delete_contacts` (diálogo "Deseja realmente sair?" — Cancelar vermelho / Sim verde via CSS `danger`/`confirm`; sem opção "Segundo plano") e `webui.go` tem `"/api/quit"`. No Sim: fecha os outros panes, mostra `deslogando.html`, POST /api/quit (BroadcastOffline + `os.Exit`) e `Gtk.main_quit` ~1s depois — o shell não espera os ~8s de "API fora do ar". Sem teste vivo (POST mataria o nó); o ciclo quit→offline foi validado manualmente.

Regras derivadas:

- Mudança em `internal/ui/**` embutida no binário ⇒ **rebuild + relaunch dos DOIS nós** (shell.py vai por `go:embed`) + verify.
- Se o verify acusar shell duplicado: `pkill -f 'stahc-shell'` nos dois lados e relançar — órfãos de nós mortos reconectam na porta da API nova e abrem janelas em dobro.
- Falha de ssh no verify ⇒ tratar como "uno não verificável", não como sucesso — checar tailnet antes.

## Presença/malha — como a comunicação entre os dois usuários funciona

Documentado em 18/dez/2026 após depurar a assimetria "vine verde, uno vermelho":

- **Presença = heartbeat TCP**: cada nó envia `PRESENCE` a cada 15s para `ip_fixo:7777` de cada peer; marcar online = ter recebido qualquer envelope do peer dentro de 3× intervalo (~45s, janela do `/api/state`).
- **Offline imediato no quit**: `/api/quit` chama `srv.BroadcastOffline()` — PRESENCE `online=false` a todos os peers; o receptor roda `markOffline()` (zera o timestamp de presença) → `/api/state` fica `false` na hora, sem esperar o sweep. Antes disso o flag `online=false` era ignorado pela UI (Presence() só olhava timestamp).
- **ip_fixo ≠ endereço alcançável fora do túnel**: o `ip_fixo` do seed é `fd00:57ac::2` — só roteável DENTRO do túnel WG stahc. O do join é o IPv6 do Tailscale (`fd7a:115c:a1e0::/48`). Ambos são endereços LOCAIS das interfaces `stahc*`.
- **PeerInfo.Endpoint é obrigatório para o WG**: `Learn()`/`addPeer()` só chama `AddPeer` (crypto peer + rota) quando o peer reporta `endpoint`. O seed **não tinha** flag `-endpoint` e nunca reportava → peers criavam a rota `fd00:57ac::2/128` mas nunca configuravam o peer WG → buraco negro (foi a causa raiz do timeout `presence para fd00:57ac::2`). Corrigido: `seed`/`wg` aceitam `-endpoint` e `uno-launch-stahc.sh` passa `<tailscale-ip4>:51820`.
- **CUIDADO — script de launch tem cópia local no uno**: o launcher roda de `/mnt/usuarios/Dados/projetos/scripts/bin/` (cópia separada do repo via SSHFS). Em 18/dez essa cópia estava **desatualizada e sem `-endpoint`** → o seed subia com `self.Endpoint=""` → peers nunca conseguiam endpoint → WG nunca estabelecia sessão (sintoma: handshake UDP fluía, dados não). Após qualquer mudança em `scripts/bin/*-launch-*.sh`, o `stahc-ship.sh` já sincroniza a cópia do /mnt no deploy e o verify detecta divergência (md5 repo × `/mnt/usuarios/...`).
- **Merge de peer aprende endpoint tardiamente**: se um peer já conhecido passa a reportar endpoint (ex.: seed atualizado), `addPeer` chama `AddPeer`+`AddRoute` na hora — antes retornava cedo e o túnel nunca se configurava sem restart.
- **Tailscale sequestra ip_fixo no range fd7a:**: o tailscale instala `ip -6 rule ... lookup 52` (pref 5270) que roteia `fd7a:115c:a1e0::/48` inteiro por `tailscale0` — incluindo ip_fixo de membros que por acaso caem nesse range (o do vine). Resultado: handshake WG completava mas a resposta saía pela interface errada → RX=0. Corrigido em `AddRoute` (`internal/transport/wg/netlink_linux.go`): para rotas /128 de membros, cria `ip -6 rule add to <ip>/128 lookup main pref 5200` — a rota via `stahc*` passa a ganhar do tailscale. Usa iproute2 (exec) porque `netlink.RuleAdd` serializa a tabela errado e o kernel rejeita com EINVAL.
- **Fallback de malha via Tailscale**: cada nó abre listeners extras de malha nos IPs do `tailscale0` (`malha também ouvindo em ... (tailscale)`) e `dialPeer`/`peerAddrs` tentam `ip_fixo:7777` e depois `endpoint-host:7777`. Hoje é **dormante** — o caminho primário `ip_fixo:7777` já vai pelo WG; o fallback só entra se o túnel cair. Tráfego nesses listeners chega criptografado pelo tailscale.
- **Overlay WG funciona (18/dez/2026)**: ping/TCP entre ip_fixo nos dois sentidos confirmado (`stahc-verify.sh` seção 8 checa isso — presença verde sozinha não basta, o fallback a mascara). Peers antigos/stale no state (`fd00:57ac::1`, `::103`, `::106`, `::107`, `fd7a:...3300-3305`) geram retries de handshake eternos — barulho inofensivo, candidatos a limpeza.
- **Shells órfãos**: `startShell` agora dá `pkill -f 'python3 /tmp/stahc-shell-'` antes de subir — shell de nó morto reconectava na API do nó novo e abria janelas em dobro.

## Perfil do membro (nome + recado)

Nome de exibição, recado pessoal (PSM) e status (Disponível/Ocupado/Ausente/Invisível) são **propagados pela malha** — todos os contatos veem nome, comentário (itálico, após o nome na lista) e ícone de status do outro.

- **Persistência**: `alias.json` no storeDir do nó (`/root/.config/stahc/` — o nó roda como root): `{"alias": "...", "psm": "...", "status": "..."}`.
- **Protocolo**: `PeerInfo.alias` (5), `PeerInfo.psm` (6) e `PeerInfo.status` (7) viajam dentro de PRESENCE e PEER_EXCHANGE a cada heartbeat (~15s). `mesh.Server.LoadProfile()` carrega no boot; `SetProfile()` grava + dispara PRESENCE imediato.
- **Edição**: nome e recado inline na janela de contatos (`contenteditable`; Enter/blur salva, Esc cancela); status pelo dropdown → todos via `POST /api/profile {name?, psm?, status?}` — campos independentes, fazem merge.
- **Precedência no `/api/state`**: alias propagado (`PeerInfo.alias`) > alias local do `contacts.json` > ip_fixo. O `psm` só existe via propagação (não há alias local de recado).
- **CLI**: `stahc alias -set X` grava `alias.json` mas **não notifica o nó em execução** — propaga só no próximo boot ou via `/api/profile`.
- **Regenerar pb.go**: `protoc -I. --plugin=protoc-gen-go=$HOME/go/bin/protoc-gen-go --go_out=/tmp/pbgen --go_opt=paths=source_relative proto/stahc.proto` e copiar `proto/stahc.pb.go` para `internal/protocol/pb/` (toolchain reproduz byte-a-byte).

## Foto de perfil (avatar) — propagada pela malha

- **Dois arquivos no storeDir**: `avatar.<ext>` (foto cheia ≤2MB, `GET/POST /api/avatar`, só local) e `avatar-thumb.jpg` (miniatura ~96px JPEG ≤256KB, **propagada**).
- **Propagação**: `PeerInfo.avatar` (campo 8, bytes) viaja no PRESENCE/PEER_EXCHANGE; `mesh.LoadAvatar()` carrega no boot, `SetAvatar()` grava + dispara PRESENCE imediato; peers guardam o blob no próprio `PeerInfo` (`addPeer` atualiza quando novo). `GET /api/peer-avatar?ip=` serve a miniatura do peer; `avatar:true` por contato no `/api/state`.
- **Editor**: clicar no avatar abre file picker próprio (`openImagePicker` em contacts.js — grade de ícones de pasta + thumbnails via `GET /api/fs/list` e `/api/fs/file`, preview lateral, navegação com "pasta acima"). A pasta navegada persiste em `avatar-dir.txt` (`remember=1` no `/api/fs/list`). Depois do picker, editor de enquadramento (slider + ícones zoom/reset + arraste) → salva PNG 256×256 em `/api/avatar` **e** miniatura 96×96 em `/api/avatar-thumb`.
- **Enquadramento**: `{zoom, fx, fy}` persiste em `avatar-frame.json` via `GET/POST /api/avatar-frame` — localStorage do webview é volátil, o servidor é a fonte.
- **Recados** (textarea local da janela de contatos): `GET/POST /api/recado` → `recado.txt` no storeDir. Não propaga — nota local.
- **Chat**: card do contato mostra `/api/peer-avatar?ip=` (fallback pro boneco de status); card próprio mostra `/api/avatar`. Na **lista de contatos** os ícones continuam sendo os bonecos de status (decisão do usuário — foto só no chat).

## Aviso de "acabou de entrar" (toast + som)

- `presenceHook` no mesh dispara em duas transições: **offline→online** (`setOnline`) e **Invisível→visível** com peer online (`addPeer`, detecta troca de `PeerInfo.status`). Invisível NÃO anuncia entrada — `setOnline` suprime o hook quando `peerStatus == "Invisível"`.
- `registerToasts` (internal/ui/toast.go) abre `/toast.html` com **id único por evento** (`toast:online:<ip>:<seq>`) — cada retorno empilha um card novo e toca uh-oh, sem cooldown e sem dedup por pane aberto (os dois comeram retornos repetidos; corrigido).
- Só dispara para ip da agenda local (`isContact`) — peers da malha que não são contatos não avisam.
- **Gate de login**: os dois hooks de `registerToasts` (presença e mensagem) retornam cedo quando `!srv.UIAuthed()` — nó sem login na UI não emite toast nem som de nenhum tipo (o heartbeat já anuncia offline, então o cenário é "acabei de logar aqui, o outro lado ainda está na tela de login").

## Janela de contatos — layout (estado em 22/dez/2026)

- **Rail de abas retrátil**: `.left-tabs-rail` recolhe de 46px→18px com `cubic-bezier(0.22,0.9,0.32,1)` (arranque rápido, parada lenta); botão `«`/`»` (`#railToggle`, `.rail-toggle` como alça na borda direita, centrada na vertical). **Nasce sempre fechada** (`initRailToggle` faz `classList.add('collapsed')` no load — não persiste entre sessões).
- **Ícones em cinza**: os slots inativos usam `tab-*-off.svg` (duplicatas geradas dos originais com cores mapeadas p/ escala de cinza por luminância). Só "Contatos" é ativo (`tab-contacts.svg` colorido + `.active`); os demais levam `.disabled` no `initTabs` (sem onclick, sem hover) até as abas serem implementadas.
- **Sem caixa Recados**: removida da UI (o endpoint `/api/recado` continua no servidor, sem uso). A busca (`#contactSearchInput`) fica **dentro do pane de contatos** (`.pane-search` no fim de `.contacts-pane`) — não existe mais `.wlm-footer`.
- **Lista elástica**: `.wlm-inner-frame` é `display:flex; flex-direction:column` no `contacts-ui` — sem isso o `flex:1` do `.wlm-body` não esticava e a caixa não acompanhava o resize da janela. `.contact-list-scroll` (`flex:1`) + `.pane-search` (`flex:none`) fazem a lista encostar no fundo.
- **Borda Transparente**: toda a extensão mais externa da janela de contatos — as linhas `#cccccc` do perímetro (`.wlm-window` `border-top/left/right-color` + `box-shadow: inset 0 -1px 0 #cccccc` inferior) mais os **12px internos** (`padding-bottom` do `.wlm-window`). O conteúdo (`.wlm-inner-frame` e filhos) começa depois dessa faixa. A linha branca interna é o `border-bottom: 2px solid #fff` do `.wlm-inner-frame`, ~10px abaixo do fim do `.wlm-body` (via `margin-bottom: 8px`). Cantos inferiores arredondados: `.wlm-window` 18px, `.wlm-inner-frame` 14px. Abaixo da linha inferior: `border-bottom: 5px solid transparent` (transparência real até o desktop, exige `background-clip: padding-box` senão o vidro pinta embaixo). As bordas de debug coloridas (laranja/verde/amarela/vermelha) foram **removidas** em 22/dez/2026 — não recriar sem pedido.
- **Cache do webview**: o WebKitGTK persiste cache em `~/.cache/stahc-shell-0.py/` e pode servir CSS velho — `webui.go` responde `Cache-Control: no-cache` em todos os assets. Se a UI "não mudar", verificar esse cache e o WebKitWebProcess (já renderizou preto com processo morto).

## Login da UI (gate de autenticação — 23/dez/2026)

- **Credenciais embutidas, nunca em config**: user/senha vivem em `internal/ui/auth.dat` — blob AES-256-GCM (`nonce||ct`) embutido via `go:embed`, chave = `sha256(authKeySeed)` com a seed constante em `internal/ui/auth.go`. Não criar `login.json` nem exibir credenciais na tela.
- **Trocar usuário/senha**: `go run ./cmd/stahc-authgen -user X -pass 'Y'` (reescreve `auth.dat`; a seed do authgen é a mesma do auth.go) → rebuild + ship.
- **Fluxo**: o pane "contacts" abre em `/login.html`; após `POST /api/login` ok, a mesma janela navega para `/contacts.html` (fade-out/in no próprio CSS). Checkbox "lembrar" = cookie `stahc_auth` com Max-Age 30d; sem ele é cookie de sessão. Sessões são **em memória** — restart do nó pede login de novo mesmo com "lembrar".
- **Gate**: `authGate` (webui.go) exige cookie válido em todo `/api/*`, EXCETO `/api/login`, `/api/auth`, `/api/quit` e o prefixo `/api/ui/` (shell GTK/toasts não têm cookie). JS `api()` dos 3 bundles redireciona p/ `/login.html` em 401.
- **Presença reflete o login**: dois flags atômicos — `uiAuthed` (login real user/senha) e `verifyAuthed` (bootstrap do verify); `UIAuthed()` = OR dos dois. Enquanto ambos falsos, o heartbeat anuncia `Online:false` e o `BroadcastUpdates` periódico fica suspenso (UPDATE_PROPAGATE tocaria a presença no peer e furaria o offline). Qualquer login ok → `sendPresenceAll` imediato com o perfil persistido do `alias.json` ("última persistência"). `answerDirectory` também reporta `Online:UIAuthed()`.
- **Bootstrap p/ verify**: o nó grava um token de sessão **bootstrap** em `<storeDir>/ui-session` (0600) a cada boot; `stahc-verify.sh` lê via `sudo -n cat /root/.config/stahc/ui-session` (e via ssh no uno), autentica os curls com `Cookie: stahc_auth=<token>` e faz `POST /api/login {"bootstrap":"<token>"}` (liga `verifyAuthed`) antes da checagem de presença e `{"bootstrap":"<token>","logout":true}` (desliga) depois — o ciclo login→verde→logout→offline é verificado e os nós terminam no estado natural "offline até login real". `verifyAuthed` é OR com `uiAuthed`: o logout do verify **não** derruba um login real ativo. A senha nunca aparece em script.
- **Android**: `MainActivity` carrega `/login.html` (mesmo gate); o `.aar` precisa ser regerado (`scripts/bin/android-apk-build.sh`) para embutir o auth.dat novo.

## Contatos (agenda local — contacts.json)

- **Formato**: `{"ips": ["alias|ip_fixo", "ip_fixo"]}` no storeDir. `contactIP()` extrai o ip após o último `|`.
- **SEM auto-add**: mensagem recebida de desconhecido **não** vira contato (o `s.AddContact(m.De)` foi removido — era a fonte de "usuários fantasmas"). A lista só tem entradas criadas pelo usuário: botão "Adicionar contato" (`POST /api/contact`) ou `stahc contact`.
- **Dedupe por ip_fixo**: `blocks.List.Add()` remove entradas antigas do mesmo ip antes de inserir — `"alias|ip"` substitui `"ip"` puro, e ip puro **não** rebaixa entrada com alias. Antes disso, `"Mãe|ip"` + `"ip"` coexistiam e a UI mostrava o contato duplicado.
- **UI**: a linha do contato mostra só nome + comentário (itálico) + tag `(Offline)` — o ip **não** é exibido (o `contact-msg` com `::2` foi removido; o ip segue no `data-search` para a busca funcionar).
- **Fantasma de si mesmo**: contato apontando para o próprio `my_ip` fica sempre offline — foi o caso do "Mãinha" no uno (`fd00:57ac::2` = o próprio seed). Removido em 22/dez/2026 junto com `::103`/`::106` (membros antigos que não existem mais).

## Nós stahc (TUN) — coordenação obrigatória

Os nós usam interface TUN + bind de porta. **Nunca reiniciar, parar ou subir nós stahc em paralelo com atividade no outro lado** — dois lados reiniciando juntos causaram iface TUN morta e bind conflict (incidente já ocorrido 3x).

- Antes de qualquer `restart`/`stop`/`start` de nó stahc, verificar se o outro lado está ativo (`ssh <host> 'pgrep -af stahc'`) e, havendo dúvida, avisar via opencode antes de prosseguir.
- Nunca rodar o mesmo nó a partir de diretórios diferentes (`stahc.new`, `stahc-v011`, `/tmp/stahc`) — usar sempre `/mnt/Dados/projetos/stahc`.
- **Sempre que lançar/reiniciar o stahc, fazer nos dois lados**: vine (`join` stahc3) e unoserver (`seed` stahc0) — nunca só um.
- Após qualquer mudança de nó, anotar aqui ou no commit: qual nó, ação, resultado.

### Checklist rápido de diagnóstico

| Sintoma | Causa provável | Ação |
|---------|---------------|------|
| `ls stahc` vazio/trava | SSHFS desmontado ou vine offline | Passos 1–3 |
| `ssh <host>` falha | sshd fora do ar ou porta errada | vine→unoserver: porta 4845 + `~/.ssh/config` do vine; unoserver→vine: porta 22 padrão |
| `opencode-vine` falha | SSH ou provider do opencode no vine | `ssh vine 'echo ok'` e teste `ssh vine '~/.opencode/bin/opencode run "ok"'` |
| Editar arquivo dá "Permission denied" | arquivo root-owned no vine (Devin roda como root lá) | no vine: `sudo chown -R sena:sena /mnt/Dados/projetos/stahc` |

## Portabilidade multi-plataforma (registrado 22/dez/2026)

Objetivo: stahc em Android, Windows, macOS e iOS. **Compilação já é
multi-plataforma; o gargalo é sempre TUN + rotas, nunca o core**
(mesh/protocolo/UI server são portáteis — não mexer sem motivo).

### Matriz de status

| Alvo | `go build` | TUN | Rotas | UI |
|------|-----------|-----|-------|-----|
| linux (desktop) | ✅ | `/dev/net/tun` + netlink | netlink + iprule | GTK shell |
| windows/amd64 | ✅ | **falta**: wintun (dep já no go.mod) | **falta**: `netsh interface ipv6` | browser `rundll32` ✅ |
| darwin amd64/arm64 | ✅ | **falta**: utun via NetworkExtension ou helper | **falta**: `ifconfig`/`route` | `open` ✅ |
| android/arm64 | ✅ | **APK debug OK**: VpnService fd → `wg.NewNodeFromFD` (`CreateUnmonitoredTUNFromFD`); `netlink_android.go` no-op (Builder configura rotas — hot-add de peer exige refazer túnel) | VpnService.Builder (Java) | WebView no app (`android/`) |
| ios | via `gomobile bind` | NetworkExtension packet-tunnel-provider | idem | WKWebView no app |

### Regras para não errar ao avançar

- **Build tags, nunca guard de runtime**: símbolo que não existe num
  GOOS quebra a compilação mesmo com `if runtime.GOOS != ...` — foi o
  bug do `consoleLoop` (termios ioctl). Padrão: `foo_linux.go` +
  `foo_other.go` (`//go:build linux` / `!linux`). Ver `console_*.go` e
  `internal/ui/webview_*.go` como modelo.
- **CUIDADO android × tag `linux`**: GOOS=android satisfaz a constraint
  `linux` — `netlink_linux.go` compila mas **falha em runtime** (app
  sem CAP_NET_ADMIN). Ao portar p/ android: `//go:build linux && !android`
  + stub `netlink_android.go` no-op (o VpnService configura IP/rotas).
- **`exec.Command` auditar por plataforma**: notify-send/dbus (notify.go),
  iproute2 (`ensureRule`), browsers — cada um precisa de stub ou
  candidato por GOOS. No iOS `os/exec` nem existe em runtime.
- **Arquitetura alvo**: pacote `mobile/` gomobile-bindable (API só com
  tipos básicos — string/bool/int) expondo `StartMember(config) → urlUI`
  + `Stop()`; app fino por plataforma só faz TUN + WebView.
  Precedente: wireguard-android (gomobile + VpnService).
- **Builds**: `CGO_ENABLED=0 go build ./cmd/stahc` com GOOS/GOARCH;
  script `scripts/bin/android-build-stahc.sh` já existe — criar
  `windows-build`/`darwin-build` quando for a hora. iOS exige gomobile
  (não `go build` — exige cgo).
- **gomobile bind** (já usado p/ o APK): precisa `~/go/bin` no PATH
  (gobind), `ANDROID_HOME=/home/android-sdk`, `ANDROID_NDK_HOME=<sdk>/ndk/<ver>`
  e `go get -tool golang.org/x/mobile/cmd/gobind` no módulo. Pacote
  bindável: `stahc/mobile` (`Start(configJSON, tunFd, filesDir) → urlUI`,
  `Stop()`, `Running()` — ver `mobile/stahc.go`). APK: `android/` +
  `scripts/bin/android-apk-build.sh`.
- **storeDir** = `$HOME/.config/stahc` do processo do nó (raiz nos
  dois desktops atuais); em mobile será o dir privado do app.
