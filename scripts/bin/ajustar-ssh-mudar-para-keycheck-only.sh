#!/bin/bash
# Habilita conexoes SSH APENAS por usuario+chave (bloqueia senha)

SSHD_CONF="/etc/ssh/sshd_config"
SSHD_CONF_DIR="/etc/ssh/sshd_config.d"
DROP_IN="$SSHD_CONF_DIR/90-ssh2-key-only.conf"

set -e

if [ "$(id -u)" -ne 0 ]; then
    echo "Este script precisa de sudo. Executando com sudo..."
    exec sudo "$0" "$@"
fi

if [ -f "$SSHD_CONF" ]; then
    BACKUP="${SSHD_CONF}.bak-$(date +%Y%m%d-%H%M%S)"
    cp -a "$SSHD_CONF" "$BACKUP"
    echo "Backup criado: $BACKUP"
fi

# remove configs dos scripts ssh2 (outros modos) para nao conflitar
rm -f "$SSHD_CONF_DIR"/90-ssh2-user-pass.conf "$SSHD_CONF_DIR"/99-ssh2-user-pass.conf "$SSHD_CONF_DIR"/99-ssh2-key-only.conf

if [ -d "$SSHD_CONF_DIR" ]; then
    echo "# ssh2key-only.sh $(date)" > "$DROP_IN"
    cat >> "$DROP_IN" <<'EOF'
PasswordAuthentication no
KbdInteractiveAuthentication no
ChallengeResponseAuthentication no
PubkeyAuthentication yes
UsePAM no
EOF
    echo "Configurado em $DROP_IN"
else
    sed -i 's/^#\?PasswordAuthentication.*/PasswordAuthentication no/' "$SSHD_CONF"
    sed -i 's/^#\?KbdInteractiveAuthentication.*/KbdInteractiveAuthentication no/' "$SSHD_CONF"
    sed -i 's/^#\?PubkeyAuthentication.*/PubkeyAuthentication yes/' "$SSHD_CONF"
    echo "Configurado em $SSHD_CONF"
fi

if ! sshd -t 2>/dev/null; then
    echo "ERRO: a configuracao do sshd nao passou no teste." >&2
    exit 1
fi

systemctl restart ssh 2>/dev/null || systemctl restart sshd 2>/dev/null || service ssh restart 2>/dev/null || service sshd restart 2>/dev/null || true

# o sshd usa o PRIMEIRO valor lido para cada diretiva (Include em ordem alfabetica).
# por isso o arquivo comeca com "90-" para ser lido antes de "99-*".
EFFECTIVE=$(sshd -T 2>/dev/null | grep -i '^passwordauthentication' | awk '{print $2}')
if [ "$EFFECTIVE" = "no" ]; then
    echo "SSH agora aceita: APENAS usuario+chave (senha bloqueada)."
else
    echo "ERRO: 'PasswordAuthentication' ainda esta como '$EFFECTIVE' (config em ${SSHD_CONF_DIR}/99-custom.conf ou similar sobrescreve)." >&2
    exit 1
fi
