#!/bin/bash  
    rclone mount UnoServer:/mnt/progs_sdc1_500G  /mnt/programas --vfs-cache-mode full --volname "Programas" --links --network-mode &