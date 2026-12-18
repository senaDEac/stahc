//go:build linux && !android

package ui

import (
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
)

// Shell de janelas da UI: um processo GTK3+WebKit2 (python3) que
// sincroniza as janelas com /api/ui/panes — uma janela de contatos e
// uma janela flutuante por chat, como a janela Video do sfrega.
// Fechar uma janela faz o shell avisar /api/ui/closed.

//go:embed shell.py
var shellPY string

var wvCheck struct {
	once sync.Once
	ok   bool
}

func webviewAvailable() bool {
	wvCheck.once.Do(func() {
		if _, err := exec.LookPath("python3"); err != nil {
			return
		}
		wvCheck.ok = exec.Command("python3", "-c",
			`import gi; gi.require_version("Gtk","3.0"); gi.require_version("WebKit2","4.1"); from gi.repository import Gtk, WebKit2`,
		).Run() == nil
	})
	return wvCheck.ok
}

// startShell sobe o shell GTK apontando para a API local (apiBase,
// ex.: http://127.0.0.1:38305). Retorna false sem python3/GTK/WebKit —
// o chamador cai no fallback (abrir navegador).
func startShell(apiBase string) bool {
	if !webviewAvailable() {
		return false
	}
	script := filepath.Join(os.TempDir(), fmt.Sprintf("stahc-shell-%d.py", os.Getuid()))
	if err := os.WriteFile(script, []byte(shellPY), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "ui web: shell script: %v\n", err)
		return false
	}
	// Shells de nós anteriores ficam órfãos na troca de processo e
	// reconectam na API nova, abrindo as mesmas janelas em dobro —
	// derruba qualquer shell stahc prévio antes de subir o novo.
	_ = exec.Command("pkill", "-f", "python3 /tmp/stahc-shell-").Run()
	var cmd *exec.Cmd
	if os.Geteuid() == 0 {
		if name, uid, home := desktopSession(); name != "" {
			cmd = asDesktopUser(name, uid, home, "python3", script, apiBase)
		}
	}
	if cmd == nil {
		cmd = exec.Command("python3", script, apiBase)
	}
	cmd.Stdout = nil
	cmd.Stderr = nil
	logOut, _ := os.Create(filepath.Join(os.TempDir(), "stahc-shell-out.log"))
	logErr, _ := os.Create(filepath.Join(os.TempDir(), "stahc-shell-err.log"))
	cmd.Stdout = logOut
	cmd.Stderr = logErr
	if err := cmd.Start(); err != nil {
		return false
	}
	fmt.Fprintf(os.Stderr, "ui shell: %s\n", apiBase)
	go func() { _ = cmd.Wait() }()
	return true
}
