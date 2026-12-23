package ui

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	osuser "os/user"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"stahc/internal/crypto"
	"stahc/internal/mesh"
	"stahc/internal/protocol/pb"
)

//go:embed static
var webAssets embed.FS

// RunChat sobe a UI web local do nó (HTML/CSS/JS embutidos) e retorna
// a URL base ("" se o listen falhou). O processo continua vivo pelo
// Serve/Wait do chamador; a UI escuta em 127.0.0.1 por padrão
// (STAHC_WEB_ADDR pode trocar o bind/porta).
func RunChat(srv *mesh.Server, myIP string) string {
	bus := newEventBus()
	srv.SetChatHook(func(ev mesh.ChatEvent) {
		bus.publish(ev)
	})

	// tema default servido na raiz; outros temas poderão ser montados
	// em /themes/<nome>/ no futuro (estrutura winamp-like)
	staticFS, err := fs.Sub(webAssets, "static/default")
	if err != nil {
		fmt.Fprintf(os.Stderr, "ui web: %v\n", err)
		return ""
	}

	mux := http.NewServeMux()
	pm := newPaneManager()
	registerAPI(mux, srv, bus, myIP, pm)
	registerAuth(mux)
	registerToasts(srv, pm)
	// WebKitGTK cacheia assets em disco (~/.cache/<shell>) e pode servir
	// CSS/JS velho sem revalidar — no-cache força revalidação (304 barato).
	fileServer := http.FileServer(http.FS(staticFS))
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		fileServer.ServeHTTP(w, r)
	}))

	addr := os.Getenv("STAHC_WEB_ADDR")
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil && addr != "127.0.0.1:0" {
		// Porta fixa ocupada (ex.: nó anterior ainda vivo): sem a UI a
		// malha continuaria headless sem aviso — cai para porta efêmera.
		fmt.Fprintf(os.Stderr, "ui web: listen %s: %v — usando porta efêmera\n", addr, err)
		addr = "127.0.0.1:0"
		ln, err = net.Listen("tcp", addr)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "ui web: listen %s: %v\n", addr, err)
		return ""
	}
	base := "http://" + ln.Addr().String()
	// A janela de contatos abre primeiro no login; após autenticar,
	// login.html navega para /contacts.html na mesma janela.
	pm.open("contacts", base+"/login.html", "stahc")
	// Token de bootstrap p/ checagens locais (stahc-verify): sessão
	// pré-autenticada gravada em <storeDir>/ui-session (0600, root).
	// Sem ele o verify não consegue ler /api/state após o login gate.
	if dir, err := crypto.Dir(); err == nil {
		if tok := newSessionToken(); tok != "" {
			authSessions.Lock()
			authSessions.m[tok] = time.Now().Add(30 * 24 * time.Hour)
			authSessions.Unlock()
			_ = os.WriteFile(filepath.Join(dir, "ui-session"), []byte(tok), 0o600)
		}
	}
	httpSrv := &http.Server{Handler: authGate(mux)}
	go func() {
		if err := httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
			fmt.Fprintf(os.Stderr, "ui web: %v\n", err)
		}
	}()
	fmt.Fprintf(os.Stderr, "ui web em %s\n", base)
	if !startShell(base) {
		openBrowser(base + "/")
	}
	return base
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
	Psm    string `json:"psm,omitempty"`
	Status string `json:"status,omitempty"`
	Online bool   `json:"online"`
	// Avatar = o peer propagou miniatura de foto (PeerInfo.avatar).
	Avatar bool `json:"avatar"`
	// Present é a presença crua do heartbeat (antes do filtro de
	// Invisível) — verify/diagnóstico usam para distinguir
	// "invisível mas alcançável" de "realmente offline".
	Present bool `json:"present"`
}

