# Especificações da UI — stahc

## Tamanho mínimo das janelas

O tamanho mínimo de cada janela da UI é **fixo por tipo de pane**,
definido em `internal/ui/shell.py` (`PANE_MIN` / `pane_min_size`):

| Tipo de pane | Mínimo (L×A) |
|--------------|--------------|
| `contacts`   | 300×200 px   |
| chats (`chat:*`, demais panes) | 490×470 px |
| toasts (`toast:*`) | 328×118 px (tamanho fixo, sem redimensionar) |

A regra é aplicada via `set_size_request` na `Gtk.Window` — o WM
recusa redimensionar abaixo do piso.

### Geometria salva (`shell.geom.json`)

Separado do mínimo, `~/.config/stahc/shell.geom.json` guarda a
**última geometria** de cada pane no formato `[x, y, largura, altura]`:

- Ao abrir uma janela, ela **restaura posição e tamanho** salvos
  (clampeados ao mínimo fixo do tipo).
- `save_geom` grava a cada ~1s quando a geometria muda.
- Fechar uma janela não remove sua geometria; ao reabrir, volta
  onde e com o tamanho que estava.
- Cada máquina tem seu próprio `shell.geom.json`.

> **Histórico**: antes o piso era derivado do último tamanho salvo
> (`max(geom, 200)`) — o que fazia o mínimo "erodir" a cada resize:
> encolher uma janela uma vez baixava permanentemente seu piso.
> Corrigido separando mínimo fixo (restauração de UX) de geometria
> (posição/tamanho lembrado).

## Comportamento

- O mínimo é por **tipo** de pane, igual nas duas máquinas.
- O tamanho/posição restaurados são **por máquina** (cada uma tem seu
  `shell.geom.json`).
- Janelas de toast (avisos) medem 328×118 px fixo, sem redimensionar.
- **Aviso de nova mensagem** (`toast:msg:<conv>:<seq>`, `message.html`):
  persistente — **não some sozinho**; clicar em qualquer ponto abre a
  janela de chat da conversa (`POST /api/ui/open`) e fecha o toast; o X
  fecha sem abrir. **Cada mensagem gera um card novo** (id único por
  seq, mesmo com card/chat da conversa já aberto) e toca o som uh-oh.
- **Pilha de toasts** (`shell.py`, `toast_stack`/`restack_toasts`):
  estilo "baralho" — o card mais novo fica na **posição original**
  (canto inferior direito) e cada cartão mais antigo é colocado
  **10px acima e 10px à esquerda** do seguinte, sucessivamente (um
  filete de 10px espreita por carta). Os antigos ficam atrás na ordem
  de janelas. `restack_toasts` recalcula a cada criação/fechamento —
  fechar um card do meio reflui os de trás. Implementação:
  `WindowTypeHint.UTILITY` (não `NOTIFICATION` — o muffin/Cinnamon
  reposiciona janelas NOTIFICATION e ignora `move()` do cliente) +
  `decorated(False)`, `keep_above`, `skip_taskbar`,
  `accept_focus(False)`, `stick`.
- O id do pane vai no parâmetro `pane` (o `conv` é só para abrir o
  chat) — bug histórico: a página postava `conv` no `/api/ui/closed`,
  o pane nunca saía do `paneManager` e a dedup suprimia todos os
  toasts seguintes da conversa.
- **Abrir chat** (clique em contato ou toast): `/api/ui/open` incrementa
  `focus` do pane; o shell compara com o último visto e dá
  `win.present()` — a janela vem ao topo/foco tanto se é nova quanto
  se já estava aberta atrás de outras.
- **Fechar a janela de contatos** abre diálogo "Sair do stahc?"
  (`delete-event` no `shell.py`): **Sair** → fecha todos os outros
  panes/janelas (inclusive cards de toast) via `/api/ui/closed`, troca
  a página da janela de usuários por `deslogando.html` (spinner +
  "Deslogando!" em verde) e chama `POST /api/quit` — o nó faz
  `BroadcastOffline()` (PRESENCE `online=false` a todos os peers →
  offline **imediato** nos contatos, sem esperar o sweep de ~45s) e
  morre após ~800ms; o shell sai ~8s depois sem API. **Segundo
  plano** → janela fecha e não reabre, nó segue na malha (toasts e
  sons continuam; chats abrem pelo clique no toast); **Cancelar** →
  não fecha. Fechar qualquer outra janela só fecha o pane.
- **Notificação desktop (`notify-send`) removida** (18/dez/2026): o
  aviso é só o toast nativo + som uh-oh. `/api/notify` continua
  existindo para renderizar HTML de toast sob demanda, mas não dispara
  notificação do sistema.
