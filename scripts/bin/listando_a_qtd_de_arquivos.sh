
# Ver se a porta 3000 esta em uso:
    sudo ss -tulpn | grep :3000

# contando quantos arquivos (linhas) existem:
    find . -type f | wc -l

# 🟢 nu.02 A FORMA "TOP" (ORGANIZADA POR PASTA) 📊
    # Se você quer saber onde estão os arquivos para decidir qual pasta adicionar primeiro ao Git, use este:
        du -a | cut -d/ -f2 | sort | uniq -c | sort -nr
