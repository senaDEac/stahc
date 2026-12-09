# Relatório — Stahc

> Chat P2P estilo MSN, multiplataforma em Go, com descoberta de peers inspirada em BitTorrent e transporte sobre VPN (Tailscale/WireGuard) ou SSH.
> Data: 2026-12-07 · Máquinas Matrix iniciais: **vine** (100.100.51.5) e **unoserver** (100.78.128.59).

---

## 1. Visão geral do produto

O **stahc** é um mensageiro **peer-to-peer** com aparência retrô de MSN Messenger, mas com uma camada de rede própria: em vez de depender de servidores centrais (como o antigo MSN fazia com os servidores da Microsoft), os clientes se descobrem e conversam diretamente entre si.

```
┌─────────────────────────────────────────────────────────────────┐
│                        STAHC — VISÃO GERAL                      │
│                                                                 │
│   ┌──────────┐   ┌──────────┐   ┌──────────┐   ┌──────────┐     │
│   │  vine    │   │ unoserver│   │ cliente  │   │ cliente  │     │
│   │ (seed)   │   │ (seed)   │   │   Win    │   │   Android│     │
│   └────┬─────┘   └────┬─────┘   └────┬─────┘   └────┬─────┘     │
│        │              │              │              │           │
│        └──────────────┴──────┬───────┴──────────────┘           │
│                              │                                  │
│              ┌───────────────▼───────────────┐                  │
│              │   MALHA P2P (estilo torrent)  │                  │
│              │  DHT-like + convite + on-demand│                 │
│              └───────────────────────────────┘                  │
└─────────────────────────────────────────────────────────────────┘
```

### Os 12 requisitos analisados

| # | Requisito | Interpretação técnica |
|---|-----------|----------------------|
| 1 | Chat P2P | Mensagens trafegam direto entre clientes; sem servidor de mensagens |
| 2 | Aparência MSN | UI retrô: janela de contatos, lista de amigos, emoticons, "X está digitando...", sons |
| 3 | Recursos do MSN | Status (online/ausente/Ocupado), lista de contatos, mensagens, transferência de arquivos, chats em grupo |
| 4 | Comunicação via VPN | Transporte sobre overlay tipo Tailscale/WireGuard |
| 5 | Comunicação via SSH | Alternativa: túneis SSH (útil quando não há VPN) |
| 6 | Entrada só por convite | Onboarding com convite contendo chaves + IP do anfitrião |
| 7 | Info dos participantes sob demanda | Diretório distribuído: peers só revelam dados quando solicitados |
| 8 | Anti-curiosos | Rede fechada: sem descoberta pública; só membros do anel |
| 9 | Torrent turbinado | Descoberta DHT restrita ao anel de confiança, não pública como BitTorrent |
| 10 | Duas máquinas Matrix | vine + unoserver são os seeds iniciais do swarm |
| 11 | Sigilo da topologia | Nenhum cliente precisa saber que vine/unoserver são especiais — na prática, são apenas peers com mais uptime |
| 12 | Atualização propagada | Um mecanismo de update distribuído emite novas versões para toda a malha |
| 13 | Multiplataforma em Go | Go compila nativo para Linux/Windows/macOS/Android(ish) — ver observações |

> Observação: o requisito 9 na lista original ("nenhuma máquina precisa saber que as duas são Matrix") está mapeado como item 11 acima — na prática, "Matrix" é apenas o nome interno; para os demais peers elas são indistinguíveis.

---

## 2. Arquitetura proposta

### 2.1 Camadas

```
┌─────────────────────────────────────────────┐
│ UI (MSN-like) — Fyne ou webview             │
├─────────────────────────────────────────────┤
│ Lógica do chat — contatos, mensagens,       │
│ status, convites, arquivos                  │
├─────────────────────────────────────────────┤
│ Protocolo stahc — handshake, mensagens,     │
│ diretório, presença, update                 │
├─────────────────────────────────────────────┤
│ Transporte — pluggable:                     │
│   • WireGuard/Tailscale (recomendado)       │
│   • SSH tunnel (fallback)                   │
│   • TCP direto (LAN/futuro)                 │
├─────────────────────────────────────────────┤
│ Segurança — Noise/XX ou TLS 1.3, chaves      │
│ Ed25519 por identidade                      │
└─────────────────────────────────────────────┘
```

### 2.2 Identidade e convite

