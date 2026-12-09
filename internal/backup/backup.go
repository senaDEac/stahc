// Package backup implementa o backup criptografado do membro
// (relatorio §2.2): bundle JSON com identidade, estado WG e peers,
// cifrado AES-256-GCM com chave derivada da frase de recuperação
// via Argon2id. O arquivo pode viver na nuvem do próprio usuário —
// sem a frase é irrecuperável por design.
package backup

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	magic   = "STAHCBKP1"
	version = 1

	argonTime    = 3
	argonMemory  = 64 * 1024 // KiB
	argonThreads = 4
	keyLen       = 32

	saltSize  = 16
	nonceSize = 12 // GCM standard
	phraseLen = 12 // palavras BIP39 -> ~132 bits
)

// Bundle é o conteúdo criptografado do backup.
type Bundle struct {
	IdentityPEM string          `json:"identity_pem,omitempty"`
	MemberState json.RawMessage `json:"member_state,omitempty"`
	Created     int64           `json:"created"`
}

// Phrase gera uma frase de recuperação nova (12 palavras BIP39).
func Phrase() (string, error) {
	var b [phraseLen]uint16
	for i := range b {
		var raw [2]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return "", err
		}
		// 2048 não é potência de 2 — rejection sampling simples:
		// usa 2 bytes e descarta valores >= 63488 (31*2048).
		for {
			v := int(raw[0])<<8 | int(raw[1])
			if v < 63488 {
				b[i] = uint16(v % len(wordlist))
				break
			}
			if _, err := rand.Read(raw[:]); err != nil {
				return "", err
			}
		}
	}
	words := make([]string, phraseLen)
	for i, w := range b {
		words[i] = wordlist[w]
	}
	return strings.Join(words, " "), nil
}

// NormalizePhrase canonicaliza a frase para derivação de chave:
// minúsculas, espaços colapsados, sem acentos não é necessário
// (wordlist é ASCII).
func NormalizePhrase(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func deriveKey(phrase string, salt []byte) []byte {
	return argon2.IDKey([]byte(NormalizePhrase(phrase)), salt, argonTime, argonMemory, argonThreads, keyLen)
}

// Seal cifra o bundle e devolve o arquivo .stahcbkp.
func Seal(bundle *Bundle, phrase string) ([]byte, error) {
	raw, err := json.Marshal(bundle)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, saltSize)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(deriveKey(phrase, salt))
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, nonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(magic)+1+saltSize+nonceSize+len(raw)+gcm.Overhead())
	out = append(out, magic...)
	out = append(out, byte(version))
	out = append(out, salt...)
	out = append(out, nonce...)
	out = gcm.Seal(out, nonce, raw, nil)
	return out, nil
}

// Open abre um arquivo .stahcbkp com a frase de recuperação.
func Open(data []byte, phrase string) (*Bundle, error) {
	if len(data) < len(magic)+1+saltSize+nonceSize {
		return nil, errors.New("arquivo de backup truncado")
	}
	if string(data[:len(magic)]) != magic {
		return nil, errors.New("não é um backup stahc")
	}
	if data[len(magic)] != version {
		return nil, fmt.Errorf("versão de backup não suportada: %d", data[len(magic)])
	}
	off := len(magic) + 1
	salt := data[off : off+saltSize]
	off += saltSize
	nonce := data[off : off+nonceSize]
	off += nonceSize

	block, err := aes.NewCipher(deriveKey(phrase, salt))
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	raw, err := gcm.Open(nil, nonce, data[off:], nil)
	if err != nil {
		return nil, errors.New("frase incorreta ou arquivo corrompido")
	}
	var b Bundle
	if err := json.Unmarshal(raw, &b); err != nil {
		return nil, err
	}
	return &b, nil
}

// PhraseFromString valida que a frase tem o tamanho esperado.
func PhraseFromString(s string) (string, error) {
	n := len(strings.Fields(s))
	if n != phraseLen {
		return "", fmt.Errorf("frase deve ter %d palavras (tem %d)", phraseLen, n)
	}
	return NormalizePhrase(s), nil
}
