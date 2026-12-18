#!/bin/bash
# Monitora o UnoServer na rede Tailscale a cada 30s.
# Se nao responder: desmonta /mnt/programas, /mnt/usuarios, /mnt/mnt e /mnt/white.
# Se responder: monta novamente as pastas que estiverem desmontadas.
# Monitora tambem o celular mi-11i (/mnt/mi11i) e a internet (gdrive/BlackBlaze via rclone).
# Uso: is-unoserver-alive.sh   (roda em loop; Ctrl+C para parar)

# Reexecuta como root se nao for root (necessario para systemctl mount/umount)
if [ "$(id -u)" -ne 0 ]; then
    exec sudo -n env DISPLAY="$DISPLAY" XAUTHORITY="$XAUTHORITY" "$0" "$@" || \
        exec sudo env DISPLAY="$DISPLAY" XAUTHORITY="$XAUTHORITY" "$0" "$@"
fi

LOG_DIR="/mnt/Dados/projetos/scripts/00-log/is-unoserver-alive"
LOG_FILE="$LOG_DIR/$(date '+%Y%m%d').txt"
mkdir -p "$LOG_DIR" 2>/dev/null

# IPs Tailscale (ver `tailscale status`)
SERVER_UNOSERVER="100.78.128.59"   # unoserver (sshfs: programas, usuarios)
SERVER_WHITE="100.67.9.119"       # white (cifs: /mnt/white)
SERVER_MI11I="100.104.176.46"    # mi-11i (sshfs: /mnt/mi11i)
SERVER_INET="1.1.1.1"            # teste de internet (gdrive/BlackBlaze)
INTERVALO=30
TIMEOUT=5

log() {
    echo "$(date '+%Y-%m-%d %H:%M:%S') $1" >> "$LOG_FILE"
    echo "$1"
}

ping_ok() {
    ping -c 1 -W "$TIMEOUT" "$1" >/dev/null 2>&1
}

# Testa se a porta TCP do servico esta aceitando conexao
tcp_ok() {
    timeout 3 bash -c "</dev/tcp/$1/$2" 2>/dev/null
}

# Host "no ar" para mount = ping OK + porta do servico aberta
# (evita armar automount enquanto o servico ainda esta subindo)
uno_ok()   { ping_ok "$SERVER_UNOSERVER" && tcp_ok "$SERVER_UNOSERVER" 4845; }
white_ok() { ping_ok "$SERVER_WHITE"   && tcp_ok "$SERVER_WHITE"   445; }
mi11i_ok() { ping_ok "$SERVER_MI11I"   && tcp_ok "$SERVER_MI11I"   4845; }

esta_montado() {
    grep -q " $1 " /proc/mounts 2>/dev/null
}

# Desmonta se estiver montado e para o automount (evita re-montar num host morto)
unmount_dir() {
    local DIR="$1" UNIT="mnt-$(basename "$DIR" | tr '/' '-').mount"
    local AUTO="${UNIT%.mount}.automount"
    systemctl stop "$AUTO" 2>/dev/null
    if esta_montado "$DIR"; then
        if systemctl stop "$UNIT" 2>/dev/null || umount -l "$DIR" 2>/dev/null; then
            log "DOWN: $DIR desmontado"
        else
            log "ERRO: falha ao desmontar $DIR"
        fi
    fi
}

# Monta apenas se nao estiver montado (reativa automount e inicia a unit .mount)
mount_dir() {
    local DIR="$1" UNIT="mnt-$(basename "$DIR" | tr '/' '-').mount"
    local AUTO="${UNIT%.mount}.automount"
    systemctl start "$AUTO" 2>/dev/null
    if ! esta_montado "$DIR"; then
        if systemctl start "$UNIT" 2>/dev/null || mount "$DIR" 2>/dev/null; then
            sleep 1
            if esta_montado "$DIR"; then
                log "UP: $DIR montado"
            else
                log "ERRO: $DIR nao montou"
            fi
        else
            log "ERRO: falha ao montar $DIR"
        fi
    fi
}

# Aviso na tela (janela GTK colorida) + notificacao na area de notificacoes
# Uso: alert_user "mensagem" "#rrggbb" [urgencia]
alert_user() {
    local MSG="$1" BG="$2" URG="${3:-normal}"
    # Roda como sena para ter acesso a sessao grafica (script roda como root)
    sudo -u sena env DISPLAY="${DISPLAY:-:0}" XAUTHORITY="${XAUTHORITY:-/home/sena/.Xauthority}" \
        python3 /home/Dados/projetos/scripts/bin/unoserver-alert.py "$MSG" "$BG" &
    sudo -u sena env DISPLAY="${DISPLAY:-:0}" XAUTHORITY="${XAUTHORITY:-/home/sena/.Xauthority}" \
        notify-send -u "$URG" -a "UnoServer Monitor" "$MSG" 2>/dev/null
}

# Estado anterior de cada host (1=up, 0=down) para alertar so na mudanca
UNO_UP=1
WHITE_UP=1
MI11I_UP=1
INET_UP=1

log "=== Inicio do monitor (intervalo ${INTERVALO}s) ==="

while true; do
    if uno_ok; then
        mount_dir "/mnt/programas"
        mount_dir "/mnt/usuarios"
        mount_dir "/mnt/mnt"
        if [ "$UNO_UP" -eq 0 ]; then
            alert_user "UnoServer esta de volta" "#1a7f37" normal
            UNO_UP=1
        fi
    else
        unmount_dir "/mnt/programas"
        unmount_dir "/mnt/usuarios"
        unmount_dir "/mnt/mnt"
        if [ "$UNO_UP" -eq 1 ]; then
            alert_user "UnoServer Fora do ar" "#cc0000" critical
            UNO_UP=0
        fi
    fi

    if white_ok; then
        mount_dir "/mnt/white"
        if [ "$WHITE_UP" -eq 0 ]; then
            alert_user "White esta de volta" "#1a7f37" normal
            WHITE_UP=1
        fi
    else
        unmount_dir "/mnt/white"
        if [ "$WHITE_UP" -eq 1 ]; then
            alert_user "White Fora do ar" "#cc0000" critical
            WHITE_UP=0
        fi
    fi

    if mi11i_ok; then
        mount_dir "/mnt/mi11i"
        if [ "$MI11I_UP" -eq 0 ]; then
            alert_user "Mi-11i esta de volta" "#1a7f37" normal
            MI11I_UP=1
        fi
    else
        unmount_dir "/mnt/mi11i"
        if [ "$MI11I_UP" -eq 1 ]; then
            alert_user "Mi-11i Fora do ar" "#cc0000" critical
            MI11I_UP=0
        fi
    fi

    if ping_ok "$SERVER_INET"; then
        mount_dir "/mnt/gdrive"
        mount_dir "/mnt/BlackBlaze"
        if [ "$INET_UP" -eq 0 ]; then
            alert_user "Internet esta de volta" "#1a7f37" normal
            INET_UP=1
        fi
    else
        unmount_dir "/mnt/gdrive"
        unmount_dir "/mnt/BlackBlaze"
        if [ "$INET_UP" -eq 1 ]; then
            alert_user "Internet Fora do ar" "#cc0000" critical
            INET_UP=0
        fi
    fi
    sleep "$INTERVALO"
done