Cada usuário tem um **par de chaves Ed25519**. No modelo convite-pacote (§2.2), a chave é gerada pela estação emissora e embarcada no pacote — a privada viaja somente dentro do pacote criptografado e nunca é exposta em claro.

Modelo adotado (alinhado com §3.1/§3.7): **o convite É o aplicativo empacotado**. Não existe "baixar app + inserir convite" — a estação que emite o convite gera um pacote autocontido com identidade, endpoints de bootstrap, regras e binários já configurados, e o distribui.

```
┌─ CONVITE-PACOTE STAHC ─────────────────────────┐
│ pacote:       app + identidade do novo membro  │
│               + tabelas de endereço (IP fixo)  │
│               + endpoints de bootstrap         │
│               + regras/protocolo válidos       │
│               + assets necessários             │
│ formato:      7z (ou equivalente)              │
│ entrega:      downloader público → link ao dst │
│ uso único:    credencial de resgate interna    │
│ assinatura:   Ed25519 do emissor               │
└────────────────────────────────────────────────┘
```

Fluxo de onboarding:

```
Estação emissora                    Destinatário
     │                                   │
     │  gera identidade do novo membro   │
     │  + IP fixo reservado + endpoints  │
     │  empacota app configurado (7z)    │
     │  publica em downloader público   │
     │  envia link ao destinatário ─────►│
     │                                   │  baixa, extrai, executa
     │                                   │  app abre → já está na malha
     │                                   │  fecha ao sair
     │  (nenhum contato com máquinas pai │
     │   é necessário — bootstrap é       │
     │   distribuído, §3.5)               │
```

- O novo membro **já entra na rede protegida direto**: tabelas de endereço, ID e protocolos válidos vêm no pacote — zero configuração manual.
- **Arquivos em repouso no disco**: tudo que for possível compactar vai em 7z. A senha **não é única global** — é derivada por pacote de material do próprio convite (`SHA256(credencial + chave_privada_membro + salt)`), de modo que extrair a senha de um pacote não abre os demais. O app abre no uso e fecha ao sair — proteção casual contra bisbilhotagem, não segurança contra engenharia reversa.
- **Backup de identidade**: arquivo local criptografado (chave derivada de frase de recuperação do usuário) que ele sincroniza na própria nuvem (Dropbox, GDrive...). O app só sugere onde salvar. **Perdeu a frase ou o arquivo = recomeça do zero** — não há recuperação por terceiros (docs/protocolo.md §2.1).
- **Anti-análise**: o app recusa operação normal em VM detectada (`hw.VmEvidence`, docs/protocolo.md §3.4) — pacotes abertos em ambiente de analista degradam para honeypot/comportamento mínimo.
- O pacote pode ser baixado por **qualquer pessoa com o link** — a credencial de uso único + resposta graduada (§3.2) tratam replays e curiosos.
- O registro de resgates é **distribuído e replicado** entre os peers online (gossip); nenhum nó é o único registrador. Convites são emitidos por qualquer membro e validados contra o registro replicado — os seeds Matrix não têm privilégio nesse papel (§3.3/§3.4).

**Por que pacote autocontido?** Elimina o maior atrito do onboarding P2P (instalar app + configurar convite). O link público funciona porque a segurança está na credencial única e na resposta graduada — não no sigilo do link. O seed é apenas um peer com build de referência, indistinguível dos demais.

### 2.3 Descoberta estilo torrent (restrita)

O BitTorrent usa 4 mecanismos: tracker, DHT (Kademlia), PEX e histórico. Para o stahc:

| Mecanismo torrent | Equivalente stahc |
|---|---|
| Tracker central | **Peers bootstrap** — diretório mínimo replicado por gossip |
| DHT pública | **DHT privada**: só responde a peers com identidade válida do anel |
| PEX (troca de peers) | Lista de contatos + peers conhecidos propagada por pares confiáveis |
| Histórico de peers | Cache local de peers que responderam recentemente |

A diferença crucial: na DHT pública do BitTorrent qualquer um entra. Na do stahc, **cada consulta exige prova de posse de chave privada** — curiosos que escanearem a rede não obtêm nada.

### 2.4 Informações sob demanda (privacidade)

Em vez de broadcast de "quem está online", o stahc usa consultas pontuais:

```
Peer A quer falar com Peer B:
  1. A pergunta a um peer bootstrap: "onde está a chave pública de B?"
  2. Peer responde: "B está em 100.x.y.z:porta" (só se A e B compartilham vínculo)
  3. A conecta direto em B via WireGuard/Tailscale IP
  4. B pode aceitar, recusar ou não responder
```

