#!/bin/bash


sudo  apt update
sudo  apt -y upgrade

sudo apt -y install  openssh-server   screen   unrar zip unzip bzip2 gzip tar   lzop lrzip lzip   git   filezilla  gedit  git-lfs  sshfs curl      gnome-tweaks  rclone    python3 apache2 mariadb-server php libapache2-mod-php php-mysql php-cli php-curl php-gd php-mbstring php-xml php-zip unzip 





cd  /var/www 
sudo mv html/ html.ori
sudo ln -s /mnt/usuarios/Dados/projetos/var/www/html/

cd /etc/
sudo  mv apache2/ apache2.ori
sudo ln -s /mnt/usuarios/Dados/projetos/server/etc/apache2/
