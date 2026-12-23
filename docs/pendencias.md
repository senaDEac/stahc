# Pendências especiais — adiadas conscientemente

Itens que **não são bugs nem esquecimento**: foram avaliados e deixados
de lado por custo/benefício na escala atual. Cada um tem um **gatilho de
revisita** — quando a condição acontecer, reabra o item.

> Lembrete: este arquivo existe para não se perder. Antes de iniciar
> qualquer feature grande no stahc, releia esta lista — pode ser que a
> hora de um item tenha chegado.

---

## 1. DHT formal para descoberta de assets

**Estado**: dispensado. `ASSET_OFFER` já é flooding epidemic com dedup
(1 repropagação por peer), `DIRECTORY_QUERY` resolve lookup sob demanda
e `asset -get -via` tem fallback que varre todos os peers.

**Gatilho**: malha com dezenas/centenas de nós, ou tempestade de offers
degradando a malha. Aí sim Kademlia (ou similar) passa a pagar o custo
de k-buckets/eclipses.

## 2. Multi-device nativo (mesma identidade em 2+ máquinas)

**Estado**: parcial. `stahc backup`/`restore` migra identidade+estado
entre máquinas, mas **não** suporta a mesma identidade online em dois
dispositivos — `ip_fixo` é único por membro e `PeerInfo` é chaveado por ele.

**Gatilho**: usuário real pedir "meus dois computadores ao mesmo tempo".
Exige mudança de protocolo: lista de dispositivos por membro,
fan-out de mensagens para todos os devices, presença por device.

## 3. Correlação de HONEYPOT_FEED entre seeds

**Estado**: implementado o feed (§4.2 do protocolo), mas nenhum nó age
sobre ele — é telemetria consultiva em `honeypot_feed.jsonl`.

**Gatilho**: ≥2 seeds independentes na malha. Aí seeds podem correlacionar
`fp_hash` entre feeds — promoção a `badFP` exige **≥2 seeds
independentes** reportando o mesmo hash (senão um membro malicioso
envenena a blocklist alheia).

## 4. ACL de grupo: admin divergente por particionamento

**Estado**: admin = primeiro remetente `MSG_GROUP` assinado (TOFU).
Se a malha particionar, dois lados podem eleger admins diferentes até
um `GROUP_NOTICE` convergir.

**Gatilho**: malha com particionamento frequente ou >3 seeds.
Solução provável: roster assinado pelo bootstrap/seed como âncora de
confiança, ou admin designado no `groups.json` inicial.

## 5. Identidade de pacote vs `identity.key` local

**Estado**: `adoptPackageIdentity` + `-force-identity` resolvem o
caso do `.stahcpkg` (join adota a identidade embarcada). Mas se o
usuário **quiser** manter uma identidade local diferente da do pacote
(ex.: dois membros no mesmo PC), hoje não há caminho — o pacote sempre
impõe a dele.

**Gatilho**: pedido de "segundo membro nesta máquina" ou multi-device.
Provavelmente se resolve junto com o item 2.

## 6. Aviso de mensagem recebida (notificação)

**Estado**: implementado (híbrido servidor + páginas):

- **Servidor** (`internal/ui/notify.go`): se nenhuma página da UI está
  apta a avisar (nenhum cliente SSE conectado, ou a conversa não tem
  janela aberta), envia `notify-send` para todos os buses de sessão do
  usuário (canônico `/run/user/<uid>/bus` + sockets privados
  `/tmp/dbus-*` do xrdp — o popup aparece nas duas sessões) e toca o
  som `message.oga` (`event-sounds` do Cinnamon está desligado).
- **Páginas** (`chat.js`/`app.js`): com a janela aberta mas
  desfocada/minimizada, usam `Notification` nativa se houver, senão
  `POST /api/notify` (mesmo caminho do servidor).
- O SSE registra a conversa da página (`?conv=<ip|grupo:nome|*>`) e o
  servidor só notifica quando ninguém está apto; dedup de 3s por
  conversa evita aviso duplo. Janela aberta e focada exibe ao vivo,
  sem aviso. Typing e eco próprio nunca avisam.

**Gatilho**: feedback de uso — ex.: badge de não-lidas na janela de
contatos (hoje sem SSE, não recebe eventos) ou som configurável.

## 7. UX do chat

Pendências pequenas de interface, sem pressa:

- Enter envia / Shift+Enter quebra linha (hoje: botão Enviar)
- Transferência de arquivos por drag-and-drop na janela
- Gestão visual de contatos e grupos (hoje: `stahc contact`/`group` no CLI)
- Avatares/fotos por contato
- Status/mood do contato ("ocupado", "ausente")
- Agrupar mensagens por conversa (MSN-style tabs/janelas por contato)

**Gatilho**: feedback de uso real.

## 8. Empacotador `.stahcpkg` final

**Estado**: pacote funcional com LEIAME de firewall + `stahc firewall`.
Falta o acabamento de produto: ícone, instalador por distro,
primeiro boot que roda `stahc firewall -apply` sozinho, desinstalador.

**Gatilho**: decisão de distribuição (AppImage/deb/pacote próprio).

## 9. Telemetria e health-check dos nós

**Estado**: `stahc status` mostra saúde local; `honeypot_feed.jsonl`
acumula ataques. Não há visão de malha (quem está online, latência,
versões heterogêneas).