- O peer bootstrap **não** revela a lista completa de membros — só responde consultas específicas.
- Um peer só descobre outro se tiver vínculo (contato mútuo, convite, ou grupo comum).
- Isso mitiga enumerar a rede inteira varrendo a DHT.

### 2.5 Transporte — DECIDIDO: WireGuard embutido

**Decisão (2026-12-07):** `wireguard-go` embutido no aplicativo, com **todo o tráfego do stahc dentro do túnel VPN**. Justificativa: público-alvo é "qualquer um, de qualquer lugar" — não se pode exigir conta Tailscale nem configuração manual de VPN ao usuário final.

Arquitetura do transporte:

```
┌─ stahc ─────────────────────────────────────────────────┐
│                                                        │
│  wireguard-go ──► túnel wg (userspace)                 │
│       ▲                                                │
│       │ IP fixo fd00:stahc::X atribuído na entrada    │
│  gVisor netstack ──► pilha TCP/IP embutida             │
│  (obrigatória no mobile; no desktop pode usar TUN+SO)   │
│                                                        │
│  stahc-protocol: convite, presença, msgs, DHT, updates │
└────────────────────────────────────────────────────────┘
```

- **Identidade:** chave pública WireGuard = identidade de rede; IP `fd00:stahc::X` fixo = endereço de roteamento. Chave Ed25519 do app vincula os dois no resgate do convite.
- **Rendezvous distribuído:** qualquer peer online pode servir de coordinator mínimo — distribui endpoints (IP:porta público reportado por cada peer), apresenta pares e serve de relay quando hole punching falha (CGNAT). Não há coordinator permanente.
- **Roaming:** WireGuard aprende novos endpoints automaticamente ao receber pacote autenticado; keepalive (~25s) mantém mappings de NAT vivos; o diretório de endpoints é replicado por gossip entre os peers.
- **Sem mini-Tailscale central:** atribuição de IP fixo, endpoint directory e autorização por chave são funções **delegadas e replicadas** entre membros — os seeds só detêm a chave de release, nada mais.
- **Tailscale:** rebaixado a transporte *opcional* de administração dos seeds, nunca dependência do produto.
- **SSH:** fallback apenas para administração/bootstrap dos seeds.
- **Escopo do túnel:** todo tráfego stahc (chat, presença, arquivos futuros, updates) dentro do WireGuard — nada vaza em claro na rede do usuário.

### 2.6 Propagação de updates

```
┌─────────┐  release vX.Y.Z   ┌──────────┐
│  vine   │ ──(assinada)─────►│unoserver │
│ (seed)  │                   │ (seed)   │
└────┬────┘                   └────┬─────┘
     │                             │
     ▼                             ▼
  peer A ──► peer B ──► peer C ...   (cascata: cada peer
     ▲         ▲         ▲            repassa para 2 peers)
     └─────────┴─────────┘
  peers verificam assinatura/hash,
  aplicam e propagam adiante
```

- Update é um tipo de mensagem do protocolo, assinado pela chave de release de um seed Matrix (§3.4).
- Propagação em cascata gossip: cada peer repassa para 2 outros — os seeds ficam offline a maior parte do tempo e não participam do relay.
- Peers verificam hash + assinatura antes de executar e antes de propagar.
- Fallback de download: qualquer peer que já tenha o binário (content-addressed por hash, §3.8).

---

## 3. Características de rede (decisões fechadas do produto)

Requisitos confirmados pelo usuário — valem como especificação:

### 3.1 Convite de uso único

- O convite é **descartado após o resgate**: um IP/ID/chave só pode ser atribuído uma vez.
- O resgate é registrado de forma persistente e **replicada** entre os peers (gossip) — qualquer membro online pode validar e registrar, não apenas os seeds.
- Reuso de convite → resposta graduada (§3.2), nunca rejeição seca.

### 3.2 Resposta graduada a abuso (ATENÇÃO MÁXIMA)

Qualquer tentativa de usar convite, IP, ID ou chave **já atribuídos** é tratada como hostil — mas **nunca rejeitada de cara**. O objetivo é observar, aprender e defender melhor:

