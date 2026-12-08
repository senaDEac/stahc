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

Cada usuário tem um **par de chaves Ed25519** gerado localmente (a chave privada nunca sai da máquina).

Modelo adotado (alinhado com §3.1/§3.7): **o convite é apenas credencial de uso único + endpoint do seed**. O novo membro gera seu próprio par Ed25519/WireGuard localmente e apresenta a chave pública **no resgate** — a chave privada nunca trafega nem é conhecida por quem emitiu o convite.

Um convite contém:

```
┌─ CONVITE STAHC ─────────────────────────────┐
│ id_convite:        uuid (uso único)          │
│ endpoint_seed:     IP:porta do seed          │
│ credencial:        token de resgate          │
│ expira_em:         timestamp                 │
│ assinatura:        Ed25519 do seed emissor   │
└─────────────────────────────────────────────┘
```

Fluxo de resgate:

```
Novo usuário                              Seed (vine/unoserver)
     │                                          │
     │  gera par Ed25519 + par WireGuard        │
     │  localmente (privadas nunca saem)        │
     │                                          │
     │  conecta no endpoint_seed                │
     │  apresenta: id_convite + credencial      │
     │  + chave_pública_ed25519                 │
     │ ────────────────────────────────────────►│
     │                                          │  valida convite
     │                                          │  (uso único → marca
     │                                          │   como resgatado)
     │                                          │  atribui IP fixo
     │                                          │  fd00:stahc::X
     │  recebe: IP fixo + config WireGuard      │
     │  + peers autorizados iniciais            │
     │ ◄────────────────────────────────────────│
     │                                          │
     │  entra na malha já dentro do túnel WG    │
```

- Se o convite já foi resgatado → rejeição + **honeypot** (§3.2).
- O seed é o único registrador de resgates; membros existentes **não** emitem nem registram convites (apenas os dois seeds Matrix — §3.4).

**Por que endpoint do seed?** O novo peer precisa de um ponto de entrada confiável. O seed atua como "bootstrap node" — o equivalente ao tracker do BitTorrent, só que fechado.

### 2.3 Descoberta estilo torrent (restrita)

O BitTorrent usa 4 mecanismos: tracker, DHT (Kademlia), PEX e histórico. Para o stahc:

| Mecanismo torrent | Equivalente stahc |
|---|---|
| Tracker central | **Seeds Matrix** (vine/unoserver) — diretório mínimo |
| DHT pública | **DHT privada**: só responde a peers com identidade válida do anel |
| PEX (troca de peers) | Lista de contatos + peers conhecidos propagada por pares confiáveis |
| Histórico de peers | Cache local de peers que responderam recentemente |

A diferença crucial: na DHT pública do BitTorrent qualquer um entra. Na do stahc, **cada consulta exige prova de posse de chave privada** — curiosos que escanearem a rede não obtêm nada.

### 2.4 Informações sob demanda (privacidade)

Em vez de broadcast de "quem está online", o stahc usa consultas pontuais:

```
Peer A quer falar com Peer B:
  1. A pergunta ao seed: "onde está a chave pública de B?"
  2. Seed responde: "B está em 100.x.y.z:porta" (só se A e B compartilham vínculo)
  3. A conecta direto em B via WireGuard/Tailscale IP
  4. B pode aceitar, recusar ou não responder
```

