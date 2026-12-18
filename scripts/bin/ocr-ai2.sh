#!/bin/bash
# ocr-ai2.sh — Imagens -> HTML: foto da pagina + texto/tabelas extraidos
# Uso: ocr-ai2.sh [diretorio]
# Imagem original em tamanho normal no topo; abaixo apenas texto e
# tabelas em ordem de leitura. Figuras NAO sao recortadas — assim o
# OCR nao descarta texto que esteja sobreposto a imagens.
# Define OCR_AI_BASE_URL/OCR_AI_MODEL (ocr.json) ou GEMINI_API_KEY

DIR="${1:-.}"
DIR="${DIR%/}"
MODEL="${OCR_AI_MODEL:-gemini-2.5-flash}"
LANG="por+eng"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# Config local do servidor de IA (ocr.json ao lado do script)
# Prioridade: variaveis de ambiente > ocr.json > Gemini
OCR_JSON="$SCRIPT_DIR/ocr.json"
if [ -f "$OCR_JSON" ]; then
  eval "$(python3 - "$OCR_JSON" <<'PYEOF' 2>/dev/null
import json, os, shlex, sys
d = json.load(open(sys.argv[1]))
v = d.get('vision', {})
backend = v.get('backend', 'openai')

def emit(var, val):
    if val and not os.environ.get(var):
        print(var + '=' + shlex.quote(str(val)))

if backend == 'openai' and v.get('base_url'):
    emit('OCR_AI_BASE_URL', v['base_url'])
    emit('OCR_AI_MODEL', v.get('model', 'local-model'))
    emit('OCR_AI_API_KEY', v.get('api_key'))
emit('GEMINI_API_KEY', v.get('gemini_api_key'))
gm = d.get('gemini_model') or v.get('gemini_model')
if gm and backend != 'openai' and not os.environ.get('MODEL'):
    print('MODEL=' + shlex.quote(str(gm)))
PYEOF
)"
fi

