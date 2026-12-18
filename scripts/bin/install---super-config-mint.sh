#!/usr/bin/env bash
# super-config-mint.sh — configurações do sistema Linux Mint
#
# Tarefas:
#   1. Remove a exigência de senha no sudo para o usuário atual
#   2. Define o hostname da máquina como "UnoServer"
#   3. Configura as montagens de discos de dados e bind mounts
#      (replicando o /etc/fstab atual; UUIDs são resolvidos por LABEL,
#      então funciona em reinstalações desde que as partições sejam
#      formatadas com os mesmos nomes)
#   4. Instala/configura OpenSSH na porta 4845, acesso somente por chave
#   5. Configura autologin do LightDM para o usuário atual
#   6. Instala/configura Tailscale (exit node + subnet router da LAN)
#   7. Monta remotos rclone (gdrive e BlackBlaze) via systemd
#   8. Firewall (ufw): bloqueia todo acesso que não seja via Tailscale
#   9. Stack LAMP: Apache + MariaDB + PHP 8.3
#  10. Cloudflare Tunnel (cloudflared) + DNS 1.1.1.2/1.0.0.2
#
# Uso: execute como root (sudo ./super-config-mint.sh) ou deixe o
# próprio script chamar o sudo/pkexec quando necessário.

set -euo pipefail

NOME_MAQUINA="UnoServer"
USUARIO="$(id -un)"
SUDOERS_FILE="/etc/sudoers.d/90-${USUARIO}-nopasswd"

# Executa um comando como root: usa sudo se já formos root ou se sudo
# funcionar sem senha; caso contrário, tenta pkexec (diálogo gráfico).
como_root() {
    if [[ "$(id -u)" -eq 0 ]]; then
        "$@"
    elif sudo -n true 2>/dev/null; then
        sudo "$@"
    else
        pkexec "$@"
    fi
}

echo "==> [1/10] Configurando sudo sem senha para '${USUARIO}'..."
TMP_SUDOERS="$(mktemp)"
trap 'rm -f "$TMP_SUDOERS"' EXIT
printf '%s ALL=(ALL:ALL) NOPASSWD: ALL\n' "$USUARIO" > "$TMP_SUDOERS"
como_root install -m 0440 -o root -g root "$TMP_SUDOERS" "$SUDOERS_FILE"
como_root visudo -cf "$SUDOERS_FILE" >/dev/null
rm -f "$TMP_SUDOERS"
echo "    OK: ${SUDOERS_FILE}"

echo "==> [2/10] Definindo hostname como '${NOME_MAQUINA}'..."
como_root hostnamectl set-hostname "$NOME_MAQUINA"
if grep -qE '^127\.0\.1\.1\s' /etc/hosts; then
    como_root sed -i "s/^127\.0\.1\.1\s.*/127.0.1.1\t${NOME_MAQUINA}/" /etc/hosts
else
    echo "127.0.1.1	${NOME_MAQUINA}" | como_root tee -a /etc/hosts >/dev/null
fi
echo "    OK: hostname=$(hostname)"

# ---------------------------------------------------------------------------
# 3. Montagens de discos de dados
#
# Partições reconhecidas pela LABEL (o UUID é resolvido em tempo de execução,
# pois muda a cada formatação/reinstalação).
# Formato: "LABEL|PONTO_DE_MONTAGEM"
# ---------------------------------------------------------------------------
DISCOS_DADOS=(
    "500-programas|/mnt/500-programas"
    "500-usuarios|/mnt/500-usuarios"
    "480-assets|/mnt/480-assets"
    "320-unreal|/mnt/320-unreal"
    # "250-dados|/home"   # /home já é criado pelo instalador; descomente se quiser gerenciar aqui
)

