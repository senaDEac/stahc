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

// Janela webview da UI local: GTK3 + WebKit2 via python3 (mesma
// abordagem do sfrega p/ IPTV). O nó continua headless — fechar a
// janela não derruba o processo.

//go:embed webview.py
var webviewPY string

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

// openWebView sobe a janela webview apontando para a UI local.
// Retorna false quando não há python3/GTK/WebKit — o chamador cai
// no fallback (abrir navegador).
func openWebView(url string) bool {
	if !webviewAvailable() {
		return false
	}
	script := filepath.Join(os.TempDir(), fmt.Sprintf("stahc-webview-%d.py", os.Getuid()))
	if err := os.WriteFile(script, []byte(webviewPY), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "ui web: webview script: %v\n", err)
		return false
	}
	var cmd *exec.Cmd
	if os.Geteuid() == 0 {
		if name, uid, home := desktopSession(); name != "" {
			cmd = asDesktopUser(name, uid, home, "python3", script, url)
		}
	}
	if cmd == nil {
		cmd = exec.Command("python3", script, url)
	}
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return false
	}
	fmt.Fprintf(os.Stderr, "ui webview: %s\n", url)
	go func() { _ = cmd.Wait() }()
	return true
}
