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
- Janelas de toast (avisos) mantêm tamanho fixo de 328×118 px.
- **Aviso de nova mensagem** (`toast:msg:<conv>:<seq>`, `message.html`):
  persistente — **não some sozinho**; clicar em qualquer ponto abre a
  janela de chat da conversa (`POST /api/ui/open`) e fecha o toast; o X
  fecha sem abrir. **Cada mensagem gera um card novo** (id único por
  seq, mesmo com card/chat da conversa já aberto) e toca o som uh-oh;
  os cards antigos **sobem** na pilha — o mais novo fica embaixo, no
  canto inferior direito (`restack_toasts` no `shell.py`, reempilha
  também quando um card fecha). O id do pane vai no parâmetro `pane`
  (o `conv` é só para abrir o chat) — bug histórico: a página postava
  `conv` no `/api/ui/closed`, o pane nunca saía do `paneManager` e a
  dedup suprimia todos os toasts seguintes da conversa.
- **Notificação desktop (`notify-send`) removida** (18/dez/2026): o
  aviso é só o toast nativo + som uh-oh. `/api/notify` continua
  existindo para renderizar HTML de toast sob demanda, mas não dispara
  notificação do sistema.
