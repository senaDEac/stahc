#!/bin/bash
# ocr-md.sh — Converte imagens em Markdown via OCR
# Modos: raw | tidy | hocr | all
# Repo: /mnt/usuarios/UnoServer/scripts/bin/

DIR="${1:-.}"
DIR="${DIR%/}"
MODE="${2:-all}"
LANG="por+eng"

show_help() {
  cat <<EOF
Uso: ocr-md.sh [diretorio] [modo]
  Diretorio padrao: atual
  Modos:
    raw   — OCR cru direto do Tesseract
    tidy  — OCR com pos-processamento (titulos, paragrafos)
    hocr  — OCR via HOCR + html2text (preserva estrutura)
    all   — Executa todos os modos para comparacao (padrao)
EOF
  exit 0
}

[ "$1" = "-h" ] && show_help

if ! command -v tesseract &>/dev/null; then
  echo "Erro: tesseract nao instalado" >&2; exit 1
fi

shopt -s nullglob nocaseglob

# ─── Modo RAW ──────────────────────────────────────────
ocr_raw() {
  local img="$1" out="$2"
  tesseract "$img" "/tmp/ocr_raw_$$" -l "$LANG" 2>/dev/null
  if [ -f "/tmp/ocr_raw_$$.txt" ]; then
    echo "# RAW: $(basename "$img")" > "$out"
    echo "" >> "$out"
    cat "/tmp/ocr_raw_$$.txt" >> "$out"
    rm -f "/tmp/ocr_raw_$$.txt"
    return 0
  fi
  return 1
}

# ─── Modo TIDY ─────────────────────────────────────────
ocr_tidy() {
  local img="$1" out="$2"
  tesseract "$img" "/tmp/ocr_tidy_$$" -l "$LANG" 2>/dev/null
  if [ ! -f "/tmp/ocr_tidy_$$.txt" ]; then return 1; fi

  echo "# $(basename "$img")" > "$out"
  echo "" >> "$out"

  local in_paragraph=0
  while IFS= read -r line; do
    line="${line#"${line%%[![:space:]]*}"}"
    line="${line%"${line##*[![:space:]]}"}"
    [ -z "$line" ] && continue

    # Filtra lixo: >50% caracteres especiais
    special=$(echo "$line" | sed 's/[a-zA-Z0-9À-ÿáàãâéêíóôõúçüÁÀÃÂÉÊÍÓÔÕÚÇÜ[:space:][:punct:]]//g' | wc -c)
    total=$(echo "$line" | wc -c)
    [ "$total" -gt 0 ] && [ "$((special * 2))" -gt "$total" ] && continue

    # Titulos: linhas curtas em CAPS
    if [ "${#line}" -lt 50 ] && [ "$line" = "${line^^}" ] && echo "$line" | grep -qP '[A-ZÀ-Ý]{3,}'; then
      [ "$in_paragraph" -eq 1 ] && echo "" >> "$out" && in_paragraph=0
      echo "## $line" >> "$out"
      echo "" >> "$out"
      continue
    fi

    # Numeracao: "1. TEXTO" → "1. **TEXTO**"
    if echo "$line" | grep -qP '^\d+[\.\)]\s+[A-ZÀ-Ý]'; then
      [ "$in_paragraph" -eq 1 ] && echo "" >> "$out" && in_paragraph=0
      echo "$line" >> "$out"
      continue
    fi

    # Paragrafo normal
    if [ "$in_paragraph" -eq 1 ]; then
      printf " %s" "$line" >> "$out"
    else
      echo -n "$line" >> "$out"
      in_paragraph=1
    fi
  done < "/tmp/ocr_tidy_$$.txt"

  [ "$in_paragraph" -eq 1 ] && echo "" >> "$out"
  rm -f "/tmp/ocr_tidy_$$.txt"
  return 0
}

# ─── Modo HOCR ─────────────────────────────────────────
ocr_hocr() {
  local img="$1" out="$2"

  if ! command -v html2text &>/dev/null; then
    echo "  AVISO: html2text nao encontrado, pulando modo hocr" >&2
    return 1
  fi

  tesseract "$img" "/tmp/ocr_hocr_$$" -l "$LANG" hocr 2>/dev/null
  if [ ! -f "/tmp/ocr_hocr_$$.hocr" ]; then return 1; fi

  echo "# HOCR: $(basename "$img")" > "$out"
  echo "" >> "$out"

  # Extrai texto com <p> e <strong> do HOCR, converte pra md
  python3 -c "
import html.parser, sys

class P(html.parser.HTMLParser):
    def __init__(self):
        super().__init__()
        self.text = []
        self.in_p = False
        self.bold = False
        self.skip = 0
    def handle_starttag(self, tag, attrs):
        if tag == 'p':
            self.in_p = True
            self.text.append('\n\n')
        elif tag in ('strong', 'b'):
            self.bold = True
            self.text.append('**')
        elif tag in ('em', 'i'):
            self.text.append('_')
        elif tag in ('script', 'style'):
            self.skip += 1
    def handle_endtag(self, tag):
        if tag == 'p':
            self.in_p = False
        elif tag in ('strong', 'b'):
            self.bold = False
            self.text.append('**')
        elif tag in ('em', 'i'):
            self.text.append('_')
        elif tag in ('script', 'style'):
            self.skip -= 1
    def handle_data(self, data):
        if self.skip: return
        self.text.append(data.strip() if self.in_p else data)

with open('/tmp/ocr_hocr_$$.hocr') as f:
    content = f.read()
p = P()
p.feed(content)
result = ''.join(p.text).strip()
# Colapsa multiplas quebras
import re
result = re.sub(r'\n{3,}', '\n\n', result)
sys.stdout.write(result)
" 2>/dev/null >> "$out"

  rm -f "/tmp/ocr_hocr_$$.hocr"
  return 0
}

# ─── Processar imagens ────────────────────────────────
process() {
  local img="$1" base out ok=1

  base="${img%.*}"
  echo "── $(basename "$img") ──"

  case "$MODE" in
    raw)
      out="${base}.raw.md"
      ocr_raw "$img" "$out" && echo "  -> raw OK" || { echo "  -> raw FAIL" >&2; ok=0; }
      ;;
    tidy)
      out="${base}.md"
      rm -f "$out" 2>/dev/null
      ocr_tidy "$img" "$out" && echo "  -> tidy OK" || { echo "  -> tidy FAIL" >&2; ok=0; }
      ;;
    hocr)
      out="${base}.hocr.md"
      ocr_hocr "$img" "$out" && echo "  -> hocr OK" || { echo "  -> hocr FAIL" >&2; ok=0; }
      ;;
    all)
      out="${base}.raw.md"
      ocr_raw "$img" "$out" && echo "  [raw]  $(basename "$out")" || echo "  [raw]  FAIL"
      out="${base}.md"
      ocr_tidy "$img" "$out" && echo "  [tidy] $(basename "$out")" || echo "  [tidy] FAIL"
      out="${base}.hocr.md"
      ocr_hocr "$img" "$out" && echo "  [hocr] $(basename "$out")" || echo "  [hocr] FAIL"
      ;;
  esac
}

for ext in jpg jpeg png tiff tif bmp; do
  for img in "$DIR"/*."$ext"; do
    [ -f "$img" ] && process "$img"
  done
done

echo "── Concluido ──"