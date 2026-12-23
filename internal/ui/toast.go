package ui

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"stahc/internal/mesh"
)

// messageToastCooldown é o intervalo mínimo entre dois avisos de
// mensagem para a mesma conversa (3s para evitar rajadas).
const messageToastCooldown = 3 * time.Second

// registerToasts liga a transição offline→online de um contato da
// agenda ao banner "has just signed in": abre o pane /toast.html (o
// shell GTK o desenha sem moldura, erguendo-se pouco acima do relógio)
// e toca o som uh-oh. Só a agenda — peers da malha que não são
// contatos não geram aviso (como no MSN).
func registerToasts(srv *mesh.Server, pm *paneManager) {
	var mu sync.Mutex
	var msgSeq atomic.Int64
	var onlineSeq atomic.Int64
	lastMsg := map[string]time.Time{}

	// Toast de "acabou de entrar" — id único por evento (como o de
	// mensagens): cada retorno ganha um card próprio empilhado, sem
	// dedup por pane aberto nem cooldown (o evento é raro e sempre
	// deve avisar).
	srv.SetPresenceHook(func(ip string) {
		// sem login na UI não há avisos: máquina "deslogada" não deve
		// empilhar toasts nem tocar som quando um contato volta online
		if !srv.UIAuthed() || !isContact(srv, ip) {
			return
		}
		id := fmt.Sprintf("toast:online:%s:%d", ip, onlineSeq.Add(1))
		name := paneTitle(srv, ip)
		pm.open(id, "/toast.html?id="+url.QueryEscape(id)+"&nome="+url.QueryEscape(name), name)
		playUhOh()
	})

	// Toast de mensagem recebida
	srv.SetMessageHook(func(ev mesh.ChatEvent) {
		if !srv.UIAuthed() || ev.Texto == "" || ev.De == "" {
			return
		}
		conv := ev.De
		if ev.Grupo != "" {
			conv = "grupo:" + ev.Grupo
		}
		mu.Lock()
		if t, ok := lastMsg[conv]; ok && time.Since(t) < messageToastCooldown {
			mu.Unlock()
			return
		}
		lastMsg[conv] = time.Now()
		mu.Unlock()
		// id único por mensagem: cada mensagem ganha um card próprio
		// (o shell empilha os toasts e os antigos sobem). O seq no id
		// preserva a ordem de chegada — o /api/ui/panes devolve map sem
		// ordem estável.
		id := fmt.Sprintf("toast:msg:%s:%d", conv, msgSeq.Add(1))
		name := paneTitle(srv, ev.De)
		pm.open(id, "/message.html?conv="+url.QueryEscape(conv)+
			"&pane="+url.QueryEscape(id)+"&nome="+url.QueryEscape(name), name)
		playUhOh()
	})
}

// isContact reports se ip está na agenda local.
func isContact(srv *mesh.Server, ip string) bool {
	for _, e := range srv.Contacts() {
		if contactIP(e) == ip {
			return true
		}
	}
	return false
}

// playUhOh toca o som do toast como o usuário da sessão desktop (mesmo
// caminho dos avisos do notify.go). O mp3 é embutido no binário e
// materializado em disco uma vez — paplay/gst não tocam de memória.
func playUhOh() {
	go func() {
		path, err := uhOhFile()
		if err != nil {
			return
		}
		uid, home, username := desktopNotifyIdentity()
		env := desktopEnv(uid, home)
		if p, err := exec.LookPath("paplay"); err == nil {
			runDesktop(username, env, p, path)
			return
		}
		if p, err := exec.LookPath("gst-launch-1.0"); err == nil {
			runDesktop(username, env, p, "playbin", "uri=file://"+path)
			return
		}
		if p, err := exec.LookPath("ffplay"); err == nil {
			runDesktop(username, env, p, "-nodisp", "-autoexit", path)
		}
	}()
}

var (
	uhOhOnce sync.Once
	uhOhPath string
	uhOhErr  error
)

func uhOhFile() (string, error) {
	uhOhOnce.Do(func() {
		b, err := webAssets.ReadFile("static/default/assets/sounds/uh-oh.mp3")
		if err != nil {
			uhOhErr = err
			return
		}
		// materializa em /tmp (1777,0644): o paplay roda como o
		// usuário desktop via runuser e não atravessa /root (700)
		// nem ~/.cache de outro uid
		p := filepath.Join(os.TempDir(), "stahc-uh-oh.mp3")
		// regrava se faltando ou com tamanho diferente (trocar o mp3
		// do repo e rebuildar já atualiza); o remove antes não deixa
		// symlink plantado em /tmp ser reutilizado
		if fi, err := os.Stat(p); err != nil || fi.Size() != int64(len(b)) {
			_ = os.Remove(p)
			if err := os.WriteFile(p, b, 0o644); err != nil {
				uhOhErr = err
				return
			}
		}
		uhOhPath = p
	})
	return uhOhPath, uhOhErr
}
