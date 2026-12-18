#!/bin/bash


# rclone mount gdrive: /mnt/gdrive   --daemon   --vfs-cache-mode full   --dir-cache-time 24h      --log-level INFO
  rclone mount gdrive: /mnt/gdrive   --daemon    &  