type stateJSON struct {
	MyIP     string        `json:"my_ip"`
	MyName   string        `json:"my_name,omitempty"`
	MyPsm    string        `json:"my_psm,omitempty"`
	MyStatus string        `json:"my_status,omitempty"`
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

// avatarDirPath devolve o arquivo que guarda a última pasta usada no
// seletor de foto ("" se storeDir não configurado).
func avatarDirPath(storeDir string) string {
	if storeDir == "" {
		return ""
	}
	return filepath.Join(storeDir, "avatar-dir.txt")
}

// lastAvatarDir devolve a última pasta usada no seletor de foto
// ("" se não houver).
func lastAvatarDir(storeDir string) string {
	f := avatarDirPath(storeDir)
	if f == "" {
		return ""
	}
	b, err := os.ReadFile(f)
	if err != nil {
		return ""
	}
	d := strings.TrimSpace(string(b))
	if st, err := os.Stat(d); err == nil && st.IsDir() {
		return d
	}
	return ""
}

// pickFileDialog abre um seletor nativo de arquivo (zenity ou kdialog)
// já na pasta lastDir (se existir) e devolve o caminho escolhido.
func pickFileDialog(storeDir string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	lastDir := lastAvatarDir(storeDir)
	zenityArgs := []string{"--file-selection"}
	if lastDir != "" {
		zenityArgs = append(zenityArgs, "--filename="+lastDir+"/")
	}
	for _, tool := range []struct {
		bin  string
		args []string
	}{
		{"zenity", zenityArgs},
		{"kdialog", []string{"--getopenfilename", kdialogDir(lastDir)}},
	} {
		if _, err := exec.LookPath(tool.bin); err != nil {
			continue
		}
		out, err := exec.CommandContext(ctx, tool.bin, tool.args...).Output()
		if err != nil {
			// binário existe (LookPath ok): erro = cancelou ou falhou
			// no display — não abrir segundo diálogo em sequência
			return "", fmt.Errorf("%s falhou: %v", tool.bin, err)
		}
		if p := strings.TrimSpace(string(out)); p != "" {
			return p, nil
		}
		return "", fmt.Errorf("%s não retornou arquivo", tool.bin)
	}
	return "", fmt.Errorf("nenhum seletor de arquivo disponível (zenity/kdialog)")
}

func kdialogDir(lastDir string) string {
	if lastDir != "" {
		return lastDir
	}
	if h, err := os.UserHomeDir(); err == nil {
		return h
	}
	return "."
}

func avatarMime(ext string) string {
	switch ext {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	}
	return "application/octet-stream"
}

func badRequest(w http.ResponseWriter, msg string) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"erro": msg})
}

// uiPane é uma janela webview desejada: URL da página + título.
// Focus é um contador incrementado a cada /api/ui/open — o shell
// compara com o último visto e dá present() na janela (trazer ao
// topo/foco) só quando muda.
type uiPane struct {
	URL   string `json:"url"`
	Title string `json:"title"`
	Focus int    `json:"focus,omitempty"`
}