**Gatilho**: malha com >5 nós ou primeiro incidente real de malha.
Pode reaproveitar `DIRECTORY_QUERY` para um `stahc mesh` de diagnóstico.

## 10. Rate-limit e quotas persistentes

**Estado**: token bucket por conexão em memória — reiniciar zera.
Suficiente contra spam casual; um atacante persistente pode reiniciar
os próprios nós para limpar o bucket (impacto limitado: só atrasa).

**Gatilho**: abuso real observado em produção. Solução: persistir
contadores no `group_acl.json`-like state ou no disco cifrado.

## 11. ~~Overlay WG sem tráfego de dados~~ — RESOLVIDO (18/dez/2026)

**Resolvido**: o overlay WG agora transporta dados nos dois sentidos
(ping/TCP entre ip_fixo confirmado; `stahc-verify.sh` seção 8 virou
checagem permanente). As causas raiz eram três, empilhadas:

1. **Launcher stale no uno**: `/mnt/usuarios/.../uno-launch-stahc.sh`
   estava desatualizado e subia o seed **sem `-endpoint`** →
   `self.Endpoint=""` → peers nunca configuravam o peer WG.
2. **Tailscale sequestrava o retorno**: `ip -6 rule lookup 52` (pref
   5270) roteava `fd7a:115c:a1e0::/48` inteiro por `tailscale0`,
   incluindo o ip_fixo do vine → handshake ok, resposta pelo caminho
   errado → RX=0. Fix em `AddRoute`: `ip -6 rule ... lookup main
   pref 5200` por rota /128 de membro.
3. **`netlink.RuleAdd` não serve para ip rule**: serializa a tabela
   em `rtm_table` em vez de `FRA_TABLE` → EINVAL. `ensureRule` usa
   iproute2 via exec.

O fallback tailscale da malha ficou **dormente** (só entra se o WG
cair). Restou como dívida pequena: peers stale no state dos nós
(`fd00:57ac::1`, `::103`, `::106`, `::107`, `fd7a:...3300-3305`,
`::803c`) geram retries de handshake eternos — barulho inofensivo;
limpar `members`/`peers` dos state files se incomodar.

## 12. Portabilidade — compila em win/mac/android; runtime depende de túnel do SO

**Estado** (22/dez/2026): compilação cruzada verde para
`windows/amd64`, `darwin/amd64`, `darwin/arm64` e `android/arm64`
(`CGO_ENABLED=0 go build ./cmd/stahc`). `consoleLoop` foi movido para
`console_linux.go`/`console_other.go` (termios ioctl é linux-only —
era o único bloqueio de compilação). `scripts/bin/android-build-stahc.sh`
gera `bin/stahc-android` (~11MB). O código já tinha noção de plataforma
(`hw.platform()`, `webview_other.go` → `startShell` retorna false,
fallback de navegador com `termux-open-url`/`am start`/`rundll32`/`open`).

**O que falta em cada alvo para rodar de verdade** — o gargalo é sempre
o TUN + rotas, não a compilação:

- **Windows**: `tun.CreateTUN` precisa de `wintun` (dep já é indireta no
  go.mod — wireguard-windows usa); rotas/endereço via `netsh interface
  ipv6` (netlink é stub). UI: fallback `rundll32` já existe.
- **macOS**: sem `/dev/net/tun` para apps — utun via NetworkExtension
  (app extension, como o WireGuard.app) ou helper privilegiado;
  `ifconfig`/`route` no lugar do netlink. UI: `open` já existe.
- **Android**: **APK debug gerado** (22/dez/2026) — `scripts/bin/android-apk-build.sh`
  faz gomobile bind (`mobile/stahc.go` → `stahc.Stahc.start/stop/running`)
  + gradle. App em `android/` (Kotlin, VpnService + WebView, config JSON
  editável na tela). Limitações: rotas dos peers entram no
  `VpnService.Builder` no establish — **hot-add de peer novo exige
  refazer o túnel**; `Configure`/`AddRoute` são no-op no Android
  (`netlink_android.go`). Termux+root continua opção sem APK.
- **iOS**: o mais restrito — `go build` não se aplica; o caminho é
  `gomobile bind` + NetworkExtension packet-tunnel-provider (extensão
  nativa Swift) + WKWebView. Sem `os/exec` no runtime (notify-send,
  browser fallback etc. são no-op/falham silenciosamente).

**Limitações para rodar de verdade**:

- **TUN**: `tun.CreateTUN` abre `/dev/net/tun` — em Android só funciona
  com **root** (Termux rootado) ou via `VpnService` (app nativo). Sem
  isso o nó sobe mas o overlay WG não configura interfaces/rotas.
- **UI**: sem shell GTK — cai no navegador (`termux-open-url` ou
  `am start -a android.intent.action.VIEW`). Funciona, mas não é app.
- **netstack/gVisor**: o caminho para app sem root é trocar o TUN por
  netstack (wireguard-go suporta) + app Android com WebView — refactor
  grande, o tráfego hoje depende de rotas IP do SO.

**Gatilho**: pedido de app Android de verdade ou uso em Termux sem
root. Se for Termux com root, o binário atual já deve funcionar —
falta só testar em aparelho real.