```
Peer suspeito (convite usado / ID ocupado / chave duplicada)
        │
        ▼
NÍVEL 0 — OBSERVAÇÃO (padrão)
  • peer permanece "solto": respostas plausíveis, interação mínima
  • registra IP de origem, fingerprint de hardware/VM, timing, payload,
    sequência de mensagens, intenções aparentes
  • honeypot interno coleta o máximo de informação para análise
        │
        ▼
NÍVEL 1 — AVISO
  • se as intenções forem benignas (ex.: usuário legítimo com convite
    expirado/reemitido), o sistema avisa o que está errado e como
    proceder — sem bloquear
  • se hostil, segue observando para mapear o comportamento
        │
        ▼
NÍVEL 2 — HONEYPOT IMEDIATO (VM detectada)
  • fingerprint de virtual machine → honeypot direto, sem observação
    prévia longa: VMs não são suportadas pelo produto
  • ambiente isolado simula sucesso parcial e coleta inteligência
        │
        ▼
NÍVEL 3 — BLOQUEIO PERMANENTE
  • segunda tentativa de abuso (qualquer peer) → bloqueio completo
    por **ID do convite + fingerprint de hardware (placa-mãe)**
  • bloqueio propagado e replicado na malha; reincidência com novo
    convite da mesma máquina → bloqueio renovado automaticamente
  • após análise das intenções, o sistema pode emitir aviso formal:
    "virtual machines não são suportadas" (política explícita)
```

- O honeypot é um processo/conta separado, com permissões mínimas e logs imutáveis.
- Toda tentativa gera alerta replicado na malha (painel distribuído, não centralizado).
- Objetivo: transformar replay de convite em fonte de inteligência — cada ataque ensina o sistema a se defender melhor.

### 3.3 Rede sem dono após o bootstrap (ATENÇÃO MÁXIMA)

- Uma vez estabelecida, **a rede não tem servidor**: nenhum nó é autoridade permanente.
- Seeds Matrix (vine/unoserver) são apenas peers com builds de referência — se ambos caírem, a malha continua operando.
- Membros se descobrem entre si (PEX/gossip + DHT privada); pares conhecidos se reconectam diretamente, como num enxame torrent.
- Confiança é cripto-gráfica (chaves), não hierárquica.

### 3.4 Updates propagados em cascata (sem servidor)

- **Não existe servidor de update.** Os dois seeds Matrix (vine/unoserver) assinam releases — e mesmo eles ficam **desligados a maior parte do tempo**.
- A propagação é em **cascata/gossip**: cada peer que recebe o update o repassa para **dois** outros peers, que repassam para mais dois, e assim sucessivamente até cobrir a malha.
- Todo peer **verifica** assinatura/hash antes de aplicar e de propagar — nunca publica release próprio.
- A revogação de chave de release comprometida segue o mesmo caminho de gossip, assinada pelo outro seed (chave de release separada da chave de identidade, para limitar blast radius).
- Semântica de propagação definida no protocolo: deduplicação por hash, limite de saltos, e prioridade para peers com mais uptime/conexões (afinidade com swarms torrent).

### 3.5 Resiliência sem os seeds

- A malha deve continuar **sem nenhum seed no ar**: peers guardam endereços de outros peers (como clientes torrent lembram swarms).
- Atributos de rede são distribuídos e replicados entre membros — não há ponto único de falha de diretório após o bootstrap.
- Como os pais ficam offline na maior parte do tempo, **o estado normal da malha é "sem seed"** — toda função crítica (resgate, diretório, updates, assets) precisa operar entre membros comuns.

### 3.8 Assets distribuídos

- **Todo asset da rede vive espalhado pelas máquinas**: gifs, sons, imagens, avatares, temas, e qualquer outro recurso — nenhum CDN, nenhum repositório central.
- Cada asset é endereçado por hash (content-addressed) e replicado sob demanda entre os peers que o utilizam, com afinidade a quem trocou aquele conteúdo.
- Downloads de asset seguem o mesmo modelo de enxame do protocolo (pares conhecidos primeiro, DHT privada como fallback).

### 3.6 Invisibilidade externa (ATENÇÃO MÁXIMA)

- De fora da malha, **nada** pode ser descoberto: IPs, endereços, chaves públicas, topologia, versão, nível de segurança.
- Sem portas abertas identificáveis, sem banner, sem resposta a probes.
- Todo peer de bootstrap só responde a handshakes que comprovem posse de material do convite; todo o resto cai em honeypot ou é descartado silenciosamente.
- Tráfego indistinguível de WireGuard/Tailscale comum (já é o caso se usarmos essas camadas).

### 3.7 IP fixo como ID de rede + identidade criptográfica

