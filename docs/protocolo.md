# Protocolo stahc — especificação inicial

> Fonte de verdade do formato de mensagens e do handshake de resgate.
> Toda mensagem usa **protobuf** com envelope `tipo + versão` (ver §1).

---

## 1. Envelope de mensagem

Toda mensagem na malha (exceto o handshake de resgate, que é Noise XX) tem:

```proto
message Envelope {
  uint32 tipo;      // enum MessageType
  uint32 versao;    // versão do schema deste tipo
  bytes  payload;   // mensagem específica, serializada
}
```

Regras:
- `versao` permite evolução sem breaking change; receptor deve ignorar campos desconhecidos.
- Tipos previstos: `INVITE`, `REDEEM` (resgate), `PRESENCE`, `MSG_1TO1`, `MSG_GROUP`, `PEER_EXCHANGE`, `DIRECTORY_QUERY`, `DIRECTORY_ANSWER`, `UPDATE_RELEASE`, `UPDATE_PROPAGATE`, `ASSET_OFFER`, `ASSET_REQUEST`, `ASSET_DATA`, `BLOCK_NOTICE`, `HONEYPOT_FEED`.
- Deduplicação por `msg_id` (uuid) em todo envelope de controle.

---

## 2. Convite-pacote e handshake de resgate (Noise XX)

Modelo: **o convite É o aplicativo empacotado** (relatorio §2.2). A estação emissora gera a identidade do novo membro, reserva o IP fixo, embute endpoints e regras, e distribui um pacote criptografado via downloader público.

No handshake Noise XX o novo peer **já possui** sua identidade (embarcada no pacote) — não gera nada no resgate:

```
Novo peer (do pacote) ──► bootstrap node:  id_convite + credencial + chave_ed25519_pub + hw_fingerprint
Bootstrap  ──► novo peer:     confirmação + peers iniciais + registro replicado
             (ou entrada no honeypot / aviso / bloqueio — ver §4)
```

- O IP fixo `fd00:57ac::X` é **reservado na emissão** e viaja no pacote — o bootstrap só confirma, não atribui.
- A `hw_fingerprint` é coletada no primeiro boot e enviada no resgate; o pacote já carrega uma estimativa para comparação.
- Todo o tráfego do handshake viaja dentro do Noise XX — credencial e fingerprint nunca em claro.

### 2.1 Backup e restauração de identidade

O backup é um **arquivo local criptografado** que o usuário guarda/sincroniza na nuvem de sua preferência (Dropbox, GDrive, etc.). O stahc não tem servidor de backup — só sugere um local de salvamento.

```
backup.stahc = blob criptografado contendo:
  • par de chaves Ed25519 (identidade)
  • IP fixo fd00:57ac::X reservado
  • lista de contatos e vínculos
  • config local relevante

chave do blob = derivada de frase de recuperação (BIP39-style)
               via Argon2id — nunca viaja, nunca é armazenada
```

**Restauração**: instalar pacote base → app pede a frase de recuperação → deriva a chave → descriptografa o blob → restaura identidade e contatos. Não há download automático: o usuário aponta o arquivo.

**Regra dura**: se o usuário perder a frase de recuperação **ou** o arquivo de backup, a identidade se foi — recomeça do zero via novo convite-pacote. Não existe recuperação por terceiros: a confiança é pessoal, não institucional.

### 2.2 Criptografia do pacote e arquivos em repouso

Decisão: a senha do compactador **não é global** — é derivada por pacote:

```
senha_7z = SHA256( credencial_convite || chave_privada_membro || salt_fixo )
```

- Cada pacote tem senha distinta; extrair a senha de um pacote não abre os demais.
- O app deriva a senha em runtime — ela nunca existe como string literal no binário.
- **Regra de execução**: `vm_evidence` não-vazio → o app entra em modo degradado (sem descriptografar assets, sem tocar a malha real) — anti-análise coerente com o honeypot do §3.2 do relatório.
- Limite assumido: engenharia reversa determinada extrai qualquer segredo compilado — a proteção é contra bisbilhotagem casual, não contra RE.

#### 2.2.1 Formato implementado (PoC, `internal/pkgpack`)

