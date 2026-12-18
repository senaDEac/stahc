#!/bin/bash
# nemo-badges-cron.sh - Wrapper para cron que aplica emblems
# Adicione ao cron: @reboot /mnt/Dados/projetos/scripts/bin/nemo-badges.sh --apply
# Ou: */5 * * * * /mnt/Dados/projetos/scripts/bin/nemo-badges.sh --apply

/mnt/Dados/projetos/scripts/bin/nemo-badges.sh --apply 2>/dev/null
