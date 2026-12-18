#!/bin/bash
# BODL colors definitions
#
# Formato ANSI SGR:  \033[<param>;<param>;...;<param>m
#
# Exemplo: \033[1;38;5;198m  (PINKB)
#   \033        = ESC (octal 033), inicia sequência de controle
#   [           = CSI (Control Sequence Introducer)
#   --- PARÂMETROS (separados por ;, ordem livre) ---
#   0           = Reset                      (desliga tudo)
#   1           = Bold / Bright              (negrito)
#   2           = Dim                        (menos intenso)
#   3           = Italic                     (itálico)
#   4           = Underline                  (sublinhado)
#   5/6         = Blink                      (lento/rápido)
#   7           = Reverse                    (inverte fg/bg)
#   8           = Conceal                    (oculto)
#   9           = Strikethrough              (riscado)
#   21-29       = Desliga atributos          (21=bold off, 24=underline off, etc.)
#   30-37       = Fg 4-bit                   (Preto, Verm, Verde, Amarelo, Azul, Magenta, Ciano, Branco)
#   38;5;N     = Fg 256 cores               (N = 0-255, ex: 198=rosa, 208=laranja, 218=rosa claro)
#   38;2;R;G;B = Fg true color              (R,G,B = 0-255 cada)
#   40-47       = Bg 4-bit                   (mesma ordem 30-37)
#   48;5;N     = Bg 256 cores
#   48;2;R;G;B = Bg true color
#   90-97       = Fg brilhante              (high-intensity)
#   100-107     = Bg brilhante
#   m           = terminador SGR

      REDB='\033[1;31m'
      REDA='\033[0;31m'
    GREENB='\033[1;32m'
    GREENA='\033[0;32m'
   YELLOWB='\033[1;33m'
   YELLOWA='\033[0;33m'
     BLUEB='\033[1;34m'
     BLUEA='\033[0;34m'
     PINKB='\033[1;38;5;198m'
     PINKA='\033[0;38;5;198m'
PINK_LITEB='\033[1;38;5;218m'
PINK_LITEA='\033[0;38;5;218m'
   ORANGEB='\033[1;38;5;208m'
   ORANGEA='\033[0;38;5;208m'
     CYANB='\033[1;36m'
     CYANA='\033[0;36m'
  MAGENTAB='\033[1;35m'
  MAGENTAA='\033[0;35m'
   SILVERB='\033[1;37m'
   SILVERA='\033[0;37m'

     RESET='\033[0m'


function echoc(){
  local var1="$1"
  local var2="$2"
  echo -e "${!var1}" "${var2}" "${RESET}"
}


# echoc PINK_LITEB "PINK_LITEB==================================================="
# echoc PINK_LITEA "PINK_LITEA==================================================="
# echoc PINKB "PINKB==================================================="
# echoc PINKA "PINKA==================================================="
# echoc REDB "RED ==================================================="
# echoc REDA "REDA==================================================="
# echoc ORANGEB "ORANGEB==================================================="
# echoc ORANGEA "ORANGEA==================================================="   
# echoc YELLOWB "YELLOWB==================================================="
# echoc YELLOWA "YELLOWA==================================================="
# echoc GREENB "GREENB==================================================="
# echoc GREENA "GREENA==================================================="
# echoc CYANB "CYANB==================================================="
# echoc CYANA "CYANA===================================================" 
# echoc BLUEB "BLUEB==================================================="
# echoc BLUEA "BLUEA==================================================="
# echoc MAGENTAB "MAGENTAB==================================================="
# echoc MAGENTAA "MAGENTAA==================================================="
# echoc SILVERB "SILVERB==================================================="
# echoc SILVERA "SILVERA==================================================="
