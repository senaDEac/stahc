#!/bin/bash

tput civis 2>/dev/null
trap 'tput cnorm 2>/dev/null; echo -e "\033[0m"; exit' INT TERM EXIT

WIDTH=12
TRAIL_LEN=5
MARGIN=1
HOLD=1
SLEEP=0.07
LIN=1
COL=1
STAY_ON=1

PASS=$((WIDTH + 2 * MARGIN))

while :; do
    for ((hf = 0; hf < PASS; hf++)); do
        head=$((hf - MARGIN))
        echo -ne "\033[${LIN};${COL}H"
        for ((c = 0; c < WIDTH; c++)); do
            t=$((head - c))
            if ((t >= 0 && t < TRAIL_LEN)); then
                if   ((t == 0)); then echo -ne "\033[91m■"
                elif ((t == 1)); then echo -ne "\033[38;5;210m■"
                elif ((t == 2)); then echo -ne "\033[38;5;196m■"
                elif ((t == 3)); then echo -ne "\033[38;5;160m■"
                elif ((t == 4)); then echo -ne "\033[38;5;124m■"
                elif ((t == 5)); then echo -ne "\033[38;5;88m■"
                fi
            else
                echo -ne " "
            fi
        done
        echo -ne "\033[0m"
        sleep "$SLEEP"
    done
    for ((h = 0; h < HOLD; h++)); do
        echo -ne "\033[${LIN};${COL}H\033[0m"; for ((c = 0; c < WIDTH; c++)); do echo -ne " "; done
        sleep "$SLEEP"
    done
    for ((hf = 0; hf < PASS; hf++)); do
        head=$((WIDTH - 1 + MARGIN - hf))
        echo -ne "\033[${LIN};${COL}H"
        for ((c = 0; c < WIDTH; c++)); do
            t=$((c - head))
            if ((t >= 0 && t < TRAIL_LEN)); then
                if   ((t == 0)); then echo -ne "\033[91m■"
                elif ((t == 1)); then echo -ne "\033[38;5;210m■"
                elif ((t == 2)); then echo -ne "\033[38;5;196m■"
                elif ((t == 3)); then echo -ne "\033[38;5;160m■"
                elif ((t == 4)); then echo -ne "\033[38;5;124m■"
                elif ((t == 5)); then echo -ne "\033[38;5;88m■"
                fi
            else
                echo -ne " "
            fi
        done
        echo -ne "\033[0m"
        sleep "$SLEEP"
    done
    for ((h = 0; h < HOLD; h++)); do
        echo -ne "\033[${LIN};${COL}H\033[0m"; for ((c = 0; c < WIDTH; c++)); do echo -ne " "; done
        sleep "$SLEEP"
    done
    if [[ $STAY_ON = 0 ]]; then
        exit
    fi
done