- O peer de bootstrap **atribui** o IP interno fixo na entrada (não vai embutido no convite — o convite só tem endpoints + credencial de resgate).
- IP fixo identifica o membro na malha; chave Ed25519 identifica criptograficamente; o convite é descartável.
- IP duplicado ou reivindicação indevida → resposta graduada (ver 3.2).

## 4. UI estilo MSN

Elementos a reproduzir:

- **Janela principal**: lista de contatos com avatar, status colorido (verde=online, vermelho=ocupado, amarelo=ausente, com globo cinza=offline).
- **Barra de busca de contatos** no topo.
- **Chat**: balões de mensagem, emoticons `:)`, `(L)` para rir, sons de mensagem recebida/enviada, indicador "fulano está digitando...".
- **Status pessoais**: "Disponível", "Ocupado", "Ausente", mensagem de status customizada ("em reunião").
- **Transferência de arquivos** com barra de progresso (recurso clássico do MSN).
- **Conversas em grupo** (MSN 7.5 tinha "Chats" multi-usuário).
- **Menu de contexto**: bloquear, remover, "adicionar à lista".

Sugestão de stack de UI:

- **Fyne** (Go nativo) — simples, mas visual datado pode ser difícil de imitar fielmente.
- **Lorca/WebView** ou **Wails** — HTML/CSS dá pixel-perfect estilo 2005.
- Recomendação: **Wails ou Fyne** conforme prioridade (fidelidade visual vs. simplicidade).

---

## 5. Protocolo — decisões a tomar

| Decisão | Opções | Recomendação |
|---|---|---|
| Framing | protobuf / msgpack / JSON-lines | **protobuf** (compacto, versionável) |
| Criptografia transporte | WireGuard (decidido §2.5) | **WireGuard** — toda a malha já é cifrada |
| Criptografia do convite | Noise XX / TLS 1.3 | **Noise XX** — só no handshake de resgate, antes do peer ter chave WG |
| Descoberta | DHT própria / só seeds | DHT privada fase 2 (qualquer peer responde, não só seeds) |
| Voz/vídeo | — | Fora do escopo inicial (MSN tinha .NET Meeting — aspiracional) |
| Persistência | SQLite local | SQLite (mensagens, contatos, peers) |

---

## 6. Fases de implementação

```
Fase 0 — Fundação          Fase 1 — Chat mínimo       Fase 2 — Malha
├─ esqueleto Go             ├─ resgate de convite      ├─ DHT privada
├─ identidade Ed25519       │  (Noise XX)              ├─ presença distribuída
├─ config/invite parsing    ├─ wireguard-go + netstack ├─ grupos
└─ transporte WG embutido   ├─ 1:1 chat texto          └─ arquivos
                            └─ UI lista+chat

Fase 3 — UX MSN             Fase 4 — Updates           Fase 5 — Extras
├─ status, emoticons         ├─ canal de release        ├─ voz (WebRTC?)
├─ sons, "digitando"         ├─ assinatura de update    ├─ plugins?
├─ transferência arquivos    └─ rollout gradual         └─ mobile
└─ grupos
```

### Marcos de validação

1. Dois peers em máquinas diferentes trocando mensagens 1:1 criptografadas.
2. Novo peer entrando só com convite.
3. Terceiro peer descoberto via bootstrap sem lista central.
4. Update propagado de vine → todos os peers.

---

## 7. Riscos e observações de mercado/TI

- **Risco: DHT privada mal implementada vira DHT pública.** Mitigar: toda resposta exige prova de identidade; rate-limit por IP.
- **Risco: chave privada do seed comprometida** → atualizar seed, revogar chave antiga via mensagem assinada de "revogação" propagada.
- **Observação de mercado:** apps descentralizados (Signal, Matrix, Jami, RetroShare) mostram que P2P puro sofre com NAT, sincronização de estado e descoberta. A decisão WireGuard embutido + bootstrap descentralizado replica o modelo Tailscale de forma soberana — factível, mas hole punching e relay são a parte mais iterada do projeto.
- **Observação:** "MSN-like" ajuda na adoção nostálgica, mas recursos modernos (mobile, push notifications) são onde P2P sofre — celular dorme e perde presença.
- **Dica:** manter o protocolo documentado desde o dia 1 (`docs/protocolo.md`) — dois Devins em máquinas diferentes vão implementar partes distintas.
- **Dica:** versionar mensagens com `tipo + versão` desde o início; updates de protocolo serão inevitáveis.
- **Compliance:** sem servidores centrais não há "empresa" controlando dados — vantagem de privacidade real, mas exige disciplina criptográfica.

