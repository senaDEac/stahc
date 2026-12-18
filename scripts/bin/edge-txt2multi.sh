#!/usr/bin/env bash
set -euo pipefail

src="${1:?uso: $0 <arquivo-com-marcas.txt>}"
[ -f "$src" ] || { echo "arquivo nao encontrado: $src" >&2; exit 1; }

edge_tts="${EDGE_TTS:-$HOME/.local/share/edge-tts-venv/bin/edge-tts}"
if [ ! -x "$edge_tts" ]; then
  edge_tts="$(command -v edge-tts || true)"
fi
[ -n "$edge_tts" ] || { echo "edge-tts nao instalado" >&2; exit 1; }

command -v ffmpeg >/dev/null || { echo "ffmpeg nao instalado. instale para juntar os audios" >&2; exit 1; }

dir="$(cd "$(dirname "$src")" && pwd)"
name="$(basename "$src")"
base="${name%.txt}"; [ "$base" = "$name" ] && base="${name%.*}"
out="$dir/${base}.mp3"

work="$(mktemp -d --tmpdir edge-multi.XXXXXX)"
cleanup() { rm -rf "$work"; }
trap cleanup EXIT INT TERM

# Normaliza arquivo para UTF-8
norm="$work/original-utf8.txt"
python3 - "$src" "$norm" << 'PYTHON'
import sys, re
src,dst=sys.argv[1],sys.argv[2]
data=open(src,'rb').read()
try:
    text=data.decode('utf-8-sig')
except:
    for enc in ('utf-16','utf-16-le','utf-16-be','cp1252','latin-1'):
        try:
            text=data.decode(enc); break
        except: text=None
    if text is None: raise SystemExit('Nao foi possivel decodificar')
open(dst,'w',encoding='utf-8',newline='').write(text)
PYTHON

# Processa por blocos
python3 - "$norm" "$work" "$edge_tts" << 'PYTHON'
import sys, os, re, subprocess
norm, work, edge = sys.argv[1], sys.argv[2], sys.argv[3]
txt=open(norm,encoding='utf-8').read()

# Divide por {{VOICE:nomeNeural}}
pattern = re.compile(r'\{\{\s*VOICE\s*:\s*([A-Za-z0-9-]+Neural)\s*\}\}', re.I)
parts = pattern.split(txt)
# parts[0] pode ter texto antes da primeira marca (ignorado se vazio)
i = 1
blocks=[]
while i < len(parts):
    voice = parts[i].strip()
    body = parts[i+1] if i+1 < len(parts) else ''
    body = body.strip()
    if body:
        blocks.append((voice, body))
    i += 2

if not blocks:
    raise SystemExit('Nenhum bloco com {{VOICE:...}} encontrado')

listfile = os.path.join(work, 'concat.txt')
with open(listfile,'w') as lf:
    for idx,(voice,body) in enumerate(blocks):
        tfile = os.path.join(work,f'tmp{idx:03d}.txt')
        mfile = os.readlink('/proc/self/fd/0') if False else os.path.join(work,f'part{idx:03d}.mp3')
        open(tfile,'w',encoding='utf-8').write(body)
        print(f'[{idx+1}/{len(blocks)}] Gerando com {voice}...')
        res = subprocess.run([edge,'--voice',voice,'--file',tfile,'--write-media',mfile])
        if res.returncode != 0:
            raise SystemExit(f'Falha ao gerar trecho {idx+1} with {voice}')
        lf.write(f"file '{mfile}'\n")

PYTHON

echo "Juntando trechos com ffmpeg..."
ffmpeg -f concat -safe 0 -i "$work/concat.txt" -c copy "$out" -y >/dev/null 2>&1
echo "$out"
