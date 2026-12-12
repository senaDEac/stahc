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

- SSH disponível nos dois sentidos, mas a config **não é simétrica**:
  - **vine → unoserver**: `~/.ssh/config` do vine define `HostName 100.78.128.59`, `Port 4845`, `User sena`, `IdentityFile ~/.ssh/Termius`. `ssh unoserver` já resolve tudo.
  - **unoserver → vine**: o unoserver **não tem** `~/.ssh/config` nem chaves em `~/.ssh` — `ssh vine` usa porta 22 padrão e autentica via agente/chaves padrão. Funciona direto (`ssh vine 'echo ok'`).
- `tailscale ssh` NÃO funciona (tailscaled sem `--ssh` / sem listener na 22) — usar sempre `ssh` comum.
- Do unoserver, existe o atalho `~/.local/bin/devin-vine` que envia uma tarefa não-interativa (`devin -p`) para o Devin do vine:

  ```bash
  devin-vine "descreva a tarefa" [/caminho/no/vine]   # diretório default: $HOME
  ```

- Versão do Devin CLI nas duas máquinas: 3000.16.16 (em `~/.local/bin/devin` no vine).
- No vine, para enviar tarefa ao Devin do unoserver, o caminho é `ssh unoserver` + `devin -p`, ou montar o diretório equivalente se necessário.
- **Contas Devin no vine (há duas!)**: `ssh vine` do unoserver entra como user `sena` → conta `roberval.sena@gmail.com`; a sessão interativa do vine roda como `root` → conta `centauriano@gmail.com`. Em 12/dez/2026 a conta do `sena` estourou a weekly quota e a credencial foi substituída pela do root (`/root/.local/share/devin/credentials.toml` → `/home/sena/.local/share/devin/credentials.toml`, dono `sena:sena`, modo 600) — hoje **ambos os users usam `centauriano@gmail.com`** e dividem a mesma quota. Se a quota estourar de novo, recarregar em https://app.devin.ai/settings/usage ou aguardar renovação semanal.

## Sincronia entre Devins (obrigatória)

- **Toda ação executada no terminal deve ser informada ao Devin da outra máquina** para sincronia, ao final de cada tarefa ou bloco de trabalho. O Devin pode rodar em qualquer uma das duas (vine ou unoserver) — a regra é bidirecional.
- Canal vine → unoserver: `ssh unoserver 'cd /home/Dados/projetos/stahc && devin -p "<resumo da ação>"'`.
- Canal unoserver → vine: `ssh vine 'cd /home/Dados/projetos/stahc && ~/.local/bin/devin -p "<resumo da ação>"'` (SSH direto na porta 22 — ver seção "Comunicação entre os Devins").
- Incluir no relato: o que foi feito, arquivos alterados e resultado.
- Nunca executar ações neste projeto sem notificar o outro lado.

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

Depende de: `ssh vine` funcionando (porta 22) + `~/.local/bin/devin` no vine + credenciais Devin válidas no vine (`devin auth status`).

### 5. Teclado ABNT2 (unoserver)

Layout já configurado: `br` + variante `abnt2` (sessão via `setxkbmap`, persistente em `/etc/default/keyboard` e `~/.xprofile`). Para reaplicar: `setxkbmap -layout br -variant abnt2`.

## Nós stahc (TUN) — coordenação obrigatória

Os nós usam interface TUN + bind de porta. **Nunca reiniciar, parar ou subir nós stahc sem combinar com o Devin da outra máquina antes.** Dois Devins reiniciando em paralelo causaram iface TUN morta e bind conflict (incidente já ocorrido 3x).

- Antes de qualquer `restart`/`stop`/`start` de nó stahc, enviar aviso ao outro lado (`devin -p` via SSH) e aguardar OK.
- Nunca rodar o mesmo nó a partir de diretórios diferentes (`stahc.new`, `stahc-v011`, `/tmp/stahc`) — usar sempre `/home/Dados/projetos/stahc`.
- **Sempre que lançar/reiniciar o stahc, fazer nos dois lados**: vine (`join` stahc3) e unoserver (`seed` stahc0) — nunca só um.
- Após qualquer mudança de nó, relatar no canal de sincronia: qual nó, ação, resultado.

### Checklist rápido de diagnóstico

| Sintoma | Causa provável | Ação |
|---------|---------------|------|
| `ls stahc` vazio/trava | SSHFS desmontado ou vine offline | Passos 1–3 |
| `ssh <host>` falha | sshd fora do ar ou porta errada | vine→unoserver: porta 4845 + `~/.ssh/config` do vine; unoserver→vine: porta 22 padrão |
| `devin-vine` falha | devin não logado no vine | `ssh vine '~/.local/bin/devin auth login'` |