# Bind mounts: subpastas dos discos acima expostas em /mnt/usuarios/
# Formato: "ORIGEM|DESTINO"
BINDS=(
    "/mnt/500-usuarios/00_Livros|/mnt/usuarios/00_Livros"
    "/mnt/500-usuarios/00_Transporte|/mnt/usuarios/00_Transporte"
    "/mnt/500-usuarios/01_Camila|/mnt/usuarios/01_Camila"
    "/mnt/500-usuarios/01_Sena|/mnt/usuarios/01_Sena"
    "/mnt/500-usuarios/Music|/mnt/usuarios/Music"
    "/mnt/500-usuarios/Projetos|/mnt/usuarios/Projetos"
    "/mnt/480-assets/Assets|/mnt/usuarios/Assets"
    "/mnt/480-assets/Dados|/mnt/usuarios/Dados"
    "/mnt/480-assets/Fotos|/mnt/usuarios/Fotos"
    "/mnt/480-assets/Lives|/mnt/usuarios/Lives"
)

echo "==> [3/10] Configurando montagens de dados..."

# Resolve UUID a partir da label do volume (via lsblk, funciona sem root)
uuid_por_label() {
    lsblk -rno LABEL,UUID | awk -v lbl="$1" '$1 == lbl { print $2; exit }'
}

# Acrescenta uma linha ao /etc/fstab somente se o destino ainda não existir
fstab_add() {
    local linha="$1"
    local destino
    destino="$(echo "$linha" | awk '{print $2}')"
    if ! como_root grep -qE "[[:space:]]${destino}([[:space:]]|$)" /etc/fstab; then
        echo "$linha" | como_root tee -a /etc/fstab >/dev/null
        echo "    fstab + ${destino}"
    fi
}

# Backup único do fstab antes de qualquer alteração
como_root cp /etc/fstab /etc/fstab.super-config.bak

# 3a. Discos de dados: UUID resolvido por label, tipo/opts iguais ao fstab atual
for item in "${DISCOS_DADOS[@]}"; do
    IFS='|' read -r label mp <<< "$item"
    uuid="$(uuid_por_label "$label")"
    if [[ -z "$uuid" ]]; then
        echo "    AVISO: volume '${label}' não encontrado — entrada de ${mp} ignorada"
        continue
    fi
    como_root mkdir -p "$mp"
    fstab_add "UUID=${uuid}    ${mp}    auto    auto              0  0"
done

# 3b. Bind mounts
for item in "${BINDS[@]}"; do
    IFS='|' read -r origem destino <<< "$item"
    como_root mkdir -p "$origem" "$destino"
    fstab_add "${origem}    ${destino}    auto    bind              0  0"
done

# 3c. Monta tudo que estiver pendente (fontes antes dos binds, pela ordem do fstab)
como_root mount -a

# 3d. White (PC Windows) via Tailscale + CIFS/SMB
# Share "Dados" (drive D:), acesso por credenciais em ~/.credentials.
# x-systemd.automount: só monta ao acessar e desmonta após idle —
# não trava o boot se o white estiver desligado.
WHITE_HOST="100.67.9.119"
WHITE_SHARE="Dados"
WHITE_MOUNT="/mnt/white"
WHITE_CRED="${HOME}/.credentials"

# Credenciais do white (PC Windows) — usuário sena, senha 484501.
# ATENÇÃO: senha em texto plano, assim como a auth key do Tailscale.
if [[ ! -f "$WHITE_CRED" ]]; then
    printf 'username=sena\npassword=484501\ndomain=WORKGROUP\n' > "$WHITE_CRED"
    chmod 600 "$WHITE_CRED"
    echo "    ${WHITE_CRED} criado"
fi

if ! findmnt -rn "$WHITE_MOUNT" >/dev/null 2>&1; then
    como_root mkdir -p "$WHITE_MOUNT"
    como_root chown "${USUARIO}:${USUARIO}" "$WHITE_MOUNT" 2>/dev/null || true
