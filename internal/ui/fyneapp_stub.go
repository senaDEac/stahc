//go:build !fyneui

package ui

import (
	"fmt"
	"os"

	"stahc/internal/mesh"
)

// RunChat é o stub sem a tag fyneui: o binário CLI não carrega o Fyne.
// Compile com -tags fyneui para a janela de chat.
func RunChat(_ *mesh.Server, _ string) {
	fmt.Fprintln(os.Stderr, "ui: janela indisponível — recompile com -tags fyneui")
}