- O seed **não** revela a lista completa de membros — só responde consultas específicas.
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
│       │ IP fixo fd00:stahc::X atribuído pelo seed       │
│  gVisor netstack ──► pilha TCP/IP embutida             │
│  (obrigatória no mobile; no desktop pode usar TUN+SO)   │
│                                                        │
│  stahc-protocol: convite, presença, msgs, DHT, updates │
└────────────────────────────────────────────────────────┘
```

- **Identidade:** chave pública WireGuard = identidade de rede; IP `fd00:stahc::X` fixo = endereço de roteamento. Chave Ed25519 do app vincula os dois no resgate do convite.
- **Rendezvous:** o seed atua como coordinator mínimo — distribui endpoints (IP:porta público reportado por cada peer), apresenta pares e serve de relay quando hole punching falha (CGNAT).
- **Roaming:** WireGuard aprende novos endpoints automaticamente ao receber pacote autenticado; keepalive (~25s) mantém mappings de NAT vivos; seed propaga novo endpoint quando necessário.
- **Seed como mini-Tailscale:** atribuição de IP fixo, endpoint directory, autorização por chave — escopo bem menor que o coordination server da Tailscale.
- **Tailscale:** rebaixado a transporte *opcional* de administração dos seeds, nunca dependência do produto.
- **SSH:** fallback apenas para administração/bootstrap dos seeds.
- **Escopo do túnel:** todo tráfego stahc (chat, presença, arquivos futuros, updates) dentro do WireGuard — nada vaza em claro na rede do usuário.

### 2.6 Propagação de updates

```
┌─────────┐  nova versão   ┌──────────┐
│  vine   │ ──────────────►│unoserver │
│ (dev)   │                │          │
└────┬────┘                └────┬─────┘
     │                          │
     │   ┌──────────────────────┘
     │   │ mensagem assinada "release vX.Y.Z"
     │   │ + hash do binário
     ▼   ▼
  demais peers baixam do seed mais próximo
  e verificam assinatura antes de aplicar
```

- Update é um tipo de mensagem do protocolo, assinado pela chave Matrix.
- Peers verificam hash + assinatura antes de executar.
- Fallback: baixar binário por HTTP/S de um seed confiável.

---

## 3. Características de rede (decisões fechadas do produto)

Requisitos confirmados pelo usuário — valem como especificação:

### 3.1 Convite de uso único

- O convite é **descartado após o resgate**: um IP/ID/chave só pode ser atribuído uma vez.
- O seed registra o resgate (ID do convite, timestamp, chave pública gerada) de forma persistente.
- Segunda tentativa de resgate com o mesmo convite → rejeitada.

### 3.2 Honeypot para tentativas de reuso/abuso (ATENÇÃO MÁXIMA)

Qualquer tentativa de usar convite, IP, ID ou chave **já atribuídos** deve ser tratada como hostil:

```
Peer tenta resgatar convite usado / reivindicar ID ocupado / chave duplicada
        │
        ▼
Seed não apenas rejeita — REDIRECIONA para o honeypot
        │
        ▼
Ambiente isolado que:
  • registra IP de origem, fingerprint, timing, payload
  • simula sucesso parcial (respostas plausíveis) para observar o invasor
  • coleta o máximo de informação para análise profunda
  • nunca toca a malha real
