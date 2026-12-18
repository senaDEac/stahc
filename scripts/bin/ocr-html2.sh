
#!/bin/bash
# ocr-html.sh - Converte todas as imagens do diretorio em HTML
# Cada HTML inclui a imagem original e o texto reconhecido pelo OCR.

DIR="${1:-.}"
LANG="por+eng"

show_help() {
    echo "Uso: ocr-html.sh [diretorio]"
    exit 0
}

[ "${1:-}" = "-h" ] && show_help

if ! command -v tesseract >/dev/null 2>&1; then
    echo "ERRO: tesseract nao instalado." >&2
    exit 1
fi

if ! command -v python3 >/dev/null 2>&1; then
    echo "ERRO: python3 nao instalado." >&2
    exit 1
fi

if [ ! -d "$DIR" ]; then
    echo "ERRO: diretorio inexistente: $DIR" >&2
    exit 1
fi

DIR="$(cd "$DIR" && pwd)" || exit 1

shopt -s nullglob nocaseglob

total=0
ok=0
falhas=0

for ext in jpg jpeg png tiff tif bmp; do
    for img in "$DIR"/*."$ext"; do
        [ -f "$img" ] || continue

        total=$((total + 1))
        base="${img%.*}"
        out="${base}.html"

        echo "[$total] OCR: $(basename "$img")"

        tmp="$(mktemp -d)" || {
            echo "ERRO: nao foi possivel criar diretorio temporario."
            exit 1
        }

        if ! tesseract "$img" "$tmp/ocr" -l "$LANG" hocr; then
            echo "ERRO: falha no Tesseract."
            rm -rf "$tmp"
            falhas=$((falhas + 1))
            continue
        fi

        if [ ! -s "$tmp/ocr.hocr" ]; then
            echo "ERRO: arquivo HOCR vazio ou inexistente."
            rm -rf "$tmp"
            falhas=$((falhas + 1))
            continue
        fi

        if ! python3 - "$img" "$tmp/ocr.hocr" "$tmp/resultado.html" <<'PY'
import sys
import os
import re
import html
import base64
import mimetypes
from html.parser import HTMLParser

imagem, hocr, destino = sys.argv[1:4]

# Le a imagem e incorpora seus bytes no HTML.
with open(imagem, "rb") as f:
    dados = f.read()

mime = mimetypes.guess_type(imagem)[0] or "application/octet-stream"

# Converte TIFF para PNG quando Pillow estiver disponivel.
if mime in ("image/tiff", "image/bmp"):
    try:
        from PIL import Image
        import io

        im = Image.open(io.BytesIO(dados))
        im.seek(0)
        buf = io.BytesIO()
        im.save(buf, format="PNG")
        dados = buf.getvalue()
        mime = "image/png"
    except ImportError:
        if mime == "image/tiff":
            raise RuntimeError(
                "Instale Pillow para incorporar imagens TIFF: "
                "python3 -m pip install Pillow"
            )

uri = "data:" + mime + ";base64," + base64.b64encode(dados).decode("ascii")

class OCRParser(HTMLParser):
    def __init__(self):
        super().__init__()
        self.paragrafos = []
        self.atual = []
        self.nivel = 0

    def handle_starttag(self, tag, attrs):
        attrs = dict(attrs)
        classes = attrs.get("class", "").split()

        if tag == "p" and "ocr_par" in classes:
            self.nivel += 1
            if self.nivel == 1:
                self.atual = []

    def handle_endtag(self, tag):
        if tag == "p" and self.nivel:
            self.nivel -= 1
            if self.nivel == 0:
                texto = re.sub(r"\s+", " ", "".join(self.atual)).strip()
                if texto:
                    self.paragrafos.append(texto)

    def handle_data(self, data):
        if self.nivel:
            self.atual.append(data)

parser = OCRParser()

with open(hocr, encoding="utf-8", errors="replace") as f:
    parser.feed(f.read())

# Recupera texto mesmo quando o HOCR nao possui ocr_par.
if not parser.paragrafos:
    class Fallback(HTMLParser):
        def __init__(self):
            super().__init__()
            self.textos = []

        def handle_starttag(self, tag, attrs):
            if tag == "br":
                self.textos.append("\n")

        def handle_data(self, data):
            self.textos.append(data)

    fallback = Fallback()
    with open(hocr, encoding="utf-8", errors="replace") as f:
        fallback.feed(f.read())

    texto = re.sub(r"[ \t]+", " ", "".join(fallback.textos))
    paragrafos = [p.strip() for p in texto.splitlines() if p.strip()]
else:
    paragrafos = parser.paragrafos

titulo = html.escape(os.path.basename(imagem))

partes = [
    "<!doctype html>",
    '<html lang="pt-BR"><head>',
    '<meta charset="UTF-8">',
    '<meta name="viewport" content="width=device-width, initial-scale=1">',
    f"<title>{titulo}</title>",
    """<style>
*{box-sizing:border-box}
body{font-family:Arial,sans-serif;background:#eee;color:#222;
max-width:1000px;margin:25px auto;padding:15px;line-height:1.7}
main{background:white;padding:25px;border-radius:8px}
img{display:block;max-width:100%;height:auto;margin:0 auto 25px;
cursor:zoom-in}
p{text-align:justify;white-space:normal;margin:12px 0}
#zoom{display:none;position:fixed;inset:0;background:#111e;
justify-content:center;align-items:center;padding:15px;cursor:zoom-out}
#zoom img{max-width:96vw;max-height:96vh;object-fit:contain}
#zoom:target{display:flex}
@media(max-width:600px){main{padding:12px}body{margin:0;padding:8px}}
</style></head><body><main>""",
    f'<a href="#zoom"><img src="{uri}" alt="Imagem original"></a>',
    f'<a id="zoom" href="#"><img src="{uri}" alt="Imagem ampliada"></a>',
    f"<h1>{titulo}</h1>",
]

if paragrafos:
    for p in paragrafos:
        partes.append(f"<p>{html.escape(p)}</p>")
else:
    partes.append("<p>Nenhum texto reconhecido pelo OCR.</p>")

partes.extend(["</main></body></html>"])

with open(destino, "w", encoding="utf-8") as f:
    f.write("\n".join(partes))
PY
        then
            echo "ERRO: falha ao gerar HTML."
            rm -rf "$tmp"
            falhas=$((falhas + 1))
            continue
        fi

        if [ ! -s "$tmp/resultado.html" ]; then
            echo "ERRO: HTML vazio."
            rm -rf "$tmp"
            falhas=$((falhas + 1))
            continue
        fi

        if mv -f "$tmp/resultado.html" "$out"; then
            echo "  OK: $out"
            ok=$((ok + 1))
        else
            echo "ERRO: nao foi possivel salvar $out"
            falhas=$((falhas + 1))
        fi

        rm -rf "$tmp"
    done
done

if [ "$total" -eq 0 ]; then
    echo "Nenhuma imagem encontrada em: $DIR"
else
    echo "Concluido: $ok/$total; falhas: $falhas"
fi