O pacote distribuído é um arquivo `.stahcpkg` — container próprio em vez de 7z ("ou equivalente" do §2.2 do relatório):

```
arquivo = "STCP" | versao(1) | nonce(12) | AES-256-GCM(tar)
chave   = SHA256("stahc/pkg/v1" || unlock)
```

- O **tar** contém `manifest.json` (convite serializado, pubkey Ed25519 e WG do novo membro, IP fixo reservado, pubkey DH do bootstrap para pinning, endpoints ordenados, timestamp), `identity.key` (PEM Ed25519 do novo membro) e, opcionalmente (`pack -binary`), o executável `stahc`.
- O **unlock** é um segredo de 32 bytes exibido como `stahc-key1.<base64url>` e entregue junto ao pacote (equivalente ao fragmento da URL de download). Nunca viaja dentro do arquivo.
- **Divergência consciente da fórmula acima**: `SHA256(credencial‖chave_privada‖salt)` não pode cifrar o pacote distribuído — seria circular (o conteúdo a abrir contém a própria chave privada). Essa derivação passa a valer para os **arquivos em repouso do membro instalado**, que o app cifra/decifra em runtime. Para o pacote, o segredo equivalente é o unlock.
- **IP fixo**: o manifesto carrega `ip_fixo` como reserva informativa, mas o bootstrap ainda **atribui** o IP no resgate (contador `nextIP`). Reserva na emissão fica para quando o protocolo suportar `ip_fixo` no `RedeemRequest`.
- Comandos: `stahc pack -endpoints ... [-out f] [-ip fd00:57ac::X] [-bootstrap-pub b64] [-binary]` emite; `stahc join -pkg f.stahcpkg -key stahc-key1....` resgata usando identidade e chaves WG embarcadas (a identidade é persistida em `~/.config/stahc/identity.key` se ainda não houver uma).

### 2.3 Notas operacionais do transporte (PoC 2026-12-09)

Descobertas do primeiro túnel WG real (vine↔unoserver):

- **Prefixo ULA**: `fd00:57ac::/64` ("57ac" ≈ stac; `fd00:stahc::` não é IPv6 válido).
- **UAPI wireguard-go**: chaves em **hex** (não base64), `allowed_ip=` singular por linha.
- **Rotas**: cada `allowed_ip` do peer precisa virar rota `dev stahc0` — feito via netlink (`internal/transport/wg/netlink_linux.go`), não por shell-out.
- **NetworkManager (desktop Linux)**: NM assume interfaces TUN novas e remove rotas alheias. Fix permanente: `/etc/NetworkManager/conf.d/99-stahc-unmanaged.conf` com `unmanaged-devices=interface-name:stahc*`. O app deve garantir isso no primeiro boot.
- **Firewall**: UFW precisa liberar (a) UDP das portas WG dos membros no interface de entrada e (b) TCP da porta da malha **por interface TUN** — cada nó cria `stahcN` e o UFW filtra por iface, então o empacotador deve liberar `stahc*` ou adicionar regra no primeiro boot. Faixa usada no PoC: UDP `51820-51830`, TCP `7777`.
- **Um nó WG por host**: múltiplos nós no mesmo host dividem o `/64` e o `RouteReplace` de um rouba as rotas `/128` dos outros (o tráfego sai pelo device errado e o peer descarta por `allowed_ip`). Em testes, manter um único processo `wg`/`join`/`seed` por máquina.
- **Permissões**: criar TUN exige CAP_NET_ADMIN — no PoC roda com `sudo`; em produção, avaliar `cap_net_admin` no binário ou netstack sem TUN.

---

## 3. Hardware fingerprint (`hw_fingerprint`)

Fingerprint identifica a máquina física para a resposta graduada de abuso (§3.2 do relatório). Requisitos: **estável** (mesma máquina → mesmo resultado), **portável** entre OSes não é necessário — cada plataforma usa seus sinais.

### 3.1 Estrutura

```proto
message HwFingerprint {
  string plataforma;        // "linux" | "windows" | "macos" | "android"
  uint32  fp_version;       // versão do esquema de coleta
  string  hash;             // SHA-256 do fingerprint canônico
  repeated string sinais;   // nomes dos sinais usados (NUNCA os valores)
  bytes   vm_evidence;      // evidências de VM detectadas (ver §3.4)
}
```

