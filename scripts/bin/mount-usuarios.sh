#!/bin/bash    
    rclone mount UnoServer:/mnt/usuarios         /mnt/usuarios  --vfs-cache-mode full --volname "Usuários"  --links --network-mode  &
 

