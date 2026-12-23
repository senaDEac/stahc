// auth.go — gate de login da UI local.
//
// As credenciais NÃO ficam em arquivo de config: vivem em auth.dat,
// um blob AES-256-GCM embutido no binário via go:embed. A chave é
// derivada de uma constante deste arquivo — ou seja, só quem tem o
// fonte (ou faz engenharia reversa no binário) recupera user/senha.
// Regenere auth.dat com `go run ./cmd/stahc-authgen` após trocar a
// senha (ver AGENTS.md → "Login da UI").
package ui

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"stahc/internal/mesh"
)

//go:embed auth.dat
var authBlob []byte

// authKey deriva a chave AES do blob. Trocar esta string invalida
// auth.dat — manter em sincronia com cmd/stahc-authgen.
const authKeySeed = "stahc-auth-key-v1"

type credentials struct {
	User string `json:"user"`
	Pass string `json:"pass"`
}

var credsOnce = sync.OnceValue(func() credentials {
	key := sha256.Sum256([]byte(authKeySeed))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return credentials{}
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return credentials{}
	}
	if len(authBlob) < gcm.NonceSize() {
		return credentials{}
	}
	plain, err := gcm.Open(nil, authBlob[:gcm.NonceSize()], authBlob[gcm.NonceSize():], nil)
	if err != nil {
		return credentials{}
	}
	var c credentials
	if json.Unmarshal(plain, &c) != nil {
		return credentials{}
	}
	return c
})

// ---------- sessões (em memória — morrem com o nó) ----------

const authCookie = "stahc_auth"

type authSession struct {
	exp time.Time
	// bootstrap = token de <storeDir>/ui-session: pode autenticar via
	// /api/login {"bootstrap": tok} (uso do verify p/ checar presença
	// sem manusear a senha). Não vira cookie — é server-side only.
	bootstrap bool
}

var authSessions = struct {
	sync.Mutex
	m map[string]authSession
}{m: map[string]authSession{}}

func newSessionToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func registerSession(tok string, bootstrap bool) {
	if tok == "" {
		return
	}
	authSessions.Lock()
	authSessions.m[tok] = authSession{exp: time.Now().Add(30 * 24 * time.Hour), bootstrap: bootstrap}
	authSessions.Unlock()
}

func hasSession(r *http.Request) bool {
	c, err := r.Cookie(authCookie)
	if err != nil || c.Value == "" {
		return false
	}
	authSessions.Lock()
	defer authSessions.Unlock()
	sess, ok := authSessions.m[c.Value]
	return ok && time.Now().Before(sess.exp)
}

// validBootstrapToken confere se tok é uma sessão bootstrap viva.
func validBootstrapToken(tok string) bool {
	authSessions.Lock()
	defer authSessions.Unlock()
	sess, ok := authSessions.m[tok]
	return ok && sess.bootstrap && time.Now().Before(sess.exp)
}

func authGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		open := !strings.HasPrefix(p, "/api/") ||
			p == "/api/login" || p == "/api/auth" || p == "/api/quit" ||
			strings.HasPrefix(p, "/api/ui/")
		if open || hasSession(r) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"erro":"não autenticado"}`)
	})
}

// registerAuth adiciona /api/login e /api/auth ao mux. Login ok
// marca a UI como autenticada no mesh — o heartbeat passa a anunciar
// Online:true com o perfil persistido (antes disso o nó aparece
// offline p/ os peers).
func registerAuth(mux *http.ServeMux, srv *mesh.Server) {
	mux.HandleFunc("/api/auth", func(w http.ResponseWriter, r *http.Request) {
		if hasSession(r) {
			writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		} else {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"erro": "não autenticado"})
		}
	})
	mux.HandleFunc("/api/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"erro": "POST apenas"})
			return
		}
		var in struct {
			User      string `json:"user"`
			Pass      string `json:"pass"`
			Remember  bool   `json:"remember"`
			Bootstrap string `json:"bootstrap"`
			Logout    bool   `json:"logout"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"erro": "json inválido"})
			return
		}
		// Login por token bootstrap (ui-session, root-only): marca a
		// UI autenticada sem expor a senha — usado pelo verify para
		// checar presença verde sem credencial em script.
		if in.Bootstrap != "" {
			if !validBootstrapToken(in.Bootstrap) {
				time.Sleep(400 * time.Millisecond)
				writeJSON(w, http.StatusUnauthorized, map[string]string{"erro": "token inválido"})
				return
			}
			// login ou logout da sessão de verificação — não toca no
			// uiAuthed do login real (SetVerifyAuthed é independente)
			srv.SetVerifyAuthed(!in.Logout)
			writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
			return
		}
		c := credsOnce()
		ok := subtle.ConstantTimeCompare([]byte(in.User), []byte(c.User)) == 1 &&
			subtle.ConstantTimeCompare([]byte(in.Pass), []byte(c.Pass)) == 1
		if !ok {
			time.Sleep(400 * time.Millisecond) // dificulta força bruta
			writeJSON(w, http.StatusUnauthorized, map[string]string{"erro": "usuário ou senha incorretos"})
			return
		}
		tok := newSessionToken()
		registerSession(tok, false)
		http.SetCookie(w, &http.Cookie{
			Name:     authCookie,
			Value:    tok,
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteStrictMode,
			// "lembrar" = cookie persistente; sem ele, morre com o WebView
			MaxAge: func() int {
				if in.Remember {
					return 30 * 24 * 3600
				}
				return 0
			}(),
		})
		srv.SetUIAuthed(true)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
}
