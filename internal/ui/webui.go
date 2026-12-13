package ui

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	osuser "os/user"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"stahc/internal/mesh"
)

//go:embed static
var webAssets embed.FS

// RunChat sobe a UI web local do nó (HTML/CSS/JS embutidos) e retorna.
// O processo continua vivo pelo Serve/Wait do chamador; a UI escuta em
// 127.0.0.1 por padrão (STAHC_WEB_ADDR pode trocar o bind/porta).
func RunChat(srv *mesh.Server, myIP string) {
	bus := newEventBus()
	n := newNotifier(srv, bus, myIP)
	srv.SetChatHook(func(ev mesh.ChatEvent) {
		n.incoming(ev)
		bus.publish(ev)
	})

	// tema default servido na raiz; outros temas poderão ser montados
	// em /themes/<nome>/ no futuro (estrutura winamp-like)
	staticFS, err := fs.Sub(webAssets, "static/default")
	if err != nil {
		fmt.Fprintf(os.Stderr, "ui web: %v\n", err)
		return
	}

	mux := http.NewServeMux()
	pm := newPaneManager()
	registerAPI(mux, srv, bus, myIP, pm, n)
	registerToasts(srv, pm)
	mux.Handle("/", http.FileServer(http.FS(staticFS)))

	addr := os.Getenv("STAHC_WEB_ADDR")
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ui web: listen %s: %v\n", addr, err)
		return
	}
	base := "http://" + ln.Addr().String()
	pm.open("contacts", base+"/contacts.html", "stahc")
	httpSrv := &http.Server{Handler: mux}
	go func() {
		if err := httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
			fmt.Fprintf(os.Stderr, "ui web: %v\n", err)
		}
	}()
	fmt.Fprintf(os.Stderr, "ui web em %s\n", base)
	if !startShell(base) {
		openBrowser(base + "/")
	}
}

// eventBus faz fan-out dos ChatEvent para os clientes SSE conectados.
// claims registra, por conversa, quantas páginas da UI estão aptas a
// exibir avisos daquela conversa (ip ou "grupo:<nome>"; "*" é o
// curinga do index e do JS legado sem parâmetro).
type eventBus struct {
	mu     sync.Mutex
	subs   map[chan mesh.ChatEvent]struct{}
	claims map[string]int
}

func newEventBus() *eventBus {
	return &eventBus{
		subs:   map[chan mesh.ChatEvent]struct{}{},
		claims: map[string]int{},
	}
}

func (b *eventBus) publish(ev mesh.ChatEvent) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- ev:
		default: // cliente lento — descarta em vez de travar a malha
		}
	}
}

func (b *eventBus) subscribe(conv string) (<-chan mesh.ChatEvent, func()) {
	if conv == "" {
		conv = "*"
	}
	ch := make(chan mesh.ChatEvent, 128)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.claims[conv]++
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		delete(b.subs, ch)
		if b.claims[conv] > 0 {
			b.claims[conv]--
		}
		if b.claims[conv] == 0 {
			delete(b.claims, conv)
		}
		close(ch)
		b.mu.Unlock()
	}
}

// claimed relata se alguma página da UI está apta a exibir avisos
// desta conversa (ela mesma ou um curinga) — se estiver, o servidor
// não notifica e a página cuida do aviso.
func (b *eventBus) claimed(conv string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.claims[conv] > 0 || b.claims["*"] > 0
}

// contactIP/contactName/displayIP replicam o parsing das entradas
// contacts.json ("alias|ip" ou "ip").
func contactIP(entry string) string {
	if i := strings.LastIndex(entry, "|"); i >= 0 {
		return entry[i+1:]
	}
	return entry
}

func contactName(entry string) string {
	if i := strings.LastIndex(entry, "|"); i >= 0 {
		return entry[:i]
	}
	return ""
}

func displayIP(ip string) string {
	if i := strings.LastIndex(ip, "::"); i >= 0 {
		return ip[i:]
	}
	return ip
}

type contactJSON struct {
	IP     string `json:"ip"`
	Name   string `json:"name"`
	Online bool   `json:"online"`
}

