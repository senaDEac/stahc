# 1. build no vine
go build -o bin/stahc ./cmd/stahc

# 2. copiar (o repo é compartilhado, mas o uno roda de /tmp)
ssh unoserver 'cp /home/Dados/projetos/stahc/bin/stahc /tmp/stahc'

# 3. relançar o seed no uno (script já mata o antigo e sobe o novo)
ssh unoserver 'sudo /home/Dados/projetos/stahc/00-scripts/launch-stahc-uno.sh'