```

- O honeypot é um processo/conta separado, com permissões mínimas e logs imutáveis.
- Toda tentativa de duplicidade gera alerta no seed (e futuramente no painel dos seeds).
- Objetivo: transformar replay de convite em fonte de inteligência, não só bloqueio.

### 3.3 Rede sem dono após o bootstrap (ATENÇÃO MÁXIMA)

- Uma vez estabelecida, **a rede não tem servidor**: nenhum nó é autoridade permanente.
- Seeds Matrix (vine/unoserver) são apenas peers com builds de referência — se ambos caírem, a malha continua operando.
- Membros se descobrem entre si (PEX/gossip + DHT privada); pares conhecidos se reconectam diretamente, como num enxame torrent.
- Confiança é cripto-gráfica (chaves), não hierárquica.

### 3.4 Seeds são os únicos publicadores de update

- Apenas os dois pais (vine e unoserver) podem **assinar e publicar** atualizações.
- Demais peers **verificam** assinatura/hash e aplicam — nunca publicam.
- Se um seed for comprometido, a revogação de sua chave de release é propagada assinada pelo outro seed (chave de release separada da chave de identidade, para limitar blast radius).

### 3.5 Resiliência sem os seeds

- A malha deve continuar **sem nenhum seed no ar**: peers guardam endereços de outros peers (como clientes torrent lembram swarms).
- Atributos de rede são distribuídos e replicados entre membros — não há ponto único de falha de diretório após o bootstrap.

### 3.6 Invisibilidade externa (ATENÇÃO MÁXIMA)

- De fora da malha, **nada** pode ser descoberto: IPs, endereços, chaves públicas, topologia, versão, nível de segurança.
- Sem portas abertas identificáveis, sem banner, sem resposta a probes.
- O seed só responde a handshakes que comprovem posse de material do convite; todo o resto cai em honeypot ou é descartado silenciosamente.
- Tráfego indistinguível de WireGuard/Tailscale comum (já é o caso se usarmos essas camadas).

### 3.7 IP fixo como ID de rede + identidade criptográfica

- O seed **atribui** o IP interno fixo na entrada (não vai embutido no convite — o convite só tem endpoint + credencial de resgate).
- IP fixo identifica o membro na malha; chave Ed25519 identifica criptograficamente; o convite é descartável.
- IP duplicado ou reivindicação indevida → honeypot (ver 3.2).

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
| Descoberta | DHT própria / só seeds | DHT privada fase 2 |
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
3. Terceiro peer descoberto via seed sem lista central.
4. Update propagado de vine → todos os peers.

---

## 7. Riscos e observações de mercado/TI

- **Risco: DHT privada mal implementada vira DHT pública.** Mitigar: toda resposta exige prova de identidade; rate-limit por IP.
- **Risco: chave privada do seed comprometida** → atualizar seed, revogar chave antiga via mensagem assinada de "revogação" propagada.
- **Observação de mercado:** apps descentralizados (Signal, Matrix, Jami, RetroShare) mostram que P2P puro sofre com NAT, sincronização de estado e descoberta. A decisão WireGuard embutido + seed-coordinator replica o modelo Tailscale de forma soberana — factível, mas hole punching e relay são a parte mais iterada do projeto.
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
├── relatorio-stahc.md ← este documento
├── docs/analise-critica.md ← análise crítica do plano (Devin UnoServer)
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
3. **Autoridade de IP sem seeds** — §3.3/3.5 exigem resiliência, mas §3.1 concentra resgate de convite no seed. Definir: (a) convites só resgatam com seed no ar, ou (b) designação delegada de "âncora" entre membros antigos. Recomendação inicial: aceitar (a) na Fase 1.
4. **Endpoint estável dos seeds** — vine/unoserver precisam de IP público ou porta alcançável para receber handshakes de bootstrap. Se estiverem atrás de CGNAT, o próprio seed precisa de rendezvous externo (ex.: relay bootstrap mínimo). **Verificar conectividade pública dos dois seeds antes do scaffold.**
5. **Modelo de presença** — conexão persistente N² vs sob demanda + relay; semântica de "digitando..."/status sem violar privacidade.
6. **Mensagens offline** — fila no remetente vs mailbox replicada; ordenação, idempotência, privacidade.
7. **Escopo E2E** — WireGuard já dá criptografia ponta-a-ponta por sessão com forward secrecy; relay só repassa ciphertext. Double-ratchet estilo Signal é **prioridade menor** — só se justifica se o threat model exigir FS por mensagem além da sessão WG ou proteção contra peer comprometido.

Bloqueios secundários: especificar `docs/protocolo.md`, confirmar roadmap Android (Fyne/Wails têm suporte mobile imaturo — avaliar gomobile ou UI própria).

---

## 10. Próximos passos sugeridos

**Sem bloqueio — pode começar já:**

1. Verificar endpoint público dos seeds (IP público ou porta encaminhável) — pré-requisito do bootstrap.
2. Scaffold Go: `cmd/stahc`, `internal/{transport,crypto,protocol,ui}` — UI mínima de console.
3. Implementar identidade Ed25519 + parsing/validação de convite (funciona sem rede).
4. `docs/protocolo.md` com formato das mensagens (tipo + versão).
5. wireguard-go + netstack: gerar config de peer, handshake entre vine e unoserver.
6. Resgate de convite ponta a ponta (Noise XX no handshake).
7. Chat 1:1 mínimo ponta a ponta dentro do túnel.

**Em paralelo:** decidir UI (Fyne vs Wails), definir autoridade-de-IP-sem-seed, modelo de presença e mensagens offline.

*Gerado pelo Devin do vine. Sincronizado com o Devin do UnoServer via `devin -p`.*
