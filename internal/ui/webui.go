package ui

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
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
	srv.SetChatHook(bus.publish)

	staticFS, err := fs.Sub(webAssets, "static")
	if err != nil {
		fmt.Fprintf(os.Stderr, "ui web: %v\n", err)
		return
	}

	mux := http.NewServeMux()
	registerAPI(mux, srv, bus, myIP)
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
	url := "http://" + ln.Addr().String()
	httpSrv := &http.Server{Handler: mux}
	go func() {
		if err := httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
			fmt.Fprintf(os.Stderr, "ui web: %v\n", err)
		}
	}()
	fmt.Fprintf(os.Stderr, "ui web em %s\n", url)
	openBrowser(url)
}

// eventBus faz fan-out dos ChatEvent para os clientes SSE conectados.
type eventBus struct {
	mu   sync.Mutex
	subs map[chan mesh.ChatEvent]struct{}
}

func newEventBus() *eventBus {
	return &eventBus{subs: map[chan mesh.ChatEvent]struct{}{}}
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

func (b *eventBus) subscribe() (<-chan mesh.ChatEvent, func()) {
	ch := make(chan mesh.ChatEvent, 128)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		delete(b.subs, ch)
		close(ch)
		b.mu.Unlock()
	}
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

func registerAPI(mux *http.ServeMux, srv *mesh.Server, bus *eventBus, myIP string) {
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
		ch, unsub := bus.subscribe()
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

func openBrowser(url string) {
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
