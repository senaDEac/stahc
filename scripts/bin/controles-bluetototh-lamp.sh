#!/bin/bash

echo "eu sou o controles-bluetototh-lamp.sh"


sudo pacman -S blueman --noconfirm
sudo systemctl enable --now bluetooth.service