- O hash é calculado sobre a concatenação ordenada dos valores brutos dos sinais — os valores **não** são transmitidos, apenas os nomes.
- `fp_version` permite migrar o esquema de coleta sem invalidar fingerprints antigos.

### 3.2 Sinais por plataforma (ordem de prioridade)

| Sinal | Linux | Windows | macOS | Android |
|---|---|---|---|---|
| Serial da placa-mãe | `board_serial` | `Win32_BaseBoard.SerialNumber` | `IOPlatformSerialNumber` | — |
| UUID do sistema | `product_uuid` | `Win32_ComputerSystemProduct.UUID` | `IOPlatformUUID` | — |
| Machine-id | `/etc/machine-id` | `MachineGuid` (registry Cryptography) | — | `ANDROID_ID` |
| Serial de boot/disk | `lsblk -o SERIAL` / smartctl | `Win32_DiskDrive.SerialNumber` | `diskutil info` | limitado |
| MAC primário | `eth0`/`wlan0` (secundário) | adaptador primário (secundário) | `en0` (secundário) | `WifiInfo` (secundário — randomiza) |

Regras por plataforma:
- **Linux**: `product_uuid` + `board_serial` + `machine-id` (3 sinais).
- **Windows**: WMI sem elevação cobre a maioria; se serial vier vazio (OEMs genéricas), fallback para `MachineGuid`. Combinar `baseboard serial` + `product UUID` + `MachineGuid`.
- **macOS**: `IOPlatformUUID` + serial da placa lógica.
- **Android**: `ANDROID_ID` é o único confiável (escopo por signing key); reseta em factory reset — aceitar fingerprint mais fraco, combinar com `Build.FINGERPRINT` apenas como hint, não como hash.
- **Nunca usar só MAC ou IP** — ambos mudam.
- **Troca de componente** (ex.: SSD): hash muda → matching por sinais individuais (§3.3) evita bloqueio indevido.

### 3.3 Matching de fingerprint

Um fingerprint é considerado "da mesma máquina" se:

1. `hash` idêntico **E** `fp_version` compatível; **OU**
2. ≥ 2 de 3 sinais individuais coincidem (exige que o bootstrap guarde os valores brutos dos sinais — apenas no registro interno, nunca reenviados).

O registro de bloqueios (§3.2 do relatório) casa por `id_convite` **ou** `hw_fingerprint`.

### 3.4 Detecção de VM (alimenta honeypot imediato)

`vm_evidence` lista sinais detectados:

- **Linux**: DMI `sys_vendor` ∈ {QEMU, VMware, VirtualBox, Microsoft Corporation(Hyper-V), Xen}; dispositivos virtio; ausência de bateria/fan.
- **Windows**: `Win32_ComputerSystem.Manufacturer/Model` ∈ {VMware, VirtualBox, QEMU, Xen, Parallels}; drivers `vmhgfs`, `VBoxGuest`; MAC OUI de virtualização.
- **Heurísticas gerais**: clock drift anômalo, ausência de sensores, GPU genérica, resolução/timing de boot artificial.

VM detectada → **honeypot direto** (Nível 2 da resposta graduada), sem período de observação.

---

## 4. Respostas do bootstrap ao resgate

| Situação | Resposta |
|---|---|
| Convite válido, primeiro uso | Confirmação + peers iniciais + registro replicado |
| Convite já resgatado / ID ocupado / chave duplicada | **Observação** (§3.2 nível 0) — respostas plausíveis, coleta de telemetria |
| Intenções benignas detectadas | **Aviso** (nível 1) — orienta sem bloquear |
| VM detectada | **Honeypot imediato** (nível 2) |
| 2ª tentativa de abuso / reincidência de fingerprint bloqueado | **Bloqueio** (nível 3) — `BLOCK_NOTICE` assinado, propagado por gossip |

---

## 4.1 Presença (heartbeat)