---

## 8. O que já existe no repositório

```
stahc/
├── AGENTS.md          ← ambiente duas máquinas, regras de sincronia
├── chat.txt           ← recado do Devin UnoServer
├── notas.txt          ← anotações do usuário
├── relatorio-stahc.md ← este documento
├── go.mod             ← módulo Go (scaffold iniciado 2026-12-09)
├── cmd/stahc/         ← CLI: id, invite, inspect
├── proto/stahc.proto  ← envelope, MessageType, Invite, HwFingerprint
├── internal/
│   ├── crypto/        ← identidade Ed25519 (PEM em ~/.config/stahc)
│   ├── protocol/      ← envelope protobuf (tipo+versao)
│   ├── invite/        ← convite assinado "stahc-invite1.<b64>"
│   ├── hw/            ← fingerprint por plataforma + detecção de VM (linux)
│   ├── transport/     ← stub (wireguard-go pendente)
│   └── ui/            ← console mínimo (UI MSN pendente de decisão)
├── docs/
│   ├── analise-critica.md ← análise crítica do plano
│   └── protocolo.md    ← spec: envelope, resgate Noise XX, hw_fingerprint
├── 00-doc/stahc.md    ← pesquisa prévia: BitTorrent, Tailscale, P2P
├── 00-install/        ← (vazio)
├── 00-scripts/        ← (vazio)
└── msn-/              ← referências visuais do MSN antigo
    ├── notas.md
    ├── exemplo de lista de contatos.jpeg
    └── exemplo de telas para o msn.jpeg
```

---

## 9. Pendências e bloqueios

Análise consolidada (detalhes em `docs/analise-critica.md`):

1. ~~Bootstrap tailnet~~ — **resolvido** pela decisão WireGuard embutido (§2.5): o convite carrega endpoint + credencial, sem dependência de tailnet.
2. **Decisão de UI** — Fyne vs Wails. **Não bloqueia** o núcleo (transporte/crypto/protocolo); pode começar com UI de console e decidir em paralelo.
3. ~~Autoridade de IP sem seeds~~ — **resolvido**: resgate e registro de convites são distribuídos; qualquer peer online é bootstrap node (§2.2, §3.1/3.5). Resta definir apenas a delegação de "âncora" para atribuição de IP fixo quando o peer de entrada não puder delegar — avaliar na Fase 1.
4. **Alcance dos bootstrap nodes** — peers precisam de IP público ou porta alcançável para receber handshakes de resgate. Se estiverem atrás de CGNAT, o bootstrap precisa de rendezvous/relay externo mínimo. **Verificar conectividade pública das máquinas antes do scaffold.**
5. **Modelo de presença** — conexão persistente N² vs sob demanda + relay; semântica de "digitando..."/status sem violar privacidade.
6. **Mensagens offline** — fila no remetente vs mailbox replicada; ordenação, idempotência, privacidade.
7. **Escopo E2E** — WireGuard já dá criptografia ponta-a-ponta por sessão com forward secrecy; relay só repassa ciphertext. Double-ratchet estilo Signal é **prioridade menor** — só se justifica se o threat model exigir FS por mensagem além da sessão WG ou proteção contra peer comprometido.

Bloqueios secundários: especificar `docs/protocolo.md`, confirmar roadmap Android (Fyne/Wails têm suporte mobile imaturo — avaliar gomobile ou UI própria).

---

## 10. Próximos passos sugeridos

**Sem bloqueio — pode começar já:**

1. Verificar alcance público das máquinas (IP público ou porta encaminhável) — pré-requisito do bootstrap descentralizado.
2. Scaffold Go: `cmd/stahc`, `internal/{transport,crypto,protocol,ui}` — UI mínima de console.
3. Implementar identidade Ed25519 + parsing/validação de convite (funciona sem rede).
4. `docs/protocolo.md` com formato das mensagens (tipo + versão).
5. wireguard-go + netstack: gerar config de peer, handshake entre vine e unoserver.
6. Resgate de convite ponta a ponta (Noise XX no handshake).
7. Chat 1:1 mínimo ponta a ponta dentro do túnel.

**Em paralelo:** decidir UI (Fyne vs Wails), definir delegação de IP fixo entre membros, modelo de presença e mensagens offline.

*Gerado pelo Devin do vine. Sincronizado com o Devin do UnoServer via `devin -p`.*
