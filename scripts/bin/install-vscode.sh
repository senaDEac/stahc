#!/bin/bash
# 
# EM LINUX
# 
echo && echo && echo && echo && echo Pegadno a chave de acesso.
read -e
sudo curl -fSsL https://packages.microsoft.com/keys/microsoft.asc | sudo gpg --dearmor | sudo tee /usr/share/keyrings/packages.microsoft.com.gpg > /dev/null

echo && echo && echo && echo &&  echo Adicionando o repo Micromole.
read -e
echo "deb [arch=amd64 signed-by=/usr/share/keyrings/packages.microsoft.com.gpg] https://packages.microsoft.com/repos/vscode stable main" | sudo tee /etc/apt/sources.list.d/vscode.list

echo && echo && echo && echo &&  echo Atualizando o apt.
read -e
sudo apt update

echo && echo && echo && echo &&  echo instalando o VScode
read -e
sudo apt install code -y

    
echo "Abrir o VSCode?? ENTER = Abrir       -CTRL+C = sair."
read -e
# code