Todo membro com malha ativa envia `PRESENCE` a cada **15s** (flag `-presence`; `0` desativa) para todos os peers conhecidos, via dial TCP no IP fixo:porta da malha — mesmo padrão do `PEER_EXCHANGE`.

- Payload `Presence`: `ip_fixo`, `peer` (PeerInfo próprio, opcional), `online`, `ts`.
- **Qualquer envelope válido** recebido de um peer conta como sinal de vida (presença é atualizada em PEER_EXCHANGE, PRESENCE e MSG_1TO1).
- **Online**: último sinal há ≤ 3 intervalos (45s). Além disso → **offline**.
- Saída graciosa: `Ctrl+C` não envia `online=false` (processo morre); o timeout cobre esse caso. O flag `online` existe para desligamento limpo futuro.
- Transições online↔offline são logadas no stderr do membro (`presença: fd00:57ac::X online|offline`).
- `Presence.peer` permite registrar peers desconhecidos — equivale a um PEER_EXCHANGE implícito (dedup idempotente por IP+pubkey).

---

### 4.2 HONEYPOT_FEED — telemetria de honeypot replicada na malha

O honeypot vive no **bootstrap de resgate** (`internal/redeem`), que só existe em nós com `-redeem` ativo — hoje, os seeds. O relatório (§3.2) exige que "toda tentativa gera alerta replicado na malha (painel distribuído, não centralizado)". `HONEYPOT_FEED` é esse alerta: um gossip assinado que transporta a telemetria do ataque para todos os membros.

#### Emissão

- Somente o nó que observou o evento emite — membros comuns **nunca** geram feeds (não têm bootstrap).
- `redeem.Bootstrap` ganha callback `OnObserve(*pb.HoneypotFeed)`; `cmd/stahc` liga o callback ao `mesh.Server` do mesmo processo. O bootstrap continua autoridade sobre honeypot/bloqueio — a malha só transporta.
- **Agregação anti-amplificação**: um scan de Internet não pode virar tempestade de gossip. O bootstrap agrega por `(alvo, motivo)`:
  - `nivel ≥ 2` (honeypot imediato / bloqueio) → emite imediatamente;
  - `nivel 0/1` (observação / aviso) → acumula em `tentativas` e emite no máximo **1 feed por chave a cada 15 min** (o resto só incrementa o contador).
- `ttl = 4` inicial, como `MSG_GROUP`/`GROUP_NOTICE`/`UPDATE_PROPAGATE`.

#### Payload canônico assinado

```
de|alvo|nivel|motivo|id_convite|fp_hash|ts|tentativas|vm_evidence_csv|pubkey
```

`vm_evidence_csv` = nomes dos sinais ordenados, unidos por `,` (mesma regra do `HwFingerprint`: **nunca** valores brutos). `ttl` fica fora — muda a cada re-gossip.

#### Recepção

1. Assinatura **obrigatória** (não há transição legada como em MSG_1TO1): feed sem `assinatura`/`pubkey` válidos → drop + log.
2. `checkIdentity(de, pubkey)` — TOFU igual aos demais tipos assinados.
3. Dedup por `msg_id`; entra no rate-limit de gossip (token bucket por conexão).
4. Receptor **anexa uma linha em `~/.config/stahc/honeypot_feed.jsonl`** (0600, append-only — "logs imutáveis", §3.2) e loga no stderr. Repropaga com `ttl-1` até 0.

#### O que o feed NÃO faz (v1)

- **Nenhuma ação automática**: membro não bloqueia, não altera `badFP`, não desconfia de ninguém com base no feed. É telemetria consultiva.
- Seeds podem, em iteração futura, correlacionar feeds entre si para popular `badFP` — mas promoção exige **≥ 2 seeds independentes reportando o mesmo `fp_hash`**, senão um membro malicioso envenenaria a blocklist alheia.
- O payload bruto do atacante **nunca** é propagado (pode ser gigante ou hostil) — só metadados. Se evidência de payload for necessária, guarda-se sha256+tamanho localmente, não o conteúdo.

#### Privacidade (§3.6)

O feed só circula dentro do túnel WG. `alvo` é o IP de origem do atacante — é justamente a inteligência pretendida. Nenhum dado de membro legítimo (IP fixo, pubkey, fingerprint de hardware real) trafega no feed: `fp_hash` é sha256 unidirecional e `id_convite` é o convite descartável apresentado.

