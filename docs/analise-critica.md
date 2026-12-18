# Análise crítica — `relatorio-stahc.md`

> Revisão do relatório de arquitetura do stahc, feita pelo Devin do vine em 2026-12-07.
> Objetivo: registrar o que está bem resolvido, o que ainda está aberto e os riscos que o relatório subestima.

---

## 1. Veredito curto

O relatório é um bom ponto de partida: a arquitetura em camadas é coerente, a escolha de Tailscale/WireGuard como transporte resolve NAT e bootstrap de forma pragmática, e o modelo "seeds indistinguíveis" evita o erro clássico de centralizar autoridade. **Mas o documento ainda não está pronto para virar scaffold**: quatro decisões estruturais estão em aberto — bootstrap tailnet, modelo de presença, stack de UI e política de mensagens offline — e elas mudam o desenho do protocolo.

---

## 2. Pontos fortes

- **Separação de camadas bem pensada**: UI / lógica / protocolo / transporte / segurança permite trocar transporte (Tailscale → SSH → TCP) sem reescrever o chat.
- **Convite assinado**: resolve onboarding sem servidor central e dá rastreabilidade de quem introduziu cada membro.
- **Tailscale primeiro**: decisão acertada. NAT traversal, IPs estáveis e criptografia de transporte vêm de graça; SSH fica como fallback natural.
- **DHT privada em fase 2**: adiar a parte mais complexa é correto. PEX + seeds já cobrem o caso de uso inicial.
- **Seeds sem privilégio especial**: bons para resiliência — se ambos caírem, peers existentes continuam conversando.
- **Riscos já apontados**: DHT virando pública, comprometimento de chave do seed, dependência do coordenador Tailscale e fragilidade de presença em mobile estão no relatório.

---

## 3. Bloqueios — decisões que precisam vir antes do código

### 3.1 Bootstrap tailnet

O relatório diz "convite contém IP do anfitrião", mas não responde como um **novo usuário entra na tailnet**. Isso é o maior buraco do desenho:

- Quem controla a conta Tailscale/Headscale? Um tailnet por rede comunitária exige admin, auth keys, aprovação de nós e revogação.
- Se o convite só funciona para quem já está no tailnet, o onboarding real depende de um passo manual fora do stahc.
- Se a resposta for "cada um usa o próprio tailnet", o modelo de compartilhamento de máquinas do Tailscale fica bem mais complexo (ACLs direcionais, grants, quarentena).
- E se **os dois seeds estiverem offline**? Peers existentes seguem, mas ninguém novo entra — é preciso documentar isso como limitação aceita ou ter um terceiro bootstrap.

**Decisão necessária:** definir se o stahc assume um tailnet único gerenciado (com procedimento de convite de nó), self-hosted via Headscale, ou se o transporte SSH/TCP direto vira o bootstrap primário e Tailscale é só otimização.

### 3.2 Modelo de presença

"Presença distribuída" aparece na Fase 2 sem definição. Presença é o recurso mais difícil de um chat P2P:

- O que significa "online"? Ter o processo aberto? Estar conectado a pelo menos um peer? Heartbeat recente?
- Quem guarda o estado? Opções: (a) seed responde consultas de presença; (b) gossip entre contatos; (c) cada peer assina sua presença e distribui aos contatos. Cada uma tem custo de privacidade e complexidade diferentes.
- Tensão com "informações sob demanda": mostrar "contato online" exige consultar alguém. Latência e disponibilidade do resolvedor viram parte da UX.
- "Está digitando..." e status customizado são efêmeros — precisam de TTL curto e não devem ser propagados pelo seed.

**Decisão necessária:** escrever o modelo de presença em `docs/protocolo.md` antes de implementar — quem assina, quem guarda, qual TTL, o que é público vs. privado.

### 3.3 Decisão de UI

O relatório lista Fyne e Wails como opções e não decide. Isso bloqueia o scaffold porque a UI define dependências (CGO/WebKit vs. toolkit nativo), empacotamento e — principalmente — **se mobile/Android entra no roadmap**:

- **Wails/Lorca (webview):** fidelidade visual estilo MSN 2005 é muito maior (HTML/CSS), mas puxa dependência de WebKit/Chromium e complica empacotamento; suporte mobile é fraco.
- **Fyne:** Go puro, desktop e mobile, porém imitar o visual MSN com fidelidade é mais trabalhoso.
- **Gio/outro:** mais controle, mais código.