# Pega a chave: GEMINI_API_KEY > opencode.json > gemini_api_key.md
API_KEY="${GEMINI_API_KEY:-}"
if [ -z "$API_KEY" ]; then
  for cfg in "$DIR/opencode.json" "$DIR/../opencode.json" ~/.config/opencode/opencode.json; do
    [ -f "$cfg" ] && API_KEY=$(python3 -c "
import json
with open('$cfg') as f:
    d = json.load(f)
print(d.get('provider', {}).get('google', {}).get('options', {}).get('apiKey', ''))
" 2>/dev/null) && [ -n "$API_KEY" ] && break
  done
fi

if [ -z "$API_KEY" ]; then
  for keyfile in "$DIR/../Automata/keys/gemini_api_key.md" \
                 "$SCRIPT_DIR/../Automata/keys/gemini_api_key.md"; do
    [ -f "$keyfile" ] && API_KEY=$(grep -oE 'AIza[0-9A-Za-z_-]+' "$keyfile" | head -1) && break
  done
fi

if [ -z "$API_KEY" ] && [ -z "${OCR_AI_BASE_URL:-}" ]; then
  echo "ERRO: Defina GEMINI_API_KEY, configure em opencode.json, em Automata/keys/gemini_api_key.md ou use OCR_AI_BASE_URL" >&2
  exit 1
fi

# Backend de visão: Gemini (default) ou OpenAI-compatible via OCR_AI_BASE_URL
if [ -n "${OCR_AI_BASE_URL:-}" ]; then
  AI_BACKEND="openai"
  AI_MODEL="${OCR_AI_MODEL:-local-model}"
else
  AI_BACKEND="gemini"
  AI_MODEL="$MODEL"
fi

# Uso: ai_vision <imagem> <prompt> [max_px] -> imprime o texto da resposta da IA
ai_vision() {
  local src="$1" prompt="$2" maxpx="${3:-1024}"
  local resize="/tmp/ai_r_$$.jpg" payload="/tmp/ai_p_$$.json"
  MAXPX="$maxpx" python3 - "$src" "$resize" <<'PYEOF' 2>/dev/null
import os, sys
from PIL import Image
maxpx = int(os.environ['MAXPX'])
img = Image.open(sys.argv[1]).convert('RGB')
w, h = img.size
s = min(maxpx/w, maxpx/h)
if s < 1:
    img = img.resize((int(w*s), int(h*s)), Image.LANCZOS)
img.save(sys.argv[2], 'JPEG', quality=92)
PYEOF
  [ -f "$resize" ] || return 1

  if [ "$AI_BACKEND" = "openai" ]; then
    RFILE="$resize" PROMPT="$prompt" AIMODEL="$AI_MODEL" python3 - <<'PYEOF' > "$payload"
import json, base64, os
with open(os.environ['RFILE'], 'rb') as f:
    b64 = base64.b64encode(f.read()).decode()
print(json.dumps({
  "model": os.environ['AIMODEL'],
  "messages": [{
    "role": "user",
    "content": [
      {"type": "text", "text": os.environ['PROMPT']},
      {"type": "image_url", "image_url": {"url": "data:image/jpeg;base64," + b64}}
    ]
  }],
  "max_tokens": 8192,
  "temperature": 0.2,
  "chat_template_kwargs": {"enable_thinking": False}
}))
PYEOF
    auth=()
    [ -n "${OCR_AI_API_KEY:-}" ] && auth=(-H "Authorization: Bearer $OCR_AI_API_KEY")
    curl -s --max-time 300 \
      "$OCR_AI_BASE_URL/chat/completions" \
      -H "Content-Type: application/json" "${auth[@]}" -d @"$payload" \
    | python3 -c "
import json, sys
try:
    d = json.load(sys.stdin)
    msg = d['choices'][0]['message']
    print(msg.get('content') or msg.get('reasoning_content') or '')
except Exception:
    pass"
  else
    RFILE="$resize" PROMPT="$prompt" python3 - <<'PYEOF' > "$payload"
import json, base64, os
with open(os.environ['RFILE'], 'rb') as f:
    b64 = base64.b64encode(f.read()).decode()
print(json.dumps({
  "contents": [{
    "parts": [
      {"text": os.environ['PROMPT']},
      {"inline_data": {"mime_type": "image/jpeg", "data": b64}}
    ]
  }]
}))
PYEOF
    curl -s --max-time 120 \
      "https://generativelanguage.googleapis.com/v1beta/models/$MODEL:generateContent?key=$API_KEY" \
      -H "Content-Type: application/json" -d @"$payload" \
    | python3 -c "
import json, sys
try:
    d = json.load(sys.stdin)
    print(d['candidates'][0]['content']['parts'][0]['text'])
except Exception:
    pass"
  fi
  rm -f "$resize" "$payload"
}

show_help() {
  cat <<EOF
Uso: ocr-ai2.sh [diretorio]
  Imagem da pagina em tamanho normal + texto/tabelas em ordem
  Detecta tabelas via IA de visao (ocr.json / OCR_AI_BASE_URL / Gemini)
  + extrai texto via Tesseract (transcricao via IA se o OCR for fraco)
  Apaga a imagem original apos gerar o HTML
  (use OCR_KEEP_IMAGES=1 para manter as imagens)
  Diretorio padrao: atual (nao e recursivo)
EOF
  exit 0
}

[ "$1" = "-h" ] && show_help
command -v tesseract &>/dev/null || { echo "Erro: tesseract nao instalado" >&2; exit 1; }

shopt -s nullglob nocaseglob
total=0 ok=0

# Paginas ordenadas p/ setas de navegacao + dirs onde procurar as setas
PAGES_LIST=$(for ext in jpg jpeg png tiff tif bmp; do
  for f in "$DIR"/*."$ext"; do
    [ -f "$f" ] || continue
    bn=$(basename "${f%.*}")
    [[ "$bn" == *.* || "$bn" == *_fig* ]] && continue
    printf '%s\n' "$bn"
  done
done | sort -uV)
export PAGES_LIST
export ARROW_DIRS="$HOME/Imagens:$DIR:$SCRIPT_DIR"

for ext in jpg jpeg png tiff tif bmp; do
  for img in "$DIR"/*."$ext"; do
    [ -f "$img" ] || continue
    base="${img%.*}"
    [[ "$(basename "$base")" == *.* ]] && continue
    [[ "$(basename "$base")" == *_fig* ]] && continue
    if [[ -s "$base.html" ]]; then
      rm -f "${base}"_fig*.jpg  # recortes ja estao embebidos no html
      echo "PULANDO: $(basename "$img")" && continue
    fi
    ((total++))

    nome=$(basename "$base")
    echo "[$total] Figura: $(basename "$img")"

    # ─── 1. Detecta figuras e tabelas via IA de visão ─────────────
    # A imagem é redimensionada internamente pra no max 1400px
    echo "   Consultando $AI_BACKEND ($AI_MODEL)..."
    raw=$(ai_vision "$img" "You are analyzing scanned book pages. Return ONLY a valid JSON array of objects, one per illustration, diagram, figure, photo, drawing, chart, or TABLE on this page. Each object: {\"type\":\"figure\"|\"table\",\"box\":[x1,y1,x2,y2]} with pixel coordinates relative to the sent image dimensions. Rules: 1) Exclude pure text areas, headers, footers, page numbers, paragraphs, captions and any block that is only text 2) A \"figure\" must contain graphical content (drawing, photo, diagram, chart, schematic); do NOT box blocks of plain text even if they sit next to an image 3) Prefer fewer, larger boxes over many small ones 4) If nothing qualifies, return ONLY [] 5) Do NOT include ANY text outside the JSON array 6) Be precise - the box must enclose the COMPLETE element: for tables include ALL rows from the header down to the last row and ALL columns, for figures include the entire drawing including borders and labels 7) Mark tabular data (rows and columns of values) as type \"table\", everything else as \"figure\" 8) Be exhaustive for tables: list EVERY table on the page, do not miss any" 1400)

    boxes=$(echo "$raw" | python3 -c "
import json, sys, re
try:
    m = re.search(r'\[[\s\S]*\]', sys.stdin.read())
    print(json.dumps(json.loads(m.group())) if m else '[]')
except Exception:
    print('[]')
" 2>/dev/null)
    [ -z "$boxes" ] && boxes="[]"

    # Escala coordenadas de volta pro tamanho original
    boxes=$(python3 -c "
import json
from PIL import Image
raw = json.loads('''$boxes''' or '[]')
w, h = Image.open('$img').size
scale = min(1400/w, 1400/h)
norm = []
for b in raw:
    if isinstance(b, dict):
        box = b.get('box') or b.get('bbox')
        typ = str(b.get('type', 'figure')).lower()
    else:
        box, typ = b, 'figure'
    if not box:
        continue
    if scale < 1:
        box = [int(x/scale) for x in box]
    # Descarta caixas totalmente fora da imagem e limita as demais;
    # se sobrar menos de 40% da area original, a coordenada era
    # hallucination do modelo — ignora
    ox1, oy1, ox2, oy2 = box
    x1, y1 = max(0, ox1), max(0, oy1)
    x2, y2 = min(w, ox2), min(h, oy2)
    orig = max(1, (ox2 - ox1) * (oy2 - oy1))
    if x2 <= x1 or y2 <= y1 or (x2 - x1) * (y2 - y1) < 0.4 * orig:
        continue
    box = [x1, y1, x2, y2]
    norm.append({'type': 'table' if 'table' in typ or 'tabela' in typ else 'figure', 'box': box})
print(json.dumps(norm))
" 2>/dev/null)
[ -z "$boxes" ] && boxes="[]"

    read -r fig_count tab_count <<< "$(echo "$boxes" | python3 -c "
import json, sys
arr = json.load(sys.stdin)
print(sum(1 for b in arr if b['type'] == 'figure'),
      sum(1 for b in arr if b['type'] == 'table'))" 2>/dev/null)"
    [ -z "$fig_count" ] && fig_count=0 tab_count=0
    echo "   $fig_count figura(s), ${tab_count:-0} tabela(s) detectada(s)"

    # ─── OCR TSV (antes dos recortes: usado pra expandir caixas) ──
    tesseract "$img" "/tmp/ocr_ai_$$" -l "$LANG" tsv 2>/dev/null
    if [ ! -f "/tmp/ocr_ai_$$.tsv" ]; then
      echo "   ERRO: OCR falhou" >&2; continue
    fi

    # ─── 1a. Pouco texto no OCR => transcricao via IA de visao ────
    # Fotos de paginas (revistas, catalogos) rendem quase nada no
    # Tesseract; a IA de visao transcreve os blocos de texto.
    rm -f "/tmp/ocr_ai_$$.txt"  # mesmo $$ p/ todas as imagens do run
    words=$(awk -F'\t' '$1==5 && $12!=""{n++} END{print n+0}' "/tmp/ocr_ai_$$.tsv")
    if [ "${words:-0}" -lt 20 ]; then
      up="/tmp/up_$$.jpg"
      python3 - "$img" "$up" <<'PYEOF' 2>/dev/null
import sys
from PIL import Image
im = Image.open(sys.argv[1]).convert('RGB')
w, h = im.size
s = min(1600 / w, 1600 / h)
if s > 1:
    im = im.resize((int(w * s), int(h * s)), Image.LANCZOS)
im.save(sys.argv[2], 'JPEG', quality=92)
PYEOF
      if [ -f "$up" ]; then
        echo "   OCR fraco ($words palavras): transcrevendo via $AI_BACKEND..."
        ai_vision "$up" "This image shows a photographed printed page with scattered text blocks. Transcribe ALL visible text faithfully, in reading order. Rules: 1) output plain text only, one paragraph per text block, blank line between blocks 2) keep words, numbers and symbols exactly as they appear 3) do NOT describe images, drawings or layout 4) do NOT add commentary 5) if a word is unreadable, give your best guess" 1600 \
          > "/tmp/ocr_ai_$$.txt"
        rm -f "$up"
      fi
    fi

    # Expande caixas de tabela pra baixo enquanto houver linhas
    # largas com cara de linha de tabela (varias cifras) no TSV
    boxes=$(python3 - "$boxes" "/tmp/ocr_ai_$$.tsv" <<'PYEOF'
import csv, json, re, sys

boxes = json.loads(sys.argv[1])

# Agrupa palavras do TSV em linhas (block, par, line)
line_map = {}
with open(sys.argv[2], newline='') as f:
    next(f, None)  # cabecalho
    for row in f:
        # split manual: tesseract nao escapa aspas e csv corrompe o parse
        p = row.rstrip('\n').split('\t')
        if len(p) < 12 or p[0] != '5':
            continue
        t = p[11].strip()
        if not t:
            continue
        try:
            l, tp, w, h = int(p[6]), int(p[7]), int(p[8]), int(p[9])
        except Exception:
            continue
        key = (p[2], p[3], p[4])
        e = line_map.get(key)
        if e is None:
            e = {'words': [], 'x0': l, 'y0': tp, 'x1': l + w, 'y1': tp + h}
            line_map[key] = e
        e['words'].append((l, t))
        e['x0'] = min(e['x0'], l); e['y0'] = min(e['y0'], tp)
        e['x1'] = max(e['x1'], l + w); e['y1'] = max(e['y1'], tp + h)

lines = []
for e in line_map.values():
    e['words'].sort()
    lines.append({'x0': e['x0'], 'y0': e['y0'], 'x1': e['x1'],
                  'y1': e['y1'], 'text': ' '.join(w[1] for w in e['words'])})

if lines:
    lines.sort(key=lambda l: l['y0'])
    for b in boxes:
        if b.get('type') != 'table' or not b.get('box'):
            continue
        bx1, by1, bx2, by2 = b['box']
        bw = bx2 - bx1
        # Janela deslizante: tabela continua enquanto ha densidade
        # de linhas cobrindo a largura da caixa e com cifras
        pos = float(by2)
        misses = 0
        while misses < 2:
            win = [l for l in lines
                   if pos - 10 <= l['y0'] < pos + 140]
            if not win:
                break
            span = max(l['x1'] for l in win) - min(l['x0'] for l in win)
            text = ' '.join(l['text'] for l in win)
            ndig = len(re.findall(r'\d', text))
            if span > 0.4 * bw and len(win) >= 2 and ndig >= 3:
                bottom = max(l['y1'] for l in win)
                by2 = max(by2, bottom)
                pos = max(pos, bottom) + 1
                misses = 0
            else:
                misses += 1
                pos = max(pos, max(l['y1'] for l in win)) + 1
        # Encolhe o topo: desce by1 enquanto a janela nao parece
        # tabela (precisa de colunas: x0 distintos + cifras)
        pos = float(by1)
        new_by1 = None
        while pos - by1 < 800:
            win = [l for l in lines if pos <= l['y0'] < pos + 140]
            if not win:
                pos += 140
                continue
            span = max(l['x1'] for l in win) - min(l['x0'] for l in win)
            text = ' '.join(l['text'] for l in win)
            ndig = len(re.findall(r'\d', text))
            xcols = len({int(l['x0']) // 30 for l in win})
            if span > 0.4 * bw and len(win) >= 2 and ndig >= 3 and xcols >= 2:
                new_by1 = min(l['y0'] for l in win)
                break
            pos = max(l['y1'] for l in win) + 1
        if new_by1 is not None:
            by1 = new_by1
        b['box'] = [bx1, by1, bx2, by2]
print(json.dumps(boxes))
PYEOF
)
[ -z "$boxes" ] && boxes="[]"

    # ocr-ai2: so tabelas viram HTML — figuras nao sao recortadas,
    # assim nenhum texto e descartado por estar dentro de "figura"
    boxes=$(echo "$boxes" | python3 -c "
import json, sys
print(json.dumps([b for b in json.load(sys.stdin)
                  if b.get('type') == 'table' and b.get('box')]))
" 2>/dev/null)
[ -z "$boxes" ] && boxes="[]"

    # Recalcula contagens apos o filtro de fatias
    read -r fig_count tab_count <<< "$(echo "$boxes" | python3 -c "
import json, sys
arr = json.load(sys.stdin)
print(sum(1 for b in arr if b['type'] == 'figure'),
      sum(1 for b in arr if b['type'] == 'table'))" 2>/dev/null)"
    [ -z "$fig_count" ] && fig_count=0 tab_count=0
    echo "   $fig_count figura(s), ${tab_count:-0} tabela(s) apos filtro"

    # ─── 2. Tabelas: recorta e converte pra HTML via IA ──────────
    if [ "${tab_count:-0}" -gt 0 ]; then
      python3 <<PYEOF
import json
from PIL import Image

img = Image.open("$img").convert("RGB")
w, h = img.size
manifest = []
i = 0
for b in json.loads("""$boxes"""):
    if b.get('type') != 'table':
        continue
    x1, y1, x2, y2 = b['box']
    x1, y1 = max(0, x1-25), max(0, y1-25)
    x2, y2 = min(w, x2+25), min(h, y2+25)
    if x2 <= x1 or y2 <= y1:
        continue
    crop_path = f"/tmp/tab_{$$}_{i}.jpg"
    img.crop((x1, y1, x2, y2)).save(crop_path, 'JPEG', quality=90)
    manifest.append({'img': crop_path, 'html': f'/tmp/tabhtml_{$$}_{i}.html', 'box': [x1, y1, x2, y2]})
    i += 1
with open('/tmp/tabs_$$.json', 'w') as f:
    json.dump(manifest, f)
PYEOF

      python3 -c "
import json
for e in json.load(open('/tmp/tabs_$$.json')):
    print(e['img'] + ' ' + e['html'])
" | while read -r timg theader; do
        echo "   Tabela $(basename "$timg"): convertendo pra HTML..."
        tabok=0
        for attempt in 1 2; do
          ai_vision "$timg" "This image shows a table from a scanned technical manual. Transcribe it faithfully into a valid HTML <table> element. Rules: 1) reproduce EVERY row and column visible in the image 2) use <tr>, <th> for header cells and <td> for data cells 3) use rowspan/colspan ONLY where cells are visually merged across rows or columns 4) keep numbers, units and symbols exactly as they appear 5) do NOT leave a cell empty if the image shows text in it 6) do not invent or omit content 7) output nothing outside the <table> element" 1600 \
          | python3 -c "
import sys, re
raw = sys.stdin.read()
m = re.search(r'<table[\s\S]*?</table>', raw, re.I)
frag = m.group(0).strip() if m else ''
if not frag:
    m = re.search(r'\`\`\`(?:html)?\s*([\s\S]*?)\`\`\`', raw)
    if m:
        m2 = re.search(r'<table[\s\S]*?</table>', m.group(1), re.I)
        frag = m2.group(0).strip() if m2 else ''
if not frag:
    open('$theader.raw', 'w').write(raw)
open('$theader', 'w').write(frag)
"
          [ -s "$theader" ] && { tabok=1; break; }
        done
        [ "$tabok" = 0 ] && echo "   AVISO: nao foi possivel extrair a tabela $(basename "$timg")"
      done
    fi

    # ─── 2c. Colunas com cara de tabela => forca conversao ────────
    # Pagina em 2 colunas onde o detector nao marcou tabela:
    # recorta cada coluna (dir primeiro) e pede HTML <table> a IA
    colinfo=$(python3 - "$img" "/tmp/ocr_ai_$$.tsv" "$boxes" <<'PYEOF'
import json, os, sys
from PIL import Image

img_path, tsv_path, boxes_json = sys.argv[1], sys.argv[2], sys.argv[3]
boxes = json.loads(boxes_json)

line_map = {}
with open(tsv_path, newline='') as f:
    next(f, None)
    for row in f:
        p = row.rstrip('\n').split('\t')
        if len(p) < 12 or p[0] != '5':
            continue
        t = p[11].strip()
        if not t:
            continue
        try:
            l, tp, w, h = int(p[6]), int(p[7]), int(p[8]), int(p[9])
        except Exception:
            continue
        key = (p[2], p[3], p[4])
        e = line_map.get(key)
        if e is None:
            e = {'x0': l, 'y0': tp, 'x1': l + w, 'y1': tp + h}
            line_map[key] = e
        else:
            e['x0'] = min(e['x0'], l); e['y0'] = min(e['y0'], tp)
            e['x1'] = max(e['x1'], l + w); e['y1'] = max(e['y1'], tp + h)
lines = list(line_map.values())
if len(lines) < 6:
    print('{"jobs": []}'); sys.exit()

W, H = Image.open(img_path).size
lo, hi = int(W * 0.22), int(W * 0.78)
cov = [(l['x0'], l['x1']) for l in lines]
def covered(x):
    return any(a <= x <= b for a, b in cov)
best_gap = 0; best_mid = None; run = None; x = lo
while x <= hi:
    if covered(x):
        if run is not None:
            g = x - run
            if g > best_gap:
                best_gap, best_mid = g, (run + x) / 2
            run = None
    elif run is None:
        run = x
    x += 4
if run is not None:
    g = hi - run
    if g > best_gap:
        best_gap, best_mid = g, (run + hi) / 2
if not (best_gap >= max(30, W * 0.015) and best_mid):
    print('{"jobs": []}'); sys.exit()

L = [l for l in lines if (l['x0'] + l['x1']) / 2 < best_mid]
R = [l for l in lines if (l['x0'] + l['x1']) / 2 >= best_mid]
if len(L) < 3 or len(R) < 3:
    print('{"jobs": []}'); sys.exit()

img = Image.open(img_path).convert('RGB')
pad = 20
jobs = []
for side, col in (('R', R), ('L', L)):
    x0 = min(l['x0'] for l in col); x1 = max(l['x1'] for l in col)
    y0 = min(l['y0'] for l in col); y1 = max(l['y1'] for l in col)
    area = (x1 - x0) * (y1 - y0)
    covered_by_tab = False
    for b in boxes:
        if b.get('type') != 'table' or not b.get('box'):
            continue
        bx1, by1, bx2, by2 = b['box']
        ox = max(0, min(x1, bx2) - max(x0, bx1))
        oy = max(0, min(y1, by2) - max(y0, by1))
        if ox * oy > 0.5 * area:
            covered_by_tab = True
            break
    if covered_by_tab:
        continue
    cx0, cy0 = max(0, x0 - pad), max(0, y0 - pad)
    cx1, cy1 = min(W, x1 + pad), min(H, y1 + pad)
    out = '/tmp/coltab_%s_%d.jpg' % (side, os.getpid())
    img.crop((cx0, cy0, cx1, cy1)).save(out, 'JPEG', quality=90)
    jobs.append({'img': out, 'box': [cx0, cy0, cx1, cy1], 'side': side})
print(json.dumps({'jobs': jobs}))
PYEOF
)
    echo "$colinfo" | python3 -c 'import json,sys; [print(j["img"]+" "+json.dumps(j["box"],separators=(",",":"))) for j in json.load(sys.stdin).get("jobs",[])]' \
    | while read -r cimg cboxj; do
        [ -z "$cimg" ] && continue
        cside=$(basename "$cimg" .jpg | sed 's/coltab_//; s/_[0-9]*$//')
        echo "   Coluna $cside: testando se e tabela..."
        colok=0
        for attempt in 1 2 3; do
          ai_vision "$cimg" "Look at this image carefully. If it contains a TABLE, an INDEX with columns, or any structured tabular data (rows and columns of related values), transcribe it faithfully into a valid HTML <table> element. Rules: 1) reproduce EVERY row and column visible 2) use <tr>, <th> for header cells and <td> for data cells 3) use rowspan/colspan ONLY where cells are visually merged 4) keep numbers, page references and symbols exactly as they appear 5) do NOT leave a cell empty if the image shows text in it 6) do not invent or omit content 7) output nothing outside the <table> element. If it does NOT contain tabular data, reply with the single word: NONE" 1600 > /tmp/colraw_$$_$attempt.txt
          cat /tmp/colraw_$$_$attempt.txt | python3 -c "
import sys, re
raw = sys.stdin.read()
if re.search(r'\\bNONE\\b', raw) and '<table' not in raw.lower():
    open('/tmp/tabhtml_$$_col.html', 'w').write('')
    sys.exit()
m = re.search(r'<table[\\s\\S]*?</table>', raw, re.I)
frag = m.group(0).strip() if m else ''
if not frag:
    open('/tmp/tabhtml_$$_col.raw', 'w').write(raw)
open('/tmp/tabhtml_$$_col.html', 'w').write(frag)
"
          [ -s /tmp/tabhtml_$$_col.html ] && { colok=1; break; }
          [ "$attempt" -lt 3 ] && sleep 3
        done
        if [ "$colok" = 1 ]; then
          CB="$cboxj" python3 -c "
import json, os
mf = '/tmp/tabs_$$.json'
m = json.load(open(mf)) if os.path.exists(mf) else []
m.append({'img': '$cimg', 'html': '/tmp/tabhtml_$$_col.html',
          'box': json.loads(os.environ['CB'])})
json.dump(m, open(mf, 'w'))
"
          echo "   -> tabela extraida da coluna"
          rm -f "$cimg" /tmp/tabhtml_$$_col.raw
          break
        fi
        rm -f "$cimg" /tmp/tabhtml_$$_col.raw
        rm -f /tmp/tabhtml_$$_col.html
      done

    # ─── 3. Gera HTML ────────────────────────────────────────────
    out="$base.html"
    python3 <<PYEOF > "$out"
import csv, html as htmlmod, json, base64, os, re, sys

base_path = "${base}"
nome = "${nome}"
img_path = "$img"

allb = json.loads("""$boxes""")

# ─── Transcricao da IA (fallback p/ OCR fraco em fotos) ─────────
trans_paras = []
_tp = '/tmp/ocr_ai_$$.txt'
if os.path.exists(_tp):
    _raw = open(_tp, encoding='utf-8', errors='replace').read()
    for _c in re.split(r'\n\s*\n', _raw):
        _t = re.sub(r'\s+', ' ', _c).strip().strip('"')
        if len(_t) >= 3:
            trans_paras.append(_t)

# ─── OCR TSV -> linhas com bbox ─────────────────────────────────
line_map = {}
line_order = []
with open('/tmp/ocr_ai_$$.tsv', newline='') as f:
    next(f, None)  # cabecalho
    for row in f:
        # split manual: tesseract nao escapa aspas e csv corrompe o parse
        p = row.rstrip('\n').split('\t')
        if len(p) < 12 or p[0] != '5':
            continue
        txt = p[11].strip()
        if not txt:
            continue
        try:
            l, t, w, h = int(p[6]), int(p[7]), int(p[8]), int(p[9])
        except Exception:
            continue
        key = (p[2], p[3], p[4])
        e = line_map.get(key)
        if e is None:
            e = {'words': [], 'x0': l, 'y0': t, 'x1': l + w, 'y1': t + h}
            line_map[key] = e
            line_order.append(key)
        e['words'].append((l, txt))
        e['x0'] = min(e['x0'], l); e['y0'] = min(e['y0'], t)
        e['x1'] = max(e['x1'], l + w); e['y1'] = max(e['y1'], t + h)

lines = []
for k in line_order:
    e = line_map[k]
    e['words'].sort()
    lines.append({'key': k,
                  'bbox': (e['x0'], e['y0'], e['x1'], e['y1']),
                  'text': ' '.join(w[1] for w in e['words'])})

# ─── Remove linhas dentro das regioes de figuras/tabelas ────────
def inside_box(bbox, box):
    x0, y0, x1, y1 = bbox
    bx1, by1, bx2, by2 = box
    mx = max(8, (bx2 - bx1) * 0.015); my = max(8, (by2 - by1) * 0.015)
    cx = (x0 + x1) / 2; cy = (y0 + y1) / 2
    return bx1 - mx <= cx <= bx2 + mx and by1 - my <= cy <= by2 + my

def padded_box(b):
    bx1, by1, bx2, by2 = b['box']
    pad = 25
    return (max(0, bx1 - pad), max(0, by1 - pad), bx2 + pad, by2 + pad)

table_regions = [padded_box(b) for b in allb
                 if b.get('type') == 'table' and b.get('box')]
fig_regions = [padded_box(b) for b in allb
               if b.get('type') == 'figure' and b.get('box')]

kept, dropped_tab = [], []
for ln in lines:
    if any(inside_box(ln['bbox'], bx) for bx in table_regions):
        dropped_tab.append(ln)
    elif any(inside_box(ln['bbox'], bx) for bx in fig_regions):
        continue
    else:
        kept.append(ln)

# ─── Agrupa linhas em paragrafos (bloco/paragrafo do tesseract) ──
paras = {}
for ln in kept:
    paras.setdefault(ln['key'][:2], []).append(ln)

blocks = []
for ls in paras.values():
    ls.sort(key=lambda l: (l['bbox'][1], l['bbox'][0]))
    x0 = min(l['bbox'][0] for l in ls); y0 = min(l['bbox'][1] for l in ls)
    x1 = max(l['bbox'][2] for l in ls); y1 = max(l['bbox'][3] for l in ls)
    text = re.sub(r'\s+', ' ', ' '.join(l['text'] for l in ls)).strip()
    if text:
        blocks.append({'bbox': (x0, y0, x1, y1), 'text': text})
blocks.sort(key=lambda b: (b['bbox'][1], b['bbox'][0]))

# Com transcricao da IA, ignora as poucas linhas ruins do TSV
if trans_paras:
    blocks = []

# ─── Separa rodape ──────────────────────────────────────────────
footer_paras, body_paras = [], []
for b in blocks:
    t = b['text']
    if 'Todas as informa' in t or 'MOTO HONDA' in t or 'Todos os direitos' in t:
        footer_paras.append(b)
    else:
        body_paras.append(b)

# Paragrafos transcritos pela IA: distribui ao longo da altura da
# pagina para manter a ordem de leitura entre figuras/tabelas
if trans_paras:
    try:
        from PIL import Image as _TI
        _th = _TI.open(img_path).size[1]
    except Exception:
        _th = 1000
    for _i, _t in enumerate(trans_paras):
        _y = int(_th * (_i + 1) / (len(trans_paras) + 1))
        body_paras.append({'bbox': (0, _y, 10, _y + 10), 'text': _t})

# ─── Monta itens na ordem de leitura (y na pagina) ──────────────
items = []
fig_boxes = [b for b in allb if b.get('type') == 'figure' and b.get('box')]
for i, b in enumerate(fig_boxes):
    items.append((b['box'][1], 0, 'fig', i, b['box'][0], b['box'][2]))

tables = []
try:
    for e in json.load(open('/tmp/tabs_$$.json')):
        p = e['html']
        s = open(p).read().strip() if os.path.exists(p) else ''
        if s:
            tables.append({'box': e['box'], 'html': s})
except Exception:
    pass
for t in tables:
    items.append((t['box'][1], 1, 'tab', t, t['box'][0], t['box'][2]))

# ─── Resgata linhas dentro da caixa da tabela que NAO aparecem ──
# no HTML gerado (titulos/texto que a caixa cobriu por engano)
def _norm(s):
    s = re.sub(r'<[^>]+>', ' ', s)
    s = htmlmod.unescape(s).lower()
    return re.sub(r'[^a-zà-ÿ0-9]+', ' ', s).strip()

corpus = _norm(' '.join(t['html'] for t in tables))
cwords = set(corpus.split())
rescue = {}
for ln in dropped_tab:
    k = _norm(ln['text'])
    if len(k) < 6:
        continue
    words = k.split()
    if not words:
        continue
    overlap = sum(1 for w in words if w in cwords) / len(words)
    has4 = (len(words) >= 4 and
            any(' '.join(words[i:i+4]) in corpus
                for i in range(len(words) - 3)))
    if overlap >= 0.65 or has4:
        continue
    rescue.setdefault(ln['key'][:2], []).append(ln)
for ls in rescue.values():
    ls.sort(key=lambda l: (l['bbox'][1], l['bbox'][0]))
    x0 = min(l['bbox'][0] for l in ls); y0 = min(l['bbox'][1] for l in ls)
    x1 = max(l['bbox'][2] for l in ls); y1 = max(l['bbox'][3] for l in ls)
    text = re.sub(r'\s+', ' ', ' '.join(l['text'] for l in ls)).strip()
    if text:
        body_paras.append({'bbox': (x0, y0, x1, y1), 'text': text})

for b in body_paras:
    items.append((b['bbox'][1], 2, 'txt', b, b['bbox'][0], b['bbox'][2]))
items.sort(key=lambda it: (it[0], it[1]))

# ─── Colunas: vale vertical limpo => le coluna por coluna ────────
# (paginas em 2 colunas: sem isso os paragrafos se intercalam por y)
try:
    from PIL import Image as _PILImg
    _w = _PILImg.open(img_path).size[0]
except Exception:
    _w = 0
if _w:
    _lo, _hi = int(_w * 0.22), int(_w * 0.78)
    _cov = [(it[4], it[5]) for it in items]
    def _covered(x):
        return any(a <= x <= b for a, b in _cov)
    _best_gap = 0; _best_mid = None; _run = None
    _x = _lo
    while _x <= _hi:
        if _covered(_x):
            if _run is not None:
                _g = _x - _run
                if _g > _best_gap:
                    _best_gap, _best_mid = _g, (_run + _x) / 2
                _run = None
        elif _run is None:
            _run = _x
        _x += 4
    if _run is not None:
        _g = _hi - _run
        if _g > _best_gap:
            _best_gap, _best_mid = _g, (_run + _hi) / 2
    if (_best_gap >= max(30, _w * 0.015) and _best_mid
            and len(items) >= 6):
        _L = [it for it in items if (it[4] + it[5]) / 2 < _best_mid]
        _R = [it for it in items if (it[4] + it[5]) / 2 >= _best_mid]
        if len(_L) >= 3 and len(_R) >= 3:
            items = (sorted(_L, key=lambda it: (it[0], it[1])) +
                     sorted(_R, key=lambda it: (it[0], it[1])))

# ─── Imagem completa em base64 ──────────────────────────────────
with open(img_path, 'rb') as f:
    full_b64 = base64.b64encode(f.read()).decode()

# ─── Setas de navegacao: prev/next + imagens embebed ──────────
import glob as _glob
pages = [p for p in os.environ.get('PAGES_LIST', '').splitlines() if p]
prev_pg = next_pg = ''
try:
    _i = pages.index(nome)
    if _i > 0:
        prev_pg = pages[_i - 1]
    if _i + 1 < len(pages):
        next_pg = pages[_i + 1]
except ValueError:
    pass

def _find_arrow(pats):
    for d in os.environ.get('ARROW_DIRS', '').split(':'):
        if not d:
            continue
        for pat in pats:
            m = sorted(_glob.glob(os.path.join(d, pat)))
            if m:
                return m[0]
    return None

def _arrow_uri(path, fallback):
    if not path:
        return fallback
    ext = os.path.splitext(path)[1].lower()
    mime = {'png': 'image/png', 'jpg': 'image/jpeg', 'jpeg': 'image/jpeg',
            'gif': 'image/gif', 'webp': 'image/webp', 'svg': 'image/svg+xml'}.get(ext[1:], 'image/png')
    with open(path, 'rb') as f:
        return 'data:%s;base64,%s' % (mime, base64.b64encode(f.read()).decode())

def _chev(points, color):
    svg = ('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" '
           'fill="none" stroke="%s" stroke-width="3" stroke-linecap="round" '
           'stroke-linejoin="round"><polyline points="%s"/></svg>' % (color, points))
    return 'data:image/svg+xml;base64,' + base64.b64encode(svg.encode()).decode()

arrow_l = _arrow_uri(_find_arrow(['setas-esq.*', 'seta-esq.*', 'setas_esq.*']),
                     _chev('15 18 9 12 15 6', '#444'))
arrow_r = _arrow_uri(_find_arrow(['setas-dir.*', 'seta-dir.*', 'setas_dir.*']),
                     _chev('9 18 15 12 9 6', '#444'))

# ─── HTML ───────────────────────────────────────────────────────
html_out = []
html_out.append('<!DOCTYPE html><html lang="pt-BR"><head>')
html_out.append('<meta charset="UTF-8">')
html_out.append('<meta name="viewport" content="width=device-width, initial-scale=1">')
html_out.append(f'<title>{htmlmod.escape(nome)}</title>')
html_out.append('<style>')
html_out.append('  * { margin:0; padding:0; box-sizing:border-box; }')
html_out.append('  body { font-family:Georgia,"Times New Roman",serif;')
html_out.append('    max-width:900px; margin:30px auto; padding:20px;')
html_out.append('    background:#f5f5f0; color:#1a1a1a; line-height:1.7; }')
html_out.append('  .page { background:#fff; padding:40px 50px;')
html_out.append('    box-shadow:0 1px 6px rgba(0,0,0,.12); border-radius:3px;')
html_out.append('    position:relative; }')
html_out.append('  .page-img { display:block; max-width:100%; height:auto;')
html_out.append('    margin:0 auto 30px; }')
html_out.append('  h1 { font-size:1.6em; margin:1.5em 0 .6em; font-weight:700;')
html_out.append('       letter-spacing:.02em; color:#222; }')
html_out.append('  h2 { font-size:1.15em; margin:1.2em 0 .4em; font-weight:600;')
html_out.append('       color:#333; border-left:3px solid #ccc; padding-left:.6em; }')
html_out.append('  p { margin:.7em 0; text-align:justify; }')
html_out.append('  .footer { margin-top:2.5em; padding-top:1.2em;')
html_out.append('    border-top:1px solid #ddd; font-size:.88em; color:#666; }')
html_out.append('  table { border-collapse:collapse; margin:1em auto;')
html_out.append('    font-size:.9em; max-width:100%; }')
html_out.append('  th, td { border:1px solid #888; padding:4px 12px;')
html_out.append('    text-align:left; vertical-align:top; }')
html_out.append('  th { background:#eee; }')
html_out.append('')
html_out.append('  /* Setas de navegacao entre paginas */')
html_out.append('  .pg-nav { position:fixed; top:50%;')
html_out.append('    transform:translateY(-50%); width:64px; height:64px;')
html_out.append('    z-index:9990; opacity:.5; cursor:pointer;')
html_out.append('    transition:opacity .15s;')
html_out.append('    filter:drop-shadow(0 2px 4px rgba(0,0,0,.25)); }')
html_out.append('  .pg-nav:hover { opacity:.95; }')
html_out.append('  .pg-nav img { width:100%; height:100%; display:block; }')
html_out.append('  .pg-prev { left:max(12px, calc(50% - 510px)); }')
html_out.append('  .pg-next { right:max(12px, calc(50% - 510px)); }')
html_out.append('</style>')
html_out.append('</head><body><div class="page">')

if prev_pg:
    html_out.append(f'<a class="pg-nav pg-prev" href="{htmlmod.escape(prev_pg)}.html" onclick="return navGo(this,-1)"><img src="{arrow_l}" alt="Pagina anterior"></a>')
if next_pg:
    html_out.append(f'<a class="pg-nav pg-next" href="{htmlmod.escape(next_pg)}.html" onclick="return navGo(this,1)"><img src="{arrow_r}" alt="Proxima pagina"></a>')

_ext = os.path.splitext(img_path)[1].lower().lstrip('.')
_mime = {'jpg': 'image/jpeg', 'jpeg': 'image/jpeg', 'png': 'image/png',
         'gif': 'image/gif', 'bmp': 'image/bmp', 'webp': 'image/webp',
         'tif': 'image/tiff', 'tiff': 'image/tiff'}.get(_ext, 'image/jpeg')
full_data = 'data:%s;base64,%s' % (_mime, full_b64)
html_out.append(f'<img class="page-img" src="{full_data}" alt="{htmlmod.escape(nome)}">')

for _, _, kind, ref, _, _ in items:
    if kind == 'tab':
        html_out.append(ref['html'])
    elif kind == 'txt':
        t = ref['text']
        if t.isupper() and 3 < len(t) < 60 and re.search(r'[A-ZÀ-Ý]', t):
            html_out.append(f'<h2>{htmlmod.escape(t)}</h2>')
        else:
            html_out.append(f'<p>{htmlmod.escape(t)}</p>')

if footer_paras:
    html_out.append('<div class="footer">')
    for b in footer_paras:
        html_out.append(f'<p>{htmlmod.escape(b["text"])}</p>')
    html_out.append('</div>')

html_out.append('</div>')
html_out.append('''<script>
function navGo(a,dir){
  var pages=document.querySelectorAll('.page'),
      cur=a.closest('.page'),
      i=cur?[].indexOf.call(pages,cur):-1,
      t=i>=0?pages[i+dir]:null;
  if(t){t.scrollIntoView({behavior:'smooth',block:'start'});return false;}
  return true;
}
document.addEventListener('keydown',function(e){
  var sel=e.key==='ArrowLeft'?'.pg-prev':e.key==='ArrowRight'?'.pg-next':null;
  if(sel){var a=document.querySelector(sel);if(a){e.preventDefault();a.click();}}
});
</script>''')
html_out.append('</body></html>')
sys.stdout.write('\n'.join(html_out))
PYEOF

    if [ ! -s "$out" ]; then
      echo "  ERRO: falha ao gerar HTML (saida vazia)" >&2
      rm -f "$out"
      rm -f "/tmp/ocr_ai_$$.tsv" "/tmp/ocr_ai_$$.txt" /tmp/tab_$$_*.jpg /tmp/tabhtml_$$_* /tmp/tabs_$$.json
      continue
    fi

    rm -f "/tmp/ocr_ai_$$.tsv" "/tmp/ocr_ai_$$.txt" /tmp/tab_$$_*.jpg /tmp/tabhtml_$$_* /tmp/tabs_$$.json

    # Pagina e figuras ja estao embebidas no HTML: remove os arquivos
    # de imagem (OCR_KEEP_IMAGES=1 mantem os originais)
    if [ -z "${OCR_KEEP_IMAGES:-}" ]; then
      rm -f "$img" "${base}"_fig*.jpg
    fi

    echo "  -> $(basename "$out")"
    ((ok++))
  done
done

echo "Concluido: $ok/$total"