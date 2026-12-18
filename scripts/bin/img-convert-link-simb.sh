#!/bin/bash
# conv-link-sim.sh
# Percorre a árvore de diretórios e substitui todos os links simbólicos
# pelos arquivos reais (imagens) para os quais apontavam.

# Verifica se o diretório foi fornecido como argumento
if [ $# -eq 0 ]; then
    DIR="."
else
    DIR="$1"
fi

# Verifica se o diretório existe
if [ ! -d "$DIR" ]; then
    echo "Erro: Diretório '$DIR' não encontrado!"
    exit 1
fi

echo "Percorrendo diretório: $DIR"

# Contadores
total_links=0
convertidos=0
com_erro=0
img_padrao_svg="/home/sena/.icons/00-img-library/broken-link.svg"
img_padrao_png="/home/sena/.icons/00-img-library/broken-link.png"

# Verifica se as imagens padrão existem
if [ ! -f "$img_padrao_svg" ]; then
    echo "Aviso: Imagem padrão SVG não encontrada: $img_padrao_svg"
fi
if [ ! -f "$img_padrao_png" ]; then
    echo "Aviso: Imagem padrão PNG não encontrada: $img_padrao_png"
fi

# Percorre todos os links simbólicos no diretório e subdiretórios
while IFS= read -r -d '' link; do
    # Obtém o alvo do link simbólico
    alvo=$(readlink -f "$link")

    # Verifica se o alvo existe
    if [ -e "$alvo" ]; then
        echo "Convertendo: $link -> $alvo"

        # Remove o link simbólico e copia o arquivo real
        rm "$link" && cp -a "$alvo" "$link"

        if [ $? -eq 0 ]; then
            convertidos=$((convertidos + 1))
        else
            echo "Erro ao converter: $link"
            com_erro=$((com_erro + 1))
        fi
    else
        echo "Link quebrado: $link (apontava para $alvo)"

        # Verifica se o link apontava para .png e se o .svg correspondente existe
        if [[ "$alvo" == *.png ]]; then
            svg_correspondente="${alvo%.png}.svg"

            if [ -f "$svg_correspondente" ]; then
                echo "  SVG correspondente encontrado: $svg_correspondente"
                rm "$link" && cp -a "$svg_correspondente" "$link"

                if [ $? -eq 0 ]; then
                    convertidos=$((convertidos + 1))
                    echo "  Substituído com sucesso!"
                else
                    echo "  Erro ao substituir!"
                    com_erro=$((com_erro + 1))
                fi
            else
                echo "  Usando imagem padrão PNG: $img_padrao_png"
                rm "$link" && cp -a "$img_padrao_png" "$link"

                if [ $? -eq 0 ]; then
                    convertidos=$((convertidos + 1))
                    echo "  Substituído com sucesso!"
                else
                    echo "  Erro ao substituir!"
                    com_erro=$((com_erro + 1))
                fi
            fi
        elif [[ "$alvo" == *.svg ]]; then
            echo "  Usando imagem padrão SVG: $img_padrao_svg"
            rm "$link" && cp -a "$img_padrao_svg" "$link"

            if [ $? -eq 0 ]; then
                convertidos=$((convertidos + 1))
                echo "  Substituído com sucesso!"
            else
                echo "  Erro ao substituir!"
                com_erro=$((com_erro + 1))
            fi
        else
            # Para outros formatos, usa o padrão PNG
            echo "  Usando imagem padrão PNG: $img_padrao_png"
            rm "$link" && cp -a "$img_padrao_png" "$link"

            if [ $? -eq 0 ]; then
                convertidos=$((convertidos + 1))
                echo "  Substituído com sucesso!"
            else
                echo "  Erro ao substituir!"
                com_erro=$((com_erro + 1))
            fi
        fi
    fi

    total_links=$((total_links + 1))
done < <(find "$DIR" -type l -print0)

echo ""
echo "Resumo:"
echo "Total de links simbólicos encontrados: $total_links"
echo "Convertidos com sucesso: $convertidos"
echo "Erros: $com_erro"

exit 0