fi
fstab_add "//${WHITE_HOST}/${WHITE_SHARE}    ${WHITE_MOUNT}    cifs    credentials=${WHITE_CRED},vers=3.0,uid=$(id -u),gid=$(id -g),iocharset=utf8,nofail,noauto,x-systemd.automount,x-systemd.idle-timeout=10min,x-systemd.device-timeout=5    0  0"
como_root systemctl daemon-reload
como_root systemctl start "$(systemd-escape -p --suffix=automount "$WHITE_MOUNT" 2>/dev/null || echo "mnt-white.automount")" 2>/dev/null || true

echo "    OK: $(findmnt -rn -t ext4,xfs,btrfs,vfat,ntfs,exfat,cifs,fuse.rclone | wc -l) sistemas de arquivos montados"

# ---------------------------------------------------------------------------
# 4. OpenSSH — porta 4845, acesso somente por chave
# ---------------------------------------------------------------------------
echo "==> [4/10] Configurando OpenSSH (porta 4845, somente chave)..."

SSH_CONF_DIR="/etc/ssh/sshd_config.d"
SSH_CONF="${SSH_CONF_DIR}/60-unoserver.conf"

# Instala o servidor se ainda não estiver instalado
if ! dpkg -s openssh-server >/dev/null 2>&1; then
    como_root apt-get update -qq
    como_root apt-get install -y openssh-server
fi

# Garante o diretório de privilege separation exigido pelo sshd -t
como_root mkdir -p /run/sshd
como_root chmod 0755 /run/sshd

# Drop-in de configuração (o Include no sshd_config faz ele prevalecer)
como_root mkdir -p "$SSH_CONF_DIR"
como_root tee "$SSH_CONF" > /dev/null <<'EOF'
# UnoServer — SSH somente por chave, porta customizada
Port 4845
PasswordAuthentication no
KbdInteractiveAuthentication no
PermitRootLogin prohibit-password
EOF

como_root sshd -t
como_root systemctl daemon-reload
como_root systemctl enable ssh
# Em sistemas com socket activation (Ubuntu 24.04+), o ssh.socket pode
# ficar escutando na porta 22 — reinicia para sincronizar com a config
como_root systemctl try-restart ssh.socket 2>/dev/null || true
como_root systemctl restart ssh

PORTA_SSH="$(sudo -n sshd -T 2>/dev/null | awk '/^port /{print $2}' || true)"
echo "    OK: sshd ativo, port=${PORTA_SSH:-4845}, passwordauthentication=no"

# ---------------------------------------------------------------------------
# 5. LightDM — autologin do usuário atual no login gráfico
# ---------------------------------------------------------------------------
echo "==> [5/10] Configurando autologin do LightDM para '${USUARIO}'..."

LIGHTDM_CONF="/etc/lightdm/lightdm.conf"
TMP_LIGHTDM="$(mktemp)"
TMP_MISSING="$(mktemp)"
trap 'rm -f "$TMP_LIGHTDM" "$TMP_MISSING"' EXIT

# Chaves desejadas na seção [Seat:*]
WANT_USER="autologin-user=${USUARIO}"
WANT_TIMEOUT="autologin-user-timeout=0"
WANT_GUEST="autologin-guest=false"

