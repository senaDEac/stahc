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

var authSessions = struct {
	sync.Mutex
	m map[string]time.Time
}{m: map[string]time.Time{}}

func newSessionToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func hasSession(r *http.Request) bool {
	c, err := r.Cookie(authCookie)
	if err != nil || c.Value == "" {
		return false
	}
	authSessions.Lock()
	defer authSessions.Unlock()
	exp, ok := authSessions.m[c.Value]
	if !ok || time.Now().After(exp) {
		return false
	}
	return true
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

// registerAuth adiciona /api/login e /api/auth ao mux.
func registerAuth(mux *http.ServeMux) {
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
			User     string `json:"user"`
			Pass     string `json:"pass"`
			Remember bool   `json:"remember"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"erro": "json inválido"})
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
		authSessions.Lock()
		authSessions.m[tok] = time.Now().Add(30 * 24 * time.Hour)
		authSessions.Unlock()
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
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
}