type stateJSON struct {
	MyIP     string        `json:"my_ip"`
	Contacts []contactJSON `json:"contacts"`
	Groups   []string      `json:"groups"`
}

type histJSON struct {
	Dir   string `json:"dir"`
	De    string `json:"de"`
	Para  string `json:"para"`
	Texto string `json:"texto"`
	Ts    int64  `json:"ts"`
}

type chatEventJSON struct {
	Grupo  string `json:"grupo,omitempty"`
	De     string `json:"de"`
	Para   string `json:"para,omitempty"`
	Texto  string `json:"texto,omitempty"`
	Typing bool   `json:"typing,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func readJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(v)
}

func badRequest(w http.ResponseWriter, msg string) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"erro": msg})
}

// uiPane é uma janela webview desejada: URL da página + título.
type uiPane struct {
	URL   string `json:"url"`
	Title string `json:"title"`
}

// paneManager guarda as janelas webview desejadas (contatos + um
// chat por conversa). O shell GTK consulta /api/ui/panes e sincroniza
// as janelas; /api/ui/closed remove o pane quando a janela é fechada.
type paneManager struct {
	mu    sync.Mutex
	panes map[string]uiPane
}

func newPaneManager() *paneManager {
	return &paneManager{panes: map[string]uiPane{}}
}

func (m *paneManager) list() map[string]uiPane {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]uiPane, len(m.panes))
	for k, v := range m.panes {
		out[k] = v
	}
	return out
}

func (m *paneManager) open(id, pageURL, title string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.panes[id] = uiPane{URL: pageURL, Title: title}
}

func (m *paneManager) close(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.panes, id)
}

// paneTitle resolve o título da janela de chat a partir do "with"
// (ip de contato ou "grupo:<nome>").
func paneTitle(srv *mesh.Server, with string) string {
	if strings.HasPrefix(with, "grupo:") {
		return strings.TrimPrefix(with, "grupo:")
	}
	for _, e := range srv.Contacts() {
		if contactIP(e) == with {
			if n := contactName(e); n != "" {
				return n
			}
			break
		}
	}
	return displayIP(with)
}

func registerAPI(mux *http.ServeMux, srv *mesh.Server, bus *eventBus, myIP string, pm *paneManager, n *notifier) {
	mux.HandleFunc("/api/state", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		presence := srv.Presence(45 * time.Second)
		raw := srv.Contacts()
		contacts := make([]contactJSON, 0, len(raw))
		for _, e := range raw {
			ip := contactIP(e)
			name := contactName(e)
			if name == "" {
				name = displayIP(ip)
			}
			contacts = append(contacts, contactJSON{IP: ip, Name: name, Online: presence[ip]})
		}
		sort.Slice(contacts, func(i, j int) bool {
			return strings.ToLower(contacts[i].Name) < strings.ToLower(contacts[j].Name)
		})
		groups := srv.Groups()
		sort.Strings(groups)
		writeJSON(w, http.StatusOK, stateJSON{
			MyIP:     myIP,
			Contacts: contacts,
			Groups:   groups,
		})
	})

	mux.HandleFunc("/api/history", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		with := r.URL.Query().Get("with")
		n := 100
		if s := r.URL.Query().Get("n"); s != "" {
			var v int
			if _, err := fmt.Sscanf(s, "%d", &v); err == nil && v > 0 {
				n = v
			}
		}
		entries := srv.History(with, n)
		out := make([]histJSON, 0, len(entries))
		for _, h := range entries {
			out = append(out, histJSON{Dir: h.Dir, De: h.De, Para: h.Para, Texto: h.Texto, Ts: h.Ts})
		}
		writeJSON(w, http.StatusOK, out)
	})

	mux.HandleFunc("/api/send", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			To    string `json:"to"`
			Group string `json:"group"`
			Text  string `json:"text"`
		}
		if err := readJSON(r, &req); err != nil {
			badRequest(w, "json inválido")
			return
		}
		text := strings.TrimSpace(req.Text)
		if text == "" {
			badRequest(w, "texto vazio")
			return
		}
		var err error
		if req.Group != "" {
			err = srv.SendGroupTo(req.Group, text)
		} else if req.To != "" {
			err = srv.SendChatTo(req.To, text)
		} else {
			badRequest(w, "informe to ou group")
			return
		}
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"erro": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/typing", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			To string `json:"to"`
		}
		if err := readJSON(r, &req); err != nil {
			badRequest(w, "json inválido")
			return
		}
		if req.To != "" {
			srv.SendTyping(req.To)
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	// aviso pedido pela própria página (janela aberta mas
	// desfocada/minimizada — o servidor cuida do resto)
	mux.HandleFunc("/api/notify", func(w http.ResponseWriter, r *http.Request) {
		if n == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Conv  string `json:"conv"`
			Title string `json:"title"`
			Body  string `json:"body"`
			Toast string `json:"toast"`
		}
		if err := readJSON(r, &req); err != nil {
			badRequest(w, "json inválido")
			return
		}
		title := strings.TrimSpace(req.Title)
		body := strings.TrimSpace(req.Body)
		if title == "" && body == "" {
			badRequest(w, "aviso vazio")
			return
		}
		// se houver toast, renderiza o HTML em vez de notificar desktop
		if req.Toast != "" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			// substitui placeholders no template
			html := strings.ReplaceAll(req.Toast, "{title}", title)
			html = strings.ReplaceAll(html, "{body}", body)
			html = strings.ReplaceAll(html, "{conv}", normalizeConv(strings.TrimSpace(req.Conv)))
			_, _ = w.Write([]byte(html))
			return
		}
		n.alert(normalizeConv(strings.TrimSpace(req.Conv)), title, body)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/contacts", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Entry string `json:"entry"`
		}
		if err := readJSON(r, &req); err != nil {
			badRequest(w, "json inválido")
			return
		}
		entry := strings.TrimSpace(req.Entry)
		if entry == "" {
			badRequest(w, "entry vazio")
			return
		}
		srv.AddContactEntry(entry)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/contacts/remove", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			IP string `json:"ip"`
		}
		if err := readJSON(r, &req); err != nil {
			badRequest(w, "json inválido")
			return
		}
		srv.RemoveContact(strings.TrimSpace(req.IP))
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/groups/join", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Name string `json:"name"`
		}
		if err := readJSON(r, &req); err != nil {
			badRequest(w, "json inválido")
			return
		}
		name := strings.TrimSpace(req.Name)
		if name == "" {
			badRequest(w, "name vazio")
			return
		}
		srv.JoinGroup(name)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/groups/leave", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Name string `json:"name"`
		}
		if err := readJSON(r, &req); err != nil {
			badRequest(w, "json inválido")
			return
		}
		srv.LeaveGroup(strings.TrimSpace(req.Name))
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/ui/panes", func(w http.ResponseWriter, r *http.Request) {
		if pm == nil || r.Method != http.MethodGet {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"panes": pm.list()})
	})

	mux.HandleFunc("/api/ui/open", func(w http.ResponseWriter, r *http.Request) {
		if pm == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			With string `json:"with"`
		}
		if err := readJSON(r, &req); err != nil {
			badRequest(w, "json inválido")
			return
		}
		with := strings.TrimSpace(req.With)
		if with == "" {
			badRequest(w, "with vazio")
			return
		}
		base := "http://" + r.Host
		pm.open("chat:"+with, base+"/chat.html?with="+url.QueryEscape(with), paneTitle(srv, with))
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/ui/close", func(w http.ResponseWriter, r *http.Request) {
		if pm == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			With string `json:"with"`
		}
		if err := readJSON(r, &req); err != nil {
			badRequest(w, "json inválido")
			return
		}
		pm.close("chat:" + strings.TrimSpace(req.With))
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/ui/closed", func(w http.ResponseWriter, r *http.Request) {
		if pm == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			ID string `json:"id"`
		}
		if err := readJSON(r, &req); err != nil {
			badRequest(w, "json inválido")
			return
		}
		// a janela de contatos é persistente: fechá-la não remove o
		// pane — o shell a recria no próximo sync (ela é a porta de
		// entrada p/ abrir chats)
		if req.ID != "contacts" {
			pm.close(req.ID)
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/events", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"erro": "sem flush"})
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")
		ch, unsub := bus.subscribe(r.URL.Query().Get("conv"))
		defer unsub()
		flusher.Flush()

		ticker := time.NewTicker(25 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case ev, ok := <-ch:
				if !ok {
					return
				}
				out := chatEventJSON{De: ev.De, Para: ev.Para, Texto: ev.Texto, Typing: ev.Typing}
				if ev.Grupo != "" {
					out.Grupo = ev.Grupo
				}
				b, err := json.Marshal(out)
				if err != nil {
					continue
				}
				fmt.Fprintf(w, "data: %s\n\n", b)
				flusher.Flush()
			case <-ticker.C:
				fmt.Fprint(w, ": ping\n\n")
				flusher.Flush()
			case <-r.Context().Done():
				return
			}
		}
	})
}

// openBrowser abre a UI no navegador padrão. Quando o nó roda como root
// (necessário p/ TUN), navegadores como Brave/Firefox recusam abrir na
// sessão do usuário desktop — então delegamos o xdg-open para o usuário
// da sessão (SUDO_USER ou dono de /run/user/<uid>/bus).
func openBrowser(url string) {
	if runtime.GOOS == "linux" && os.Geteuid() == 0 {
		if name, uid, home := desktopSession(); name != "" {
			openBrowserAsUser(name, uid, home, url)
			return
		}
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		cmd = exec.Command("xdg-open", url)
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		return
	}
	_ = cmd.Start()
}

// desktopSession descobre o usuário da sessão gráfica ativa quando o
// processo é root. Retorna username, uid e home ("" se não achar).
func desktopSession() (name, uid, home string) {
	if u := os.Getenv("SUDO_USER"); u != "" && u != "root" {
		if usr, err := osuser.Lookup(u); err == nil {
			return usr.Username, usr.Uid, usr.HomeDir
		}
	}
	entries, err := os.ReadDir("/run/user")
	if err != nil {
		return "", "", ""
	}
	for _, e := range entries {
		if !e.IsDir() || e.Name() == "0" {
			continue
		}
		if _, err := os.Stat("/run/user/" + e.Name() + "/bus"); err != nil {
			continue
		}
		if usr, err := osuser.LookupId(e.Name()); err == nil {
			return usr.Username, usr.Uid, usr.HomeDir
		}
	}
	return "", "", ""
}

// desktopEnv monta o ambiente da sessão gráfica do usuário (DISPLAY,
// XAUTHORITY, DBUS, XDG_RUNTIME_DIR, WAYLAND).
func desktopEnv(uid, home string) []string {
	display := os.Getenv("DISPLAY")
	if display == "" {
		display = ":0"
	}
	xauth := os.Getenv("XAUTHORITY")
	if xauth == "" {
		xauth = home + "/.Xauthority"
	}
	env := []string{
		"DISPLAY=" + display,
		"XAUTHORITY=" + xauth,
		"DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/" + uid + "/bus",
		"XDG_RUNTIME_DIR=/run/user/" + uid,
		"HOME=" + home,
	}
	if wd := os.Getenv("WAYLAND_DISPLAY"); wd != "" {
		env = append(env, "WAYLAND_DISPLAY="+wd)
	}
	return env
}

// asDesktopUser monta um *exec.Cmd que roda args... como o usuário da
// sessão gráfica (runuser, com fallback p/ sudo -n).
func asDesktopUser(username, uid, home string, args ...string) *exec.Cmd {
	envArgs := append(desktopEnv(uid, home), args...)
	if _, err := exec.LookPath("runuser"); err == nil {
		full := append([]string{"-u", username, "--", "env"}, envArgs...)
		return exec.Command("runuser", full...)
	}
	full := append([]string{"-n", "-u", username, "env"}, envArgs...)
	return exec.Command("sudo", full...)
}

// openBrowserAsUser roda xdg-open como o usuário do desktop, com o
// ambiente de sessão (DISPLAY/XAUTHORITY/DBUS/XDG_RUNTIME_DIR).
func openBrowserAsUser(username, uid, home, url string) {
	cmd := asDesktopUser(username, uid, home, "xdg-open", url)
	go func() {
		if err := cmd.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "ui web: abrir navegador como %s: %v\n", username, err)
		}
	}()
}
