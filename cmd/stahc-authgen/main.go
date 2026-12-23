// stahc-authgen gera internal/ui/auth.dat — blob AES-256-GCM com as
// credenciais do login da UI. Uso:
//
//	go run ./cmd/stahc-authgen -user user -pass 484501
//
// A chave é sha256(authKeySeed) — a mesma constante de internal/ui/auth.go.
package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"os"
)

func main() {
	user := flag.String("user", "user", "usuário do login")
	pass := flag.String("pass", "", "senha do login (obrigatória)")
	out := flag.String("out", "internal/ui/auth.dat", "arquivo de saída")
	flag.Parse()
	if *pass == "" {
		fmt.Fprintln(os.Stderr, "informe -pass")
		os.Exit(2)
	}
	key := sha256.Sum256([]byte("stahc-auth-key-v1"))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		panic(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		panic(err)
	}
	plain, _ := json.Marshal(map[string]string{"user": *user, "pass": *pass})
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		panic(err)
	}
	blob := append(nonce, gcm.Seal(nil, nonce, plain, nil)...)
	if err := os.WriteFile(*out, blob, 0600); err != nil {
		panic(err)
	}
	fmt.Printf("auth.dat gerado (%d bytes) → %s\n", len(blob), *out)
}
