package ui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	osuser "os/user"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"stahc/internal/mesh"
)

// notifier avisa o usuário desktop sobre mensagens recebidas quando
// nenhuma página da UI está apta a exibir o aviso (janela de chat
// fechada / nenhum cliente SSE conectado). Páginas com a janela
// aberta mas desfocada/minimizada chamam /api/notify; o dedup por
// conversa evita aviso duplo entre os dois caminhos.
type notifier struct {
	srv  *mesh.Server
	bus  *eventBus
	myIP string

	mu     sync.Mutex
	last   map[string]time.Time
	sendFn func(title, body string)
}

func newNotifier(srv *mesh.Server, bus *eventBus, myIP string) *notifier {
	n := &notifier{
		srv:  srv,
		bus:  bus,
		myIP: myIP,
		last: map[string]time.Time{},
	}
	n.sendFn = n.sendDesktop
	return n
}

// incoming é chamado pelo hook do chat a cada mensagem recebida da
// malha (não é chamado para o que enviamos).
func (n *notifier) incoming(ev mesh.ChatEvent) {
	if ev.Typing || ev.Texto == "" || ev.De == n.myIP {
		return
	}
	conv := ev.De
	title := paneTitle(n.srv, ev.De)
	if ev.Grupo != "" {
		conv = "grupo:" + ev.Grupo
		title = ev.Grupo + " · " + paneTitle(n.srv, ev.De)
	}
	if n.bus.claimed(conv) {
		return
	}
	n.alert(conv, title, ev.Texto)
}

// alert dispara um aviso desktop com dedup de 3s por conversa:
// mensagens em rajada viram um aviso só e os caminhos servidor/página
// não duplicam o mesmo evento.
func (n *notifier) alert(conv, title, body string) {
	if conv == "" {
		conv = title
	}
	n.mu.Lock()
	if len(n.last) > 256 {
		for k, t := range n.last {
			if time.Since(t) >= 3*time.Second {
				delete(n.last, k)
			}
		}
	}
	if t, ok := n.last[conv]; ok && time.Since(t) < 3*time.Second {
		n.mu.Unlock()
		return
	}
	n.last[conv] = time.Now()
	n.mu.Unlock()
	n.sendFn(title, body)
}

// sendDesktop envia notify-send para todos os buses de sessão do
// usuário desktop (o canônico /run/user/<uid>/bus e os sockets
// privados /tmp/dbus-* — sessões xrdp usam dbus-run-session) e toca
// o som "message" uma vez. Assíncrono: um bus preso não atrasa a UI.
func (n *notifier) sendDesktop(title, body string) {
	if title == "" {
		title = "stahc"
	}
	body = truncateRunes(body, 200)
	go func() {
		uid, home, username := desktopNotifyIdentity()
		base := desktopEnv(uid, home)
		for _, busAddr := range sessionBuses(uid) {
			argv := []string{"notify-send", "-a", "stahc", "-t", "8000", "--", title}
			if body != "" {
				argv = append(argv, body)
			}
			runDesktop(username, replaceBus(base, busAddr), argv...)
		}
		playMessageSound(username, base)
	}()
}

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

// playMessageSound toca o evento "message" do tema de sons
// freedesktop (o event-sounds do Cinnamon está desligado — o som é
// nosso). Uma vez por aviso, depois do notify-send.
func playMessageSound(username string, envArgs []string) {
	if p, err := exec.LookPath("canberra-gtk-play"); err == nil {
		runDesktop(username, envArgs, p, "-f", "message")
		return
	}
	if p, err := exec.LookPath("paplay"); err == nil {
		runDesktop(username, envArgs, p,
			"/usr/share/sounds/freedesktop/stereo/message.oga")
	}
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

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
