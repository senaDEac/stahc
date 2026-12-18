
touch ~/.smbcredentials

echo username=sena      > ~/.smbcredentials
echo password=Golpe432 >> ~/.smbcredentials
echo domain=workgroup  >> ~/.smbcredentials

sudo echo "192.168.1.87   UnoServer"  >> /etc/hosts

echo "//UnoServer/programas /mnt/programas cifs credentials=/home/sena/.smbcredentials,uid=1000,gid=1000,vers=3.0,_netdev 0 0" >> /etc/fstab 
echo "//UnoServer/usuarios  /mnt/usuarios  cifs credentials=/home/sena/.smbcredentials,uid=1000,gid=1000,vers=3.0,_netdev 0 0" >> /etc/fstab 

sudo apt -y install samba cifs-utils
sudo mkdir -p /mnt/programas
sudo mkdir -p /mnt/usuarios
sudo mount -a 