// paneManager guarda as janelas webview desejadas (contatos + um
// chat por conversa). O shell GTK consulta /api/ui/panes e sincroniza
// as janelas; /api/ui/closed remove o pane quando a janela é fechada.
type paneManager struct {
	mu    sync.Mutex
	panes map[string]uiPane
	seq   int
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

// bumpFocus incrementa o contador de foco do pane — cada chamada
// pede ao shell para trazer a janela ao topo (present()).
func (m *paneManager) bumpFocus(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p, ok := m.panes[id]; ok {
		m.seq++
		p.Focus = m.seq
		m.panes[id] = p
	}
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

func registerAPI(mux *http.ServeMux, srv *mesh.Server, bus *eventBus, myIP string, pm *paneManager) {
	mux.HandleFunc("/api/state", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		presence := srv.Presence(45 * time.Second)
		peerByIP := map[string]*pb.PeerInfo{}
		for _, p := range srv.Peers() {
			peerByIP[p.IpFixo] = p
		}
		raw := srv.Contacts()
		contacts := make([]contactJSON, 0, len(raw))
		for _, e := range raw {
			ip := contactIP(e)
			name := contactName(e)
			var psm, status string
			var avatar bool
			// alias/psm/status/avatar propagados via heartbeat têm
			// precedência sobre o alias local do contacts.json.
			if p := peerByIP[ip]; p != nil {
				if p.Alias != "" {
					name = p.Alias
				}
				psm = p.Psm
				status = p.Status
				avatar = len(p.Avatar) > 0
			}
			// peer fora do ar / ainda não trocou PEER_EXCHANGE:
			// perfil persistido da última conexão (peer-profiles.json)
			if pa, pp, pst := srv.PeerProfile(ip); pa != "" || pp != "" || pst != "" {
				if name == contactName(e) && pa != "" {
					name = pa
				}
				if psm == "" {
					psm = pp
				}
				if status == "" {
					status = pst
				}
			}
			if name == "" {
				name = displayIP(ip)
			}
			present := presence[ip]
			// Invisível = offline para os demais: presença real
			// continua true no mesh, mas a UI reporta offline.
			online := present && status != "Invisível"
			contacts = append(contacts, contactJSON{IP: ip, Name: name, Psm: psm, Status: status, Online: online, Present: present, Avatar: avatar})
		}
		sort.Slice(contacts, func(i, j int) bool {
			return strings.ToLower(contacts[i].Name) < strings.ToLower(contacts[j].Name)
		})
		groups := srv.Groups()
		sort.Strings(groups)
		myAlias, myPsm, myStatus := srv.Profile()
		writeJSON(w, http.StatusOK, stateJSON{
			MyIP:     myIP,
			MyName:   myAlias,
			MyPsm:    myPsm,
			MyStatus: myStatus,
			Contacts: contacts,
			Groups:   groups,
		})
	})

	// POST /api/profile {name?, psm?, status?} — atualiza o perfil do
	// membro (alias.json) e propaga aos peers via PRESENCE.
	mux.HandleFunc("/api/profile", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Name   *string `json:"name"`
			Psm    *string `json:"psm"`
			Status *string `json:"status"`
		}
		if err := readJSON(r, &req); err != nil {
			badRequest(w, "json inválido")
			return
		}
		alias, psm, status := srv.Profile()
		if req.Name != nil {
			alias = strings.TrimSpace(*req.Name)
		}
		if req.Psm != nil {
			psm = strings.TrimSpace(*req.Psm)
		}
		if req.Status != nil {
			status = strings.TrimSpace(*req.Status)
		}
		if err := srv.SetProfile(alias, psm, status); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"erro": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"ok": "true", "name": alias, "psm": psm, "status": status})
	})

	// GET/POST /api/avatar — foto de perfil própria. POST recebe os
	// bytes da imagem (limite 2MB), detecta o tipo e grava
	// avatar.<ext> no storeDir; GET serve a imagem ou o SVG default.
	mux.HandleFunc("/api/avatar", func(w http.ResponseWriter, r *http.Request) {
		dir := srv.StoreDir()
		switch r.Method {
		case http.MethodGet:
			if dir != "" {
				for _, ext := range []string{".png", ".jpg", ".jpeg", ".webp", ".gif"} {
					p := filepath.Join(dir, "avatar"+ext)
					if st, err := os.Stat(p); err == nil && st.Size() > 0 {
						w.Header().Set("Content-Type", avatarMime(ext))
						w.Header().Set("Cache-Control", "no-cache")
						http.ServeFile(w, r, p)
						return
					}
				}
			}
			if raw, err := webAssets.ReadFile("static/default/assets/imgs/icons/avatar-me.svg"); err == nil {
				w.Header().Set("Content-Type", "image/svg+xml")
				w.Header().Set("Cache-Control", "no-cache")
				_, _ = w.Write(raw)
				return
			}
			http.NotFound(w, r)
		case http.MethodPost:
			if dir == "" {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"erro": "storeDir não configurado"})
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
			raw, err := io.ReadAll(r.Body)
			if err != nil || len(raw) == 0 {
				badRequest(w, "imagem vazia ou >2MB")
				return
			}
			ct := http.DetectContentType(raw)
			ext := map[string]string{
				"image/png":  ".png",
				"image/jpeg": ".jpg",
				"image/webp": ".webp",
				"image/gif":  ".gif",
			}[ct]
			if ext == "" {
				badRequest(w, "tipo não suportado: "+ct)
				return
			}
			for _, e := range []string{".png", ".jpg", ".jpeg", ".webp", ".gif"} {
				_ = os.Remove(filepath.Join(dir, "avatar"+e))
			}
			if err := os.WriteFile(filepath.Join(dir, "avatar"+ext), raw, 0o600); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"erro": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]string{"ok": "true"})
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	// POST /api/avatar-thumb — miniatura JPEG (~96px) gerada no
	// editor: gravada como avatar-thumb.jpg e propagada no campo
	// PeerInfo.avatar do heartbeat.
	mux.HandleFunc("/api/avatar-thumb", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
		raw, err := io.ReadAll(r.Body)
		if err != nil || len(raw) == 0 {
			badRequest(w, "imagem vazia ou >256KB")
			return
		}
		if ct := http.DetectContentType(raw); ct != "image/jpeg" && ct != "image/png" {
			badRequest(w, "tipo não suportado: "+ct)
			return
		}
		if err := srv.SetAvatar(raw); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"erro": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"ok": "true"})
	})

	// GET /api/peer-avatar?ip=<ip_fixo> — serve a miniatura de foto
	// que o peer propagou via PeerInfo.avatar (404 se não houver).
	mux.HandleFunc("/api/peer-avatar", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		b := srv.PeerAvatar(r.URL.Query().Get("ip"))
		if len(b) == 0 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", http.DetectContentType(b))
		w.Header().Set("Cache-Control", "private, max-age=300")
		_, _ = w.Write(b)
	})

	// POST /api/pick-avatar — abre diálogo nativo (zenity/kdialog) para
	// escolher a foto. O file chooser GTK lembra a última pasta usada,
	// o que o <input type=file> do webview não garante. Devolve os
	// bytes da imagem + X-Avatar-Name; o enquadramento continua no
	// editor do frontend.
	mux.HandleFunc("/api/pick-avatar", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		path, err := pickFileDialog(srv.StoreDir())
		if err != nil {
			// cancel do usuário (zenity/kdialog saem com código 1) → 499
			// para o frontend não tratar como erro nem abrir fallback
			var ee *exec.ExitError
			if errors.As(err, &ee) && ee.ExitCode() == 1 {
				writeJSON(w, 499, map[string]string{"cancelado": "true"})
				return
			}
			writeJSON(w, http.StatusBadGateway, map[string]string{"erro": err.Error()})
			return
		}
		// lembra a pasta para o próximo diálogo
		if dir := avatarDirPath(srv.StoreDir()); dir != "" {
			_ = os.MkdirAll(filepath.Dir(dir), 0o700)
			_ = os.WriteFile(dir, []byte(filepath.Dir(path)), 0o600)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"erro": err.Error()})
			return
		}
		if len(raw) == 0 || len(raw) > 2<<20 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"erro": "arquivo vazio ou >2MB"})
			return
		}
		mime := http.DetectContentType(raw)
		if !strings.HasPrefix(mime, "image/") {
			writeJSON(w, http.StatusBadRequest, map[string]string{"erro": "arquivo não é imagem"})
			return
		}
		w.Header().Set("Content-Type", mime)
		w.Header().Set("X-Avatar-Name", filepath.Base(path))
		_, _ = w.Write(raw)
	})

	// GET /api/fs/list?path= — lista diretório para o file picker da
	// foto de perfil: pastas primeiro, depois imagens. path vazio usa
	// a última pasta salva (avatar-dir.txt) ou o home.
	mux.HandleFunc("/api/fs/list", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		p := r.URL.Query().Get("path")
		if p != "" {
			p = filepath.Clean(p)
		}
		if p == "" || p == "." {
			p = lastAvatarDir(srv.StoreDir())
		}
		if p == "" {
			p, _ = os.UserHomeDir()
		}
		// remember=1 → grava a pasta navegada para reabrir nela depois
		if r.URL.Query().Get("remember") == "1" {
			if f := avatarDirPath(srv.StoreDir()); f != "" {
				_ = os.MkdirAll(filepath.Dir(f), 0o700)
				_ = os.WriteFile(f, []byte(p), 0o600)
			}
		}
		entries, err := os.ReadDir(p)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"erro": err.Error()})
			return
		}
		type item struct {
			Name string `json:"name"`
			Path string `json:"path"`
			Size int64  `json:"size,omitempty"`
		}
		dirs, imgs := []item{}, []item{}
		for _, e := range entries {
			if len(imgs) >= 1000 {
				break
			}
			full := filepath.Join(p, e.Name())
			if e.IsDir() {
				dirs = append(dirs, item{Name: e.Name(), Path: full})
				continue
			}
			if !e.Type().IsRegular() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			switch ext {
			case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".svg":
				info, err := e.Info()
				if err != nil {
					continue
				}
				imgs = append(imgs, item{Name: e.Name(), Path: full, Size: info.Size()})
			}
		}
		sort.Slice(dirs, func(i, j int) bool { return strings.ToLower(dirs[i].Name) < strings.ToLower(dirs[j].Name) })
		sort.Slice(imgs, func(i, j int) bool { return strings.ToLower(imgs[i].Name) < strings.ToLower(imgs[j].Name) })
		parent := filepath.Dir(p)
		if parent == p {
			parent = ""
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"path": p, "parent": parent, "dirs": dirs, "images": imgs,
		})
	})

	// GET /api/fs/file?path= — serve uma imagem do disco para
	// thumbnail/preview do picker (somente image/*, até 20MB).
	mux.HandleFunc("/api/fs/file", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		p := filepath.Clean(r.URL.Query().Get("path"))
		if p == "." || p == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"erro": "path vazio"})
			return
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"erro": err.Error()})
			return
		}
		if len(raw) == 0 || len(raw) > 20<<20 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"erro": "vazio ou >20MB"})
			return
		}
		mime := http.DetectContentType(raw)
		if !strings.HasPrefix(mime, "image/") {
			// DetectContentType não reconhece SVG (vem text/xml)
			if strings.EqualFold(filepath.Ext(p), ".svg") {
				mime = "image/svg+xml"
			} else {
				writeJSON(w, http.StatusBadRequest, map[string]string{"erro": "não é imagem"})
				return
			}
		}
		w.Header().Set("Content-Type", mime)
		w.Header().Set("Cache-Control", "private, max-age=3600")
		_, _ = w.Write(raw)
	})

	// GET/POST /api/recado — texto do campo "Recados" da janela de
	// contatos, persistido no storeDir (localStorage do webview é
	// volátil). Não propaga pela malha — é nota local do membro.
	mux.HandleFunc("/api/recado", func(w http.ResponseWriter, r *http.Request) {
		dir := srv.StoreDir()
		p := ""
		if dir != "" {
			p = filepath.Join(dir, "recado.txt")
		}
		switch r.Method {
		case http.MethodGet:
			if p != "" {
				if raw, err := os.ReadFile(p); err == nil {
					w.Header().Set("Content-Type", "text/plain; charset=utf-8")
					_, _ = w.Write(raw)
					return
				}
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		case http.MethodPost:
			if p == "" {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"erro": "storeDir não configurado"})
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
			raw, err := io.ReadAll(r.Body)
			if err != nil {
				badRequest(w, "body inválido")
				return
			}
			if err := os.WriteFile(p, raw, 0o600); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"erro": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]string{"ok": "true"})
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	// GET/POST /api/avatar-frame — último enquadramento da foto de
	// perfil ({zoom, fx, fy}), persistido no storeDir. localStorage do
	// webview é volátil; aqui sobrevive a restart.
	mux.HandleFunc("/api/avatar-frame", func(w http.ResponseWriter, r *http.Request) {
		dir := srv.StoreDir()
		p := ""
		if dir != "" {
			p = filepath.Join(dir, "avatar-frame.json")
		}
		switch r.Method {
		case http.MethodGet:
			if p != "" {
				if raw, err := os.ReadFile(p); err == nil {
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write(raw)
					return
				}
			}
			writeJSON(w, http.StatusOK, map[string]any{})
		case http.MethodPost:
			if p == "" {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"erro": "storeDir não configurado"})
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
			raw, err := io.ReadAll(r.Body)
			if err != nil || len(raw) == 0 {
				badRequest(w, "body vazio")
				return
			}
			var v map[string]any
			if err := json.Unmarshal(raw, &v); err != nil {
				badRequest(w, "json inválido")
				return
			}
			out, _ := json.Marshal(v)
			if err := os.WriteFile(p, out, 0o600); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"erro": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]string{"ok": "true"})
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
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
	// desfocada/minimizada): com toast HTML renderiza a página;
	// sem toast não há notificação desktop — o toast persistente
	// de mensagem (toast.go) já cobre o aviso.
	mux.HandleFunc("/api/notify", func(w http.ResponseWriter, r *http.Request) {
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
		id := "chat:" + with
		pm.open(id, base+"/chat.html?with="+url.QueryEscape(with), paneTitle(srv, with))
		pm.bumpFocus(id)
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

	// /api/quit encerra o processo do nó (diálogo "Sair do stahc" do
	// shell). Antes de sair, BroadcastOffline avisa todos os peers —
	// cada um marca offline NA HORA (markOffline zera o timestamp de
	// presença), sem esperar o sweep de ~45s. Responde antes de sair
	// para o POST completar; o shell detecta a API fora do ar e morre
	// junto (~8s sem resposta).
	mux.HandleFunc("/api/quit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		srv.BroadcastOffline()
		go func() {
			time.Sleep(800 * time.Millisecond)
			os.Exit(0)
		}()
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

// openBrowser abre a UI no navegador padrão, de forma assíncrona.
// xdg-open sozinho falha em silêncio em sessões xrdp/headless e quando
// o nó roda como root (necessário p/ TUN) o navegador da sessão do
// usuário precisa ser invocado via runuser/sudo. Por isso: dispara uma
// notificação desktop com a URL (rede de segurança — a UI nunca fica
// inalcançável), tenta uma lista de browsers conhecidos e repete algumas
// vezes para cobrir sessão gráfica que ainda está subindo.
func openBrowser(url string) {
	go func() {
		notifyUIURL(url)
		if tryOpenBrowser(url) {
			fmt.Fprintf(os.Stderr, "ui web: navegador aberto: %s\n", url)
			return
		}
		for i := 0; i < 2; i++ {
			time.Sleep(5 * time.Second)
			if tryOpenBrowser(url) {
				fmt.Fprintf(os.Stderr, "ui web: navegador aberto (tentativa %d): %s\n", i+2, url)
				return
			}
		}
		fmt.Fprintf(os.Stderr, "ui web: falha ao abrir navegador — UI disponível em %s\n", url)
	}()
}

// tryOpenBrowser faz uma rodada de tentativa: todos os browsers
// candidatos, na ordem, até o primeiro que abrir de fato.
func tryOpenBrowser(url string) bool {
	if runtime.GOOS == "linux" {
		if os.Geteuid() == 0 {
			if name, uid, home := desktopSession(); name != "" {
				display := resolveDisplay(uid, home)
				for _, c := range browserCandidates(display) {
					argv := append([]string{c.bin}, c.args(url)...)
					if openBrowserAsUser(name, uid, home, argv...) {
						return true
					}
				}
				return false
			}
		}
		for _, c := range browserCandidates(os.Getenv("DISPLAY")) {
			argv := append([]string{c.bin}, c.args(url)...)
			if runBrowserCmd(exec.Command(argv[0], argv[1:]...)) {
				return true
			}
		}
		return false
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		return false
	}
	return cmd.Start() == nil
}

// browserCandidate é um navegador candidato: bin + args(url) monta o
// argv completo. Navegadores single-instance (firefox/chromium) recebem
// um profile/diretório de dados dedicado por display — sem isso, a URL
// faz remoting para uma instância já aberta em OUTRO display (ex.:
// firefox rodando no :0 captura a chamada feita no :10 e a janela
// aparece na sessão errada).
type browserCandidate struct {
	bin  string
	args func(url string) []string
}

// browserCandidates devolve os navegadores instalados. Os browsers com
// profile isolado vêm primeiro (garantem janela no display certo); os
// wrappers genéricos (xdg-open etc.) por último — podem cair no
// remoting para display errado, mas servem de último recurso.
func browserCandidates(display string) []browserCandidate {
	safe := sanitizeDisplay(display)
	ffProfile := filepath.Join(os.TempDir(), "stahc-ui-"+safe+"-ff")
	chromeProfile := filepath.Join(os.TempDir(), "stahc-ui-"+safe+"-chrome")
	// firefox --profile exige diretório existente (senão abre o diálogo
	// "Profile Missing"); chromium cria o --user-data-dir sozinho, mas
	// criar não custa nada e mantém os dois simétricos.
	_ = os.MkdirAll(ffProfile, 0o700)
	_ = os.MkdirAll(chromeProfile, 0o700)
	ffArgs := func(url string) []string { return []string{"--profile", ffProfile, url} }
	chromeArgs := func(url string) []string {
		return []string{"--user-data-dir=" + chromeProfile, url}
	}
	plain := func(url string) []string { return []string{url} }
	candidates := []browserCandidate{
		{"firefox", ffArgs},
		{"firefox-esr", ffArgs},
		{"chromium", chromeArgs},
		{"chromium-browser", chromeArgs},
		{"google-chrome", chromeArgs},
		{"google-chrome-stable", chromeArgs},
		{"brave-browser", chromeArgs},
		{"microsoft-edge", chromeArgs},
		{"microsoft-edge-stable", chromeArgs},
		// Android/Termux: termux-open-url (pacote termux-api) e o
		// `am start` de um shell com acesso ao Android (root/adb)
		{"termux-open-url", plain},
		{"am", func(url string) []string {
			return []string{"start", "-a", "android.intent.action.VIEW", "-d", url}
		}},
		{"xdg-open", plain},
		{"x-www-browser", plain},
		{"sensible-browser", plain},
	}
	var out []browserCandidate
	for _, c := range candidates {
		if _, err := exec.LookPath(c.bin); err == nil {
			out = append(out, c)
		}
	}
	return out
}

// sanitizeDisplay normaliza a display para uso em nome de diretório:
// remove o número de tela (":10.0" → ":10") e troca não-alfanuméricos.
func sanitizeDisplay(display string) string {
	if i := strings.Index(display, "."); i >= 0 {
		display = display[:i]
	}
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, display)
}

// runBrowserCmd inicia cmd e considera sucesso quando o processo fica
// de pé (browser de verdade não retorna) ou sai com código 0 dentro de
// 3s (wrappers como xdg-open/sensible-browser). Se sair com erro antes,
// o candidato falhou e o próximo é tentado.
func runBrowserCmd(cmd *exec.Cmd) bool {
	if err := cmd.Start(); err != nil {
		return false
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err == nil
	case <-time.After(3 * time.Second):
		return true
	}
}

// notifyUIURL dispara uma notificação desktop persistente com a URL da
// UI. É a garantia final: mesmo que nenhuma janela abra (ou abra atrás
// de outras), o usuário tem um aviso clicável apontando para a UI.
func notifyUIURL(url string) {
	if runtime.GOOS != "linux" {
		return
	}
	var username, uid, home string
	if os.Geteuid() == 0 {
		var n, u, h string
		n, u, h = desktopSession()
		if n == "" {
			return
		}
		username, uid, home = n, u, h
	} else if u, err := osuser.Current(); err == nil {
		uid, home = u.Uid, u.HomeDir
	} else {
		return
	}
	body := fmt.Sprintf("<a href=\"%s\">%s</a>", url, url)
	go func() {
		envBase := desktopEnv(uid, home)
		// sessões xrdp usam dbus-run-session (socket privado em
		// /tmp/dbus-*) — notifica em todos os buses da sessão, como o
		// notifier de mensagens já faz.
		buses := sessionBuses(uid)
		if len(buses) == 0 {
			buses = []string{""}
		}
		for _, bus := range buses {
			envArgs := envBase
			if bus != "" {
				envArgs = replaceBus(envBase, bus)
			}
			runDesktop(username, envArgs,
				"notify-send", "-a", "stahc", "-u", "normal", "-t", "15000", "--",
				"stahc — UI", body)
		}
	}()
}

// desktopSession descobre o usuário da sessão gráfica ativa quando o
// processo é root. Retorna username, uid e home ("" se não achar).
// Ordem: SUDO_USER (lançamento via sudo — caso dos scripts), sessão
// gráfica ativa via loginctl (ignora sessões mortas/fechadas) e, por
// fim, o primeiro /run/user/<uid>/bus.
func desktopSession() (name, uid, home string) {
	if u := os.Getenv("SUDO_USER"); u != "" && u != "root" {
		if usr, err := osuser.Lookup(u); err == nil {
			return usr.Username, usr.Uid, usr.HomeDir
		}
	}
	if out, err := exec.Command("loginctl", "list-sessions", "--no-legend").Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			f := strings.Fields(line)
			if len(f) == 0 {
				continue
			}
			sid := f[0]
			if sessionProp(sid, "Active") != "yes" || sessionProp(sid, "Class") != "user" {
				continue
			}
			switch sessionProp(sid, "Type") {
			case "x11", "wayland", "mir":
			default:
				continue
			}
			if u := sessionProp(sid, "UID"); u != "" {
				if usr, err := osuser.LookupId(u); err == nil {
					return usr.Username, usr.Uid, usr.HomeDir
				}
			}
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

// sessionProp lê uma propriedade de uma sessão do loginctl
// (Active, Class, Type, UID...).
func sessionProp(sid, prop string) string {
	out, err := exec.Command("loginctl", "show-session", sid, "-p", prop, "--value").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// resolveDisplay descobre a DISPLAY da sessão gráfica do usuário dono
// do uid. $DISPLAY do processo tem prioridade; senão procura o
// Xorg/Xvfb/Xephyr do usuário em /tmp/.X11-unix — prefere displays
// diferentes de :0, que costumam ser a sessão real (o :0 pode ser o
// greeter/lightdm ou uma sessão antiga).
func resolveDisplay(uid, home string) string {
	if d := os.Getenv("DISPLAY"); d != "" {
		return d
	}
	username := ""
	if usr, err := osuser.LookupId(uid); err == nil {
		username = usr.Username
	}
	if username == "" {
		return ":0"
	}
	socks, _ := filepath.Glob("/tmp/.X11-unix/X[0-9]*")
	var nums []string
	for _, s := range socks {
		nums = append(nums, strings.TrimPrefix(filepath.Base(s), "X"))
	}
	sort.Strings(nums)
	// duas passadas: não-:0 primeiro, :0 por último
	for _, wantZero := range []bool{false, true} {
		for _, num := range nums {
			if (num == "0") != wantZero {
				continue
			}
			pat := fmt.Sprintf("(Xorg|Xvfb|Xephyr) :%s( |$)", num)
			if exec.Command("pgrep", "-u", username, "-f", pat).Run() == nil {
				return ":" + num
			}
		}
	}
	return ":0"
}

// resolveXauthority descobre o XAUTHORITY da sessão gráfica. Ordem:
// $XAUTHORITY válido → ~/.Xauthority (padrão lightdm e xrdp) → arquivo
// -auth do cmdline do Xorg daquela display.
func resolveXauthority(display, uid, home string) string {
	if x := os.Getenv("XAUTHORITY"); x != "" {
		if _, err := os.Stat(x); err == nil {
			return x
		}
	}
	def := home + "/.Xauthority"
	if _, err := os.Stat(def); err == nil {
		return def
	}
	if p := xorgAuthPath(display, uid, home); p != "" {
		return p
	}
	return def
}

// xorgAuthPath extrai o caminho do -auth do processo Xorg/Xvfb da
// display informada. Caminhos relativos são resolvidos contra o home
// do usuário (o Xorg do xrdp roda com cwd no home).
func xorgAuthPath(display, uid, home string) string {
	num := strings.TrimPrefix(display, ":")
	if i := strings.Index(num, "."); i >= 0 {
		num = num[:i]
	}
	if num == "" {
		return ""
	}
	username := ""
	if usr, err := osuser.LookupId(uid); err == nil {
		username = usr.Username
	}
	if username == "" {
		return ""
	}
	pat := fmt.Sprintf("(Xorg|Xvfb|Xephyr) :%s( |$)", num)
	out, err := exec.Command("pgrep", "-u", username, "-f", pat).Output()
	if err != nil {
		return ""
	}
	for _, pid := range strings.Fields(string(out)) {
		raw, err := os.ReadFile("/proc/" + pid + "/cmdline")
		if err != nil {
			continue
		}
		args := strings.Split(strings.ReplaceAll(string(raw), "\x00", " "), " ")
		for i, a := range args {
			if a != "-auth" || i+1 >= len(args) {
				continue
			}
			p := args[i+1]
			if !filepath.IsAbs(p) {
				p = filepath.Join(home, p)
			}
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	return ""
}

// desktopEnv monta o ambiente da sessão gráfica do usuário (DISPLAY,
// XAUTHORITY, DBUS, XDG_RUNTIME_DIR, WAYLAND).
func desktopEnv(uid, home string) []string {
	display := resolveDisplay(uid, home)
	xauth := resolveXauthority(display, uid, home)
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

// openBrowserAsUser roda argv... com o ambiente da sessão gráfica do
// usuário desktop. true = processo ficou de pé ou saiu com sucesso.
func openBrowserAsUser(username, uid, home string, argv ...string) bool {
	cmd := asDesktopUser(username, uid, home, argv...)
	cmd.Stderr = os.Stderr
	return runBrowserCmd(cmd)
}
