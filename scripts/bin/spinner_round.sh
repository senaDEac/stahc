#!/bin/bash

tput civis 2>/dev/null
trap 'tput cnorm 2>/dev/null; echo -ne "\033[0m"; exit' INT TERM EXIT

SPINNER=('⣾' '⣽' '⣻' '⢿' '⡿' '⣟' '⣯' '⣷')

LIN=0       # linha (ex: 5, 10; 0 = posicao atual)
COL=0       # coluna (ex: 10, 20; 0 = posicao atual)
FG='\033[1;31m'       # foreground (ex: '\033[1;31m', '\033[38;5;208m')
BG=''       # background (ex: '\033[44m', '\033[48;5;21m')
SLEEP=0.2   # delay em segundos (ex: 0.05, 0.15, 0.2)
STAY_ON=1   # 1 = infinito, 0 = um ciclo e sai
DIR='ccw'   # cw = horario, ccw = anti-horario

while [[ $# -gt 0 ]]; do
    case "$1" in
        --line|-l)   LIN="$2";     shift 2 ;;
        --col|-c)    COL="$2";     shift 2 ;;
        --fg|-f)     FG="$2";      shift 2 ;;
        --bg|-b)     BG="$2";      shift 2 ;;
        --delay|-d)  SLEEP="$2";   shift 2 ;;
        --dir|-r)    DIR="$2";     shift 2 ;;
        --stay-on|-s) STAY_ON="$2"; shift 2 ;;
        *) echo "Usage: $0 [--line N] [--col N] [--fg ANSI] [--bg ANSI] [--delay S] [--dir cw|ccw] [--stay-on 0|1]"; exit 1 ;;
    esac
done

SEQ=("${SPINNER[@]}")
[[ $DIR = 'ccw' ]] && SEQ=("⣷" "⣯" "⣟" "⡿" "⢿" "⣻" "⣽" "⣾")

POS=''
if [[ $LIN -gt 0 || $COL -gt 0 ]]; then
    POS="\033[${LIN};${COL}H"
else
    echo -ne "\033[s"
    POS="\033[u"
fi

while :; do
    for frame in "${SEQ[@]}"; do
        echo -ne "${POS}${FG}${BG}${frame}\033[0m"
        sleep "$SLEEP"
    done
    if [[ $STAY_ON = 0 ]]; then
        echo -ne "${POS} \033[0m"
        exit
    fi
done
