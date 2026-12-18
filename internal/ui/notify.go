package ui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	osuser "os/user"
	"path/filepath"
	"strings"
	"time"
)

// Helpers de sessão desktop compartilhados pelo toast (toast.go) e
// pelo notifyUIURL (webui.go): identificar uid/home do usuário da
// sessão gráfica, listar os buses D-Bus dela e rodar comandos como
// esse usuário via runuser/sudo.
//
// A notificação desktop de mensagens (notify-send) foi removida em
// 18/dez/2026: o aviso de nova mensagem é o toast nativo persistente
// (message.html via paneManager), que abre o chat ao ser clicado.

// desktopNotifyIdentity devolve uid/home/usuário da sessão desktop.
// Root notifica a sessão gráfica do usuário (roda como ele via
// runuser); processo normal notifica a própria sessão.
func desktopNotifyIdentity() (uid, home, username string) {
	if os.Geteuid() == 0 {
		if name, u, h := desktopSession(); name != "" {
			return u, h, name
		}
		return fmt.Sprint(os.Getuid()), "", ""
	}
	if u, err := osuser.Current(); err == nil {
		return u.Uid, u.HomeDir, ""
	}
	return fmt.Sprint(os.Getuid()), "", ""
}

// sessionBuses lista os endereços D-Bus de sessão do usuário: o bus
// canônico e sockets privados em /tmp/dbus-* do dono (o uid é
// conferido para não notificar a sessão de outro usuário).
func sessionBuses(uid string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		if p == "" || seen[p] {
			return
		}
		if _, err := os.Stat(p); err != nil {
			return
		}
		seen[p] = true
		out = append(out, "unix:path="+p)
	}
	add("/run/user/" + uid + "/bus")
	if matches, err := filepath.Glob("/tmp/dbus-*"); err == nil {
		for _, p := range matches {
			if fi, err := os.Stat(p); err != nil || fi.Mode()&os.ModeSocket == 0 {
				continue
			}
			if owner := fileOwnerUID(p); owner != "" && owner != uid {
				continue
			}
			add(p)
		}
	}
	return out
}

// replaceBus troca DBUS_SESSION_BUS_ADDRESS no ambiente base.
func replaceBus(envBase []string, busAddr string) []string {
	out := make([]string, len(envBase))
	copy(out, envBase)
	for i, e := range out {
		if strings.HasPrefix(e, "DBUS_SESSION_BUS_ADDRESS=") {
			out[i] = "DBUS_SESSION_BUS_ADDRESS=" + busAddr
			return out
		}
	}
	return append(out, "DBUS_SESSION_BUS_ADDRESS="+busAddr)
}

// runDesktop roda argv... com envArgs no ambiente, como o usuário do
// desktop quando há (runuser, fallback sudo -n); sem usuário, no
// processo atual. Timeout de 5s em qualquer caso.
func runDesktop(username string, envArgs []string, argv ...string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if username != "" {
		if _, err := exec.LookPath("runuser"); err == nil {
			full := append([]string{"-u", username, "--", "env"}, envArgs...)
			full = append(full, argv...)
			_ = exec.CommandContext(ctx, "runuser", full...).Run()
			return
		}
		if _, err := exec.LookPath("sudo"); err == nil {
			full := append([]string{"-n", "-u", username, "env"}, envArgs...)
			full = append(full, argv...)
			_ = exec.CommandContext(ctx, "sudo", full...).Run()
			return
		}
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), envArgs...)
	_ = cmd.Run()
}

// normalizeConv aceita a chave de conversa usada pelas páginas (ip ou
// "grupo:<nome>"; o index pode mandar "g:<nome>") e normaliza para o
// formato do resto do sistema.
func normalizeConv(conv string) string {
	if conv == "" || strings.HasPrefix(conv, "grupo:") {
		return conv
	}
	if strings.HasPrefix(conv, "g:") {
		return "grupo:" + conv[2:]
	}
	return conv
}
