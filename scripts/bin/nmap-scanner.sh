#!/bin/bash

#echo "=== 1. HOSTS VIVOS + MAC + FABRICANTE ==="
#nmap -sn 192.168.3.0/24

echo
echo "=== 2. PORTAS ABERTAS (connect scan) ==="
nmap -sT 192.168.3.0/24

#echo
#echo "=== 3. PORTAS + VERSAO DOS SERVICOS ==="
#nmap -sT -sV 192.168.3.0/24