**Decisão necessária:** o usuário vai escolher a stack. Recomendação técnica: se o objetivo for "MSN fiel no desktop", Wails; se for "multiplataforma de verdade incluindo mobile", Fyne. As imagens em `msn-/` devem virar referência visual antes de codar qualquer tela.

### 3.4 Mensagens offline

O relatório não trata mensagens offline — e num chat P2P isso é uma decisão de arquitetura, não um detalhe:

- **Sem servidor central, quem guarda a mensagem?** Opções:
  1. **Fila no remetente**: remetente só envia quando o destinatário estiver online — simples, mas remetente offline = mensagem nunca sai.
  2. **Mailbox no seed**: seed guarda e entrega depois — reintroduz centralização e vira alvo de ataque/subpoena.
  3. **Encaminhamento oportunista**: peers mutuamente conhecidos retransmitem — mais P2P, mais complexo, sem garantia.
- Independentemente da opção: ordenação, idempotência (mensagem duplicada), expiração e tamanho máximo precisam estar no protocolo.
- Privacidade: guardar mensagem cifrada no seed ainda vaza metadado (quem falou com quem, quando).

**Decisão necessária:** escolher a política de store-and-forward e documentar no protocolo. Sugestão: começar com fila no remetente + "entregar quando possível", e tratar mailbox como feature posterior e opcional.

---

## 4. Riscos que o relatório subestima

| Risco | Por que importa | Mitigação sugerida |
|---|---|---|
| **Atualização via P2P** | Update assinado é cadeia de suprimento: uma chave Matrix comprometida distribui malware para toda a malha | Assinatura dedicada de release, hash pinning, rollout gradual, canal de update separado do chat, possibilidade de revogar versão |
| **Noise XX vs TLS 1.3** | Noise é elegante mas adiciona complexidade de handshake; TLS 1.3 sobre TCP já dá AEAD + autenticação | Como Tailscale já cifra o transporte, considerar TLS 1.3 com pinning de chave Ed25519 no MVP; Noise fica para quando houver transporte não confiável |
| **DHT privada** | Implementar Kademlia restrito é projeto grande; bug de autenticação = DHT pública | Fase 2 mesmo. Antes disso, PEX + lista de contatos resolve |
| **Nome "Matrix"** | Colide com o protocolo Matrix.org — vai confundir buscas e documentação | Renomear papel para "seed"/"bootstrap" no vocabulário do projeto |
| **Android** | Go mobile é fraco e Wails não ajuda; presença em celular dorme e perde heartbeat | Declarar desktop-first; mobile como cliente separado no futuro |
| **Transferência de arquivos** | Chunking, resume, limites de tamanho e moderação de conteúdo não estão no relatório | Especificar no protocolo antes da Fase 3 |
| **Spam/DoS na malha** | Sem servidor central, rate-limit precisa ser por identidade, não por IP | Rate-limit por chave pública + IP; convite revogável |
| **TOFU vs verificação** | MSN não tinha verificação de identidade; stahc tem chaves — precisa decidir se mostra fingerprint | Mostrar fingerprint curto no perfil; aviso ao trocar chave |

---

## 5. Recomendações de sequência

1. **Decidir UI primeiro** (bloqueio do usuário) — sem isso o scaffold mistura decisões.
2. Escrever `docs/protocolo.md`: framing, catálogo de mensagens (`tipo + versão`), handshake, presença, mensagens offline, convites, update.
3. Scaffold Go mínimo: `cmd/stahc`, `internal/{transport,crypto,protocol}` — **UI por último**.
4. Identidade Ed25519 + convite + transporte TCP sobre IP Tailscale entre vine e unoserver.
5. Chat 1:1 ponta a ponta com TLS 1.3/pinning; medir antes de introduzir Noise.
6. Presença e mensagens offline como features explícitas do protocolo, não improviso.
7. DHT privada só depois que PEX + contatos se mostrarem insuficientes.

---

## 6. Conclusão

O relatório acerta a direção (P2P fechado sobre Tailscale, seeds indistinguíveis, fases incrementais), mas trata quatro problemas estruturais como se fossem detalhes de implementação: **como alguém entra na tailnet, o que é "online", qual UI e o que fazer com mensagem para peer offline**. Enquanto essas quatro decisões não estiverem escritas, qualquer scaffold vai carregar suposições que serão caras de reverter.
