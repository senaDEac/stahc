# Especificações da UI — stahc

## Tamanho mínimo das janelas

O tamanho mínimo de cada janela da UI (contatos e chats) é preservado
por máquina a partir do último tamanho registrado em
`~/.config/stahc/shell.geom.json` (formato `[x, y, largura, altura]`).
O valor mínimo absoluto é **200×200 px**.

A regra está implementada em `internal/ui/shell.py` (função `create`):
ao abrir uma janela, o `set_size_request` é definido com o tamanho
salvo, então a janela não encolhe abaixo do que o usuário deixou.

### Vine (máquina principal)

| Pane | Tamanho mínimo (L×A) |
|------|----------------------|
| `contacts` | 253×200 |
| `chat:fd00:57ac::2` | 466×479 |
| `chat:grupo:geral` | 920×640 |
| `chat:fd7a:115c:a1e0::b436:3306` | 920×640 |

### UnoServer (máquina secundária)

| Pane | Tamanho mínimo (L×A) |
|------|----------------------|
| `contacts` | 920×640 |
| `chat:fd00:57ac::103` | 490×485 |
| `chat:fd00:57ac::106` | 493×640 |

## Comportamento

- Cada máquina armazena sua própria geometria em `shell.geom.json`.
- O tamanho mínimo é por pane (contatos + um chat por conversa).
- Fechar uma janela não remove sua geometria salva; ao reabrir, ela
  restaura onde e com o tamanho que estava.
- Se não houver registro salvo, o fallback é **200×200 px**.
- Janelas de toast (avisos) mantêm tamanho fixo de 328×118 px.