# Detecta quais chaves já existem dentro de [Seat:*]
seat_keys="$(como_root awk '
    /^\[Seat:\*\]/ { seat=1; next }
    /^\[/ { seat=0 }
    seat && /^[a-zA-Z]/ { split($0, a, "="); print a[1] }
' "$LIGHTDM_CONF")"

has_key() { grep -qx "$1" <<< "$seat_keys"; }

MISSING=""
has_key autologin-user         || MISSING+="${WANT_USER}"$'\n'
has_key autologin-user-timeout || MISSING+="${WANT_TIMEOUT}"$'\n'
has_key autologin-guest        || MISSING+="${WANT_GUEST}"$'\n'

# Reescreve o arquivo:
#  - substitui valores existentes das 3 chaves dentro de [Seat:*]
#  - injeta as chaves faltantes logo após o cabeçalho [Seat:*]
#  - se a seção não existir, anexa o bloco completo no final
printf '%s' "$MISSING" > "$TMP_MISSING"

como_root awk -v user="$USUARIO" -v missing_file="$TMP_MISSING" '
    BEGIN {
        while ((getline line < missing_file) > 0) missing = missing line "\n"
        close(missing_file)
    }
    /^\[Seat:\*\]/ {
        print
        printf "%s", missing
        missing=""
        seat=1
        next
    }
    /^\[/ { seat=0 }
    seat && /^autologin-user=/          { print "autologin-user=" user; next }
    seat && /^autologin-user-timeout=/  { print "autologin-user-timeout=0"; next }
    seat && /^autologin-guest=/         { print "autologin-guest=false"; next }
    { print }
    END {
        if (seat == "" && missing != "") {
            # nunca entrou em [Seat:*] — anexa seção completa
            print ""
            print "[Seat:*]"
            printf "%s", missing
        }
    }
' "$LIGHTDM_CONF" > "$TMP_LIGHTDM"

como_root install -m 0644 -o root -g root "$TMP_LIGHTDM" "$LIGHTDM_CONF"
rm -f "$TMP_LIGHTDM" "$TMP_MISSING"

# NOTA: não reiniciamos o lightdm — isso derrubaria a sessão gráfica atual.
# A configuração passa a valer no próximo boot/login.

echo "    OK: $(grep '^autologin-user=' "$LIGHTDM_CONF" | head -1)"

# ---------------------------------------------------------------------------
# 6. Tailscale — VPN mesh, exit node e subnet router
# ---------------------------------------------------------------------------
echo "==> [6/10] Configurando Tailscale..."

# >>> Configuração >>>
TAILSCALE_HOSTNAME="UnoServer"
TAILSCALE_AUTHKEY="tskey-auth-kwfwYXyLUJ11CNTRL-AFYWNpBSc2GegBxxhLQv1GWhwWFYTLdp2"   # auth key reusable do tailnet
                       # Se vazio e a máquina ainda não estiver no tailnet,
                       # o script exibe a URL de login para autenticação
                       # interativa no navegador.
# <<< Configuração <<<

# Detecta a rede local (LAN) para o subnet router — CIDR da interface
# que possui a rota default
IF_LAN="$(ip -4 route show default | awk '{for(i=1;i<=NF;i++) if($i=="dev") print $(i+1)}' | head -1)"
LAN_CIDR="$(ip -4 addr show dev "$IF_LAN" 2>/dev/null | awk '/inet /{print $2}' | head -1)"
if [[ -z "$LAN_CIDR" ]]; then
    echo "    AVISO: não foi possível detectar a LAN — subnet router desativado"
    TS_ROUTES=()
else
    echo "    LAN detectada: ${LAN_CIDR} (iface ${IF_LAN})"
    TS_ROUTES=(--advertise-routes="$LAN_CIDR" --advertise-exit-node)
fi

# Instala o Tailscale (script oficial) se o binário não existir
if ! command -v tailscale >/dev/null 2>&1; then
    curl -fsSL https://tailscale.com/install.sh -o /tmp/tailscale-install.sh
    como_root sh /tmp/tailscale-install.sh
    rm -f /tmp/tailscale-install.sh
fi

# IP forwarding — obrigatório para exit node / subnet router
SYSCTL_TS="/etc/sysctl.d/99-tailscale.conf"
if ! como_root grep -q 'net.ipv4.ip_forward = 1' "$SYSCTL_TS" 2>/dev/null; then
    printf 'net.ipv4.ip_forward = 1\nnet.ipv6.conf.all.forwarding = 1\n' \
        | como_root tee "$SYSCTL_TS" >/dev/null
    como_root sysctl --system >/dev/null 2>&1 || true
fi

# Conecta ao tailnet somente se ainda não estiver logado
if sudo -n tailscale status 2>/dev/null | grep -q 'Logged out\|NeedsLogin'; then
    TS_ARGS=(up --hostname="$TAILSCALE_HOSTNAME" "${TS_ROUTES[@]}")
    if [[ -n "$TAILSCALE_AUTHKEY" ]]; then
        como_root tailscale "${TS_ARGS[@]}" --auth-key="$TAILSCALE_AUTHKEY"
    else
        echo "    Sem auth key — execute manualmente para ver a URL de login:"
        echo "      sudo tailscale ${TS_ARGS[*]}"
        como_root tailscale "${TS_ARGS[@]}" || true
    fi
else
    # Já conectado: garante hostname e rotas anunciadas
    como_root tailscale set --hostname="$TAILSCALE_HOSTNAME" "${TS_ROUTES[@]}" 2>/dev/null || true
fi

TS_IP="$(sudo -n tailscale ip -4 2>/dev/null || true)"
echo "    OK: tailscale ativo — IP ${TS_IP:-?} hostname=${TAILSCALE_HOSTNAME}"
echo "    Lembrete: aprove as rotas/exit node em https://login.tailscale.com/admin/machines"

# Hosts conhecidos da tailnet em /etc/hosts (acesso direto por nome)
TAILNET_HOSTS=(
    "100.67.9.119	white"
    "100.104.176.46	mi11i"
    "100.100.51.5	vine vice"
    "100.65.162.3	galaxy"
)
if ! grep -q 'Maquinas da tailnet' /etc/hosts; then
    {
        echo ""
        echo "# Maquinas da tailnet (Tailscale)"
        printf '%s\n' "${TAILNET_HOSTS[@]}"
    } | como_root tee -a /etc/hosts > /dev/null
    echo "    OK: hosts da tailnet registrados em /etc/hosts"
fi

# ---------------------------------------------------------------------------
# 7. rclone — mounts de gdrive: e BlackBlaze: via systemd
#    A config é lida de Automata/keys/rclone.conf (disco 480-assets,
#    já montado no passo 3). Se não existir, a etapa é pulada.
# ---------------------------------------------------------------------------
echo "==> [7/10] Configurando mounts rclone (gdrive, BlackBlaze)..."

RCLONE_CONF_SRC="/mnt/usuarios/Dados/projetos/scripts/Automata/keys/rclone.conf"
RCLONE_CONF_DST="${HOME}/.config/rclone/rclone.conf"

if [[ ! -f "$RCLONE_CONF_SRC" ]]; then
    echo "    AVISO: ${RCLONE_CONF_SRC} não encontrado — etapa pulada"
elif ! command -v rclone >/dev/null 2>&1; then
    echo "    Instalando rclone..."
    curl -fsSL https://rclone.org/install.sh -o /tmp/rclone-install.sh
    como_root sh /tmp/rclone-install.sh
    rm -f /tmp/rclone-install.sh
fi

if command -v rclone >/dev/null 2>&1 && [[ -f "$RCLONE_CONF_SRC" ]]; then
    mkdir -p "$(dirname "$RCLONE_CONF_DST")"
    install -m 600 "$RCLONE_CONF_SRC" "$RCLONE_CONF_DST"

    como_root apt-get install -y fuse3 >/dev/null 2>&1 || true

    RCLONE_BIN="$(command -v rclone)"
    for remoto in gdrive BlackBlaze; do
        mp="/mnt/${remoto,,}"
        unit="rclone-${remoto,,}"
        # Se já é um mountpoint FUSE, root não consegue nem statar o
        # diretório — só cria/chown quando não estiver montado
        if ! findmnt -rn "$mp" >/dev/null 2>&1; then
            como_root mkdir -p "$mp"
            como_root chown "${USUARIO}:${USUARIO}" "$mp" 2>/dev/null || true
        fi
        como_root tee "/etc/systemd/system/${unit}.service" > /dev/null <<EOF
[Unit]
Description=rclone mount ${remoto}:
After=network-online.target
Wants=network-online.target

[Service]
Type=notify
User=${USUARIO}
Group=${USUARIO}
ExecStart=${RCLONE_BIN} mount ${remoto}: ${mp} \\
    --vfs-cache-mode full \\
    --dir-cache-time 5m \\
    --poll-interval 15s \\
    --umask 022
Restart=always
RestartSec=10

[Install]
WantedBy=multi-user.target
EOF
        como_root systemctl daemon-reload
        como_root systemctl enable --now "$unit" >/dev/null 2>&1 || true
    done

    sleep 3
    for remoto in gdrive blackblaze; do
        if findmnt -rn "/mnt/${remoto}" >/dev/null 2>&1; then
            echo "    OK: /mnt/${remoto} montado"
        else
            echo "    AVISO: /mnt/${remoto} não montou — ver journalctl -u rclone-${remoto}"
        fi
    done
fi

echo ""
echo "==> [8/10] Configurando firewall — somente Tailscale..."

# ufw: nega toda entrada que não venha de tailscale0.
# Conexões locais (console, loopback) não são afetadas.
# Depende do passo 6 (tailscale0 precisa existir como interface lógica;
# a regra por interface funciona mesmo antes dela subir).
if ! command -v ufw >/dev/null 2>&1; then
    como_root apt-get install -y ufw
fi

como_root ufw default deny incoming
como_root ufw default allow outgoing
como_root ufw default deny routed
como_root ufw allow in on tailscale0 comment 'Tailscale VPN'
# Forwarding tailscale0 <-> LAN: necessário para exit node e subnet router
IF_LAN_FW="$(ip -4 route show default | awk '{for(i=1;i<=NF;i++) if($i=="dev") print $(i+1)}' | head -1)"
if [[ -n "$IF_LAN_FW" && "$IF_LAN_FW" != "tailscale0" ]]; then
    como_root ufw route allow in on tailscale0 out on "$IF_LAN_FW" comment 'Tailscale exit node/subnet'
    como_root ufw route allow in on "$IF_LAN_FW" out on tailscale0 comment 'Tailscale retorno'
fi
como_root ufw --force enable

if sudo -n ufw status | grep -qiE 'status: active|estado: ativo'; then
    echo "    OK: ufw ativo — entrada permitida apenas em tailscale0"
else
    echo "    AVISO: ufw pode não ter ativado — verifique manualmente"
fi

# ---------------------------------------------------------------------------
# 9. LAMP — Apache + MariaDB + PHP
#    Senha root do MariaDB: 484501 (mesma convenção das demais configs)
# ---------------------------------------------------------------------------
echo ""
echo "==> [9/10] Instalando stack LAMP..."

LAMP_SENHA="484501"

como_root apt-get install -y \
    apache2 mariadb-server \
    php libapache2-mod-php php-cli php-mysql \
    php-curl php-xml php-gd php-mbstring php-zip php-intl php-bcmath php-imagick

# Garante senha do root do MariaDB (idempotente — apenas redefine a mesma senha).
# Em instalação nova o root usa unix_socket (sudo mariadb); depois de definir
# senha, unix_socket deixa de valer — por isso tenta socket e cai para -p.
como_root mariadb -e "ALTER USER 'root'@'localhost' IDENTIFIED VIA mysql_native_password USING PASSWORD('${LAMP_SENHA}'); FLUSH PRIVILEGES;" 2>/dev/null \
    || mariadb -u root -p"${LAMP_SENHA}" -e "ALTER USER 'root'@'localhost' IDENTIFIED VIA mysql_native_password USING PASSWORD('${LAMP_SENHA}'); FLUSH PRIVILEGES;" 2>/dev/null \
    && echo "    OK: mariadb root@localhost senha configurada" \
    || echo "    AVISO: não foi possível definir a senha do mariadb"

como_root systemctl enable --now apache2 mariadb 2>/dev/null || true
sleep 1
APACHE_OK="$(curl -s -o /dev/null -w '%{http_code}' http://localhost/ 2>/dev/null || echo 000)"
MYSQL_OK="$(mariadb -u root -p"${LAMP_SENHA}" -e 'SELECT 1' >/dev/null 2>&1 && echo sim || echo não)"
echo "    Apache: http://localhost -> HTTP ${APACHE_OK} | MariaDB auth: ${MYSQL_OK}"

# Ajuste fino: config e DocumentRoot do Apache vivem no disco de dados.
# Os diretórios originais são preservados como *.ori.
APACHE2_DATA="/mnt/usuarios/Dados/projetos/server/etc/apache2"
WWW_DATA="/mnt/usuarios/Dados/projetos/var/www/html"

if [[ -d "$APACHE2_DATA" && ! -L /etc/apache2 ]]; then
    como_root mv /etc/apache2 /etc/apache2.ori
    como_root ln -s "$APACHE2_DATA" /etc/apache2
    echo "    OK: /etc/apache2 -> ${APACHE2_DATA} (original em /etc/apache2.ori)"
fi
if [[ -d "$WWW_DATA" && ! -L /var/www/html ]]; then
    como_root mv /var/www/html /var/www/html.ori
    como_root ln -s "$WWW_DATA" /var/www/html
    echo "    OK: /var/www/html -> ${WWW_DATA} (original em /var/www/html.ori)"
fi
como_root apache2ctl configtest >/dev/null 2>&1 \
    && como_root systemctl restart apache2 \
    && echo "    OK: apache2 reiniciado com config do disco de dados" \
    || echo "    AVISO: apache2ctl configtest falhou — verifique /etc/apache2"

# ---------------------------------------------------------------------------
# 10. Cloudflare Tunnel + DNS fixo
# ---------------------------------------------------------------------------
echo ""
echo "==> [10/10] Instalando cloudflared e configurando DNS..."

CLOUDFLARED_TOKEN="eyJhIjoiODA3NzFkOWU4YzI5YjcxZjRlMGIwNWEwODU4YzdkZDYiLCJ0IjoiM2IzNjE3MGUtM2NiNC00NDU2LWI1YzItNWUyYTEzNTE5NTEwIiwicyI6Ik1Ua3lZV0UxWTJNdE1qbGlZUzAwWVRreUxUa3hNakF0T0RrME5EYzNPREpoTkRRNCJ9"
DNS_PRIMARIO="1.1.1.2"
DNS_SECUNDARIO="1.0.0.2"

# cloudflared via .deb oficial
if ! command -v cloudflared >/dev/null 2>&1; then
    curl -fsSL https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-linux-amd64.deb -o /tmp/cloudflared.deb
    como_root dpkg -i /tmp/cloudflared.deb || como_root apt-get install -fy
    rm -f /tmp/cloudflared.deb
fi

# Serviço systemd com o token do túnel (idempotente: só instala se não houver unit)
if [[ ! -f /etc/systemd/system/cloudflared.service ]]; then
    como_root cloudflared service install "$CLOUDFLARED_TOKEN"
fi
como_root systemctl enable --now cloudflared 2>/dev/null || true
sleep 2
if systemctl is-active --quiet cloudflared; then
    echo "    OK: cloudflared ativo (túnel registrado)"
else
    echo "    AVISO: cloudflared não subiu — journalctl -u cloudflared"
fi

# DNS fixo na conexão Ethernet ativa (ignora DNS entregue por DHCP)
CONN_UUID="$(nmcli -t -f UUID,TYPE connection show --active | awk -F: '$2=="802-3-ethernet"{print $1}' | head -1)"
if [[ -n "$CONN_UUID" ]]; then
    como_root nmcli connection modify "$CONN_UUID" \
        ipv4.dns "${DNS_PRIMARIO} ${DNS_SECUNDARIO}" \
        ipv4.ignore-auto-dns yes
    como_root nmcli connection up "$CONN_UUID" >/dev/null 2>&1 || true
    echo "    OK: DNS ${DNS_PRIMARIO} (primário) / ${DNS_SECUNDARIO} (secundário)"
else
    echo "    AVISO: conexão ethernet ativa não encontrada — DNS não configurado"
fi

echo ""
echo "Concluído. As dez configurações foram aplicadas."