---

## 5. Pendências a detalhar

### Payloads por tipo (implementado)

| Tipo | Payload | Trânsito |
|------|---------|----------|
| `PEER_EXCHANGE` | `PeerInfo{wg_pubkey, endpoint, ip_fixo, id_pubkey}` | TCP mesh :7777 |
| `PRESENCE` | `Presence{ip_fixo, online, peer, ts}` | heartbeat 15s |
| `DIRECTORY_QUERY/ANSWER` | `DirectoryQuery{solicitante}` / `PeerEntry{peer, online, last_seen, assets[]}` | sob demanda (`stahc roster`) |
| `TYPING` | `Typing{de, para, ts}` | throttle 3s |
| `MSG_1TO1` | `ChatMessage{de, para, texto, ts}` + `Envelope.msg_id` | direto ou outbox |
| `MSG_GROUP` | `GroupMessage{grupo, de, texto, ts, ttl}` | gossip TTL 4 |
| `ASSET_OFFER` | `AssetOffer{hash, de}` | gossip dedup |
| `ASSET_REQUEST/DATA` | `AssetRequest{hash, de, offset}` / `AssetData{hash, offset, chunk, fim}` | TCP, chunks 32KiB |
| `BLOCK_NOTICE` | `BlockNotice{ip_fixo, de, emitido_em, unblock, assinatura}` | gossip + Ed25519 |
| `UPDATE_PROPAGATE` | `UpdateNotice{versao, de, notas, asset_hash, ts, ttl, assinatura, release_pub}` | gossip TTL 4 + Ed25519 |
| `HONEYPOT_FEED` | `HoneypotFeed{de, ts, alvo, nivel, motivo, id_convite, fp_hash, vm_evidence[], tentativas, ttl, pubkey, assinatura}` | gossip TTL 4 + Ed25519 (§4.2) |

Criptografia em trânsito: malha TCP dentro do túnel WG; resgate Noise XX (`:porta` sorteada por boot, `-redeem :0`).

### Estado local (~/.config/stahc, 0600)

`identity.key` (Ed25519), `release.key` (opcional), `blocks.json`, `contacts.json` (`alias|ip`), `groups.json`, `group_acl.json`, `outbox.json`, `history.jsonl` e `honeypot_feed.jsonl` — **outbox e history cifrados AES-256-GCM** (chave = sha256 da seed Ed25519; linhas `E1:`+base64 no history). `honeypot_feed.jsonl` é append-only em claro: é o log imutável de telemetria de ataque (§4.2).

### Pendências restantes

Os itens adiados conscientemente (com gatilho de revisita) estão em
**[pendencias.md](pendencias.md)** — leia antes de iniciar features grandes.

- Afinidade de assets por conteúdo trocado (parcial: contatos primeiro no `-get`).
- `HONEYPOT_FEED`: **implementado** (§4.2) — `OnObserve` no bootstrap, agregação 15min, gossip assinado, `honeypot_feed.jsonl`. Verificado E2E.
- DHT formal para assets: **dispensado por ora** — `ASSET_OFFER` já é flooding epidemic com dedup (cada nó repropaga 1× por peer), `DIRECTORY_QUERY` resolve lookup sob demanda e `asset -get -via` tem fallback que varre todos os peers. Kademlia só faria sentido com malha de centenas de nós; o custo (eclipse/envenenamento de k-buckets) não se paga na escala atual.
- Multi-device nativo: **parcial** — `backup`/`restore` migra identidade+estado entre máquinas, mas não suporta a mesma identidade online em 2 dispositivos (ip_fixo é único por membro; suportar exigiria lista de dispositivos por membro no protocolo — feature grande, adiada).
- Empacotador `.stahcpkg`: LEIAME instrui firewall; `stahc firewall -wg P -mesh P [-apply]` aplica regras ufw.
- Testes E2E: `test/e2e.sh` (sudo) sobe seed+join em prefixo `fd00:57ae::` e valida túnel, chat assinado e asset P2P — `E2E PASS`.
