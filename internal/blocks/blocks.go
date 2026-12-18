// Package blocks gerencia a blocklist local de ip_fixo do membro:
// mensagens e presença de peers bloqueados são descartadas na mesh.
package blocks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type List struct {
	path  string
	mu    sync.Mutex
	ips   map[string]bool
	mtime time.Time
}

// DefaultPath retorna ~/.config/stahc/blocks.json.
func DefaultPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "stahc", "blocks.json"), nil
}

// Open carrega (ou prepara) a blocklist.
func Open(path string) (*List, error) {
	l := &List{path: path, ips: map[string]bool{}}
	l.reload()
	return l, nil
}

func (l *List) reload() {
	fi, err := os.Stat(l.path)
	if err != nil {
		return
	}
	if fi.ModTime().Equal(l.mtime) {
		return
	}
	raw, err := os.ReadFile(l.path)
	if err != nil {
		return
	}
	var data struct {
		IPs []string `json:"ips"`
	}
	if json.Unmarshal(raw, &data) == nil {
		l.ips = map[string]bool{}
		for _, ip := range data.IPs {
			l.ips[ip] = true
		}
	}
	l.mtime = fi.ModTime()
}

// Contains reporta se o ip está bloqueado (relê o arquivo se mudou).
func (l *List) Contains(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reload()
	return l.ips[ip]
}

// All retorna os ips bloqueados.
func (l *List) All() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reload()
	out := make([]string, 0, len(l.ips))
	for ip := range l.ips {
		out = append(out, ip)
	}
	return out
}

// Add bloqueia um ip e persiste.
func (l *List) Add(ip string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ips[ip] = true
	return l.save()
}

// Remove desbloqueia um ip e persiste.
func (l *List) Remove(ip string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.ips, ip)
	return l.save()
}

func (l *List) save() error {
	ips := make([]string, 0, len(l.ips))
	for ip := range l.ips {
		ips = append(ips, ip)
	}
	data, err := json.MarshalIndent(struct {
		IPs []string `json:"ips"`
	}{IPs: ips}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(l.path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(l.path, data, 0o600)
}
