#!/bin/bash

echo "eu sou o AUR"
echo "install base-devel ?"
read resposta
sudo pacman -S --needed base-devel git

echo "install yay ?"
read resposta
sudo rm -rf yay  
echo "git clone https://aur.archlinux.org/yay.git"
git clone https://aur.archlinux.org/yay.git
sudo chmod 777 yay* -Rf
echo "cd yay && makepkg -si && cd .."
cd yay && makepkg -si && cd ..
