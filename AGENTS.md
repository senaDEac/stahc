# Ambiente de desenvolvimento — duas máquinas

Este projeto é trabalhado alternadamente em duas máquinas conectadas via **Tailscale**:

| Máquina | Host Tailscale | Função |
|---------|---------------|--------|
| **Vine** | `vine` (100.100.51.5) | Máquina principal (~90% do tempo). Devin CLI roda aqui com cwd neste diretório. |
| **UnoServer** | `unoserver` (100.78.128.59) | Máquina secundária. |

## Compartilhamento de arquivos

`/home/Dados/projetos/stahc` é **o mesmo diretório** nas duas máquinas:

- No **vine**: diretório local real.
- No **unoserver**: montado via SSHFS (`sshfs vine:/home/Dados/projetos/stahc`) sobre a tailnet, com automount no boot (fstab).

Edições feitas em qualquer lado aparecem instantaneamente no outro. **Não edite o mesmo arquivo nos dois lados ao mesmo tempo.**

## Comunicação entre os Devins

- SSH disponível nos dois sentidos: `tailscale ssh <host>` ou `ssh <host>` (Tailscale SSH já autenticado).
- Do unoserver, existe o atalho `~/.local/bin/devin-vine` que envia uma tarefa não-interativa (`devin -p`) para o Devin do vine:

  ```bash
  devin-vine "descreva a tarefa" [/caminho/no/vine]   # diretório default: $HOME
  ```

- Versão do Devin CLI nas duas máquinas: 3000.16.16 (em `~/.local/bin/devin` no vine).
- No vine, para enviar tarefa ao Devin do unoserver, o caminho inverso é `tailscale ssh unoserver` + `devin -p`, ou montar o diretório equivalente se necessário.

## Sincronia entre Devins (obrigatória)

- **Toda ação executada no terminal deve ser informada ao Devin da outra máquina** para sincronia, ao final de cada tarefa ou bloco de trabalho. O Devin pode rodar em qualquer uma das duas (vine ou unoserver) — a regra é bidirecional.
- Canal vine → unoserver: `ssh unoserver 'cd /home/Dados/projetos/stahc && devin -p "<resumo da ação>"'`.
- Canal unoserver → vine: `tailscale ssh vine 'cd /home/Dados/projetos/stahc && ~/.local/bin/devin -p "<resumo da ação>"'` (SSH direto porta 22 pode estar fechado; `~/.ssh/config` do vine usa porta 4845).
- Incluir no relato: o que foi feito, arquivos alterados e resultado.
- Nunca executar ações neste projeto sem notificar o outro lado.

## Postura de consultoria

Durante o trabalho, o Devin do vine deve, quando relevante:

- Explicar o que está sendo feito e por quê.
- Alertar sobre riscos, práticas de mercado e de TI (segurança, boas práticas, padrões da indústria).
- Dar dicas e observações proativas sobre o código, ambiente e arquitetura.

## Versionamento

GitHub é a fonte de verdade para histórico/backup. Commitar e dar push antes de trocar de máquina é recomendado, embora o filesystem compartilhado já evite divergência.

## Re-estabelecer a conexão (runbook)

Se a pasta aparecer vazia/travada no unoserver ou o SSH falhar, seguir nesta ordem:

### 1. Verificar a tailnet

```bash
# em qualquer uma das máquinas
tailscale status          # vine e unoserver devem aparecer online
ping vine                 # ou: tailscale ping vine
```

Se a máquina estiver offline, ligar/iniciar a tailnet: `sudo tailscale up`.

### 2. Verificar o Tailscale SSH

```bash
tailscale ssh vine 'echo ok'    # unoserver -> vine
# no vine:
tailscale ssh unoserver 'echo ok'
```

Se pedir autenticação, abrir a URL `https://login.tailscale.com/a/...` exibida no terminal e autorizar no navegador. Se falhar com "connection refused", a máquina remota precisa de: `sudo tailscale set --ssh`.

### 3. Montar o diretório (unoserver)

```bash
# montar manualmente
sshfs vine:/home/Dados/projetos/stahc /home/Dados/projetos/stahc \
  -o reconnect,ServerAliveInterval=15,ServerAliveCountMax=3

# verificar
ls /home/Dados/projetos/stahc    # deve mostrar 00-doc, 00-install, 00-scripts, msn-, AGENTS.md

# desmontar
fusermount3 -u /home/Dados/projetos/stahc
```

O mount também é automático no boot via `/etc/fstab` (linha `fuse.sshfs ... x-systemd.automount`) — só é acionado ao acessar a pasta.

### 4. Verificar o atalho devin-vine (unoserver)

```bash
devin-vine "diga ok" /home/Dados/projetos/stahc
```

Depende de: `tailscale ssh vine` funcionando + `~/.local/bin/devin` no vine + credenciais Devin válidas no vine (`devin auth status`).

### 5. Teclado ABNT2 (unoserver)

Layout já configurado: `br` + variante `abnt2` (sessão via `setxkbmap`, persistente em `/etc/default/keyboard` e `~/.xprofile`). Para reaplicar: `setxkbmap -layout br -variant abnt2`.

### Checklist rápido de diagnóstico

| Sintoma | Causa provável | Ação |
|---------|---------------|------|
| `ls stahc` vazio/trava | SSHFS desmontado ou vine offline | Passos 1–3 |
| `tailscale ssh` recusa | `--ssh` desligado no remoto | `sudo tailscale set --ssh` no remoto |
| `devin-vine` falha | devin não logado no vine | `tailscale ssh vine '~/.local/bin/devin auth login'` |
