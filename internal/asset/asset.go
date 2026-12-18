// Package asset implementa assets content-addressed (relatorio §3.8):
// arquivos vivem em ~/.config/stahc/assets/<sha256-hex> e são servidos
// sob demanda via ASSET_REQUEST/ASSET_DATA na malha.
package asset

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
)

// Dir retorna o diretório de assets do usuário.
func Dir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "stahc", "assets"), nil
}

// Hash retorna o sha256-hex do conteúdo — endereço do asset.
func Hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Store grava dados no diretório de assets sob o hash. Idempotente.
func Store(data []byte) (hash string, path string, err error) {
	hash = Hash(data)
	dir, err := Dir()
	if err != nil {
		return "", "", err
	}
	path = filepath.Join(dir, hash)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", err
	}
	if _, err := os.Stat(path); err == nil {
		return hash, path, nil // já existe
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return "", "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", "", err
	}
	return hash, path, nil
}

// Import copia um arquivo local para o store e devolve o hash.
func Import(src string) (hash string, size int64, err error) {
	f, err := os.Open(src)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return "", 0, err
	}
	hash, _, err = Store(data)
	return hash, int64(len(data)), err
}

// Path localiza um asset pelo hash.
func Path(hash string) (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	p := filepath.Join(dir, hash)
	if _, err := os.Stat(p); err != nil {
		return "", fmt.Errorf("asset %s não encontrado", hash)
	}
	return p, nil
}

// List retorna os hashes disponíveis localmente.
func List() ([]string, error) {
	dir, err := Dir()
	if err != nil {
		return nil, err
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if !e.IsDir() {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out, nil
}
