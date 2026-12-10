// Package crypto implementa a identidade Ed25519 do peer.
// A chave privada nunca sai da máquina (docs/protocolo.md §2.2).
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const (
	keyFile    = "identity.key"
	keyBitSize = ed25519.PrivateKeySize
)

// Identity é o par de chaves Ed25519 do peer.
type Identity struct {
	priv ed25519.PrivateKey
	pub  ed25519.PublicKey
}

// Dir retorna o diretório de dados do stahc (~/.config/stahc ou $STAHC_HOME).
func Dir() (string, error) {
	if d := os.Getenv("STAHC_HOME"); d != "" {
		return d, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "stahc"), nil
}

// Generate cria um novo par de chaves.
func Generate() (*Identity, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	return &Identity{priv: priv, pub: pub}, nil
}

// IdentityPath retorna o caminho do arquivo de identidade em Dir().
func IdentityPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, keyFile), nil
}

// LoadOrCreate carrega a identidade de Dir() ou gera uma nova.
func LoadOrCreate() (*Identity, error) {
	path, err := IdentityPath()
	if err != nil {
		return nil, err
	}

	raw, err := os.ReadFile(path)
	if err == nil {
		return parsePrivateKey(raw)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	id, err := Generate()
	if err != nil {
		return nil, err
	}
	if err := id.Save(path); err != nil {
		return nil, err
	}
	return id, nil
}

// Save grava a chave privada em PEM (0600) no path informado.
func (id *Identity) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, id.MarshalPEM(), 0o600)
}

// MarshalPEM retorna a chave privada em PEM — mesmo formato de Save,
// para transporte em memória (ex.: convite-pacote).
func (id *Identity) MarshalPEM() []byte {
	block := &pem.Block{Type: "STAHC ED25519 PRIVATE KEY", Bytes: id.priv}
	return pem.EncodeToMemory(block)
}

// ParseIdentity decodifica uma Identity a partir de PEM no formato de Save.
func ParseIdentity(pemBytes []byte) (*Identity, error) {
	return parsePrivateKey(pemBytes)
}

func parsePrivateKey(raw []byte) (*Identity, error) {
	block, _ := pem.Decode(raw)
	if block == nil || len(block.Bytes) != keyBitSize {
		return nil, errors.New("chave privada inválida")
	}
	priv := ed25519.PrivateKey(block.Bytes)
	return &Identity{priv: priv, pub: priv.Public().(ed25519.PublicKey)}, nil
}

// PublicKeyB64 retorna a chave pública em base64 (stdlib, url-safe).
func (id *Identity) PublicKeyB64() string {
	return base64.RawURLEncoding.EncodeToString(id.pub)
}

// PublicKeyFromB64 decodifica uma chave pública em base64.
func PublicKeyFromB64(s string) (ed25519.PublicKey, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("chave pública inválida: %w", err)
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, errors.New("tamanho de chave pública inválido")
	}
	return ed25519.PublicKey(raw), nil
}

// Sign assina msg com a chave privada.
func (id *Identity) Sign(msg []byte) []byte {
	return ed25519.Sign(id.priv, msg)
}

// Verify checa uma assinatura Ed25519 contra a chave pública em base64.
func Verify(pubB64 string, msg, sig []byte) error {
	pub, err := PublicKeyFromB64(pubB64)
	if err != nil {
		return err
	}
	if !ed25519.Verify(pub, msg, sig) {
		return errors.New("assinatura inválida")
	}
	return nil
}

// StoreKey deriva uma chave AES-256 de 32 bytes da semente Ed25519 —
// usada para cifrar dados locais em repouso (outbox, histórico).
func (id *Identity) StoreKey() [32]byte {
	return sha256.Sum256(id.priv.Seed())
}

// storeMagic prefixa blobs cifrados em repouso.
var storeMagic = []byte("STAHCENC1")

// EncryptStore cifra plain com AES-256-GCM. Formato: magic|nonce|ct.
func EncryptStore(key [32]byte, plain []byte) ([]byte, error) {
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(storeMagic)+len(nonce)+len(plain)+gcm.Overhead())
	out = append(out, storeMagic...)
	out = append(out, nonce...)
	return gcm.Seal(out, nonce, plain, nil), nil
}

// DecryptStore reverte EncryptStore. Retorna erro se não for blob cifrado.
func DecryptStore(key [32]byte, blob []byte) ([]byte, error) {
	if len(blob) < len(storeMagic)+12 || string(blob[:len(storeMagic)]) != string(storeMagic) {
		return nil, errors.New("blob não cifrado ou corrompido")
	}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := blob[len(storeMagic) : len(storeMagic)+gcm.NonceSize()]
	return gcm.Open(nil, nonce, blob[len(storeMagic)+gcm.NonceSize():], nil)
}
