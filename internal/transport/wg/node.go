// Package wg implementa o transporte WireGuard embutido (relatorio §2.5).
// PoC: TUN real no Linux; netstack/gVisor virá para Android/mobile.
package wg

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"golang.org/x/crypto/curve25519"
	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun"
)

// Node é um dispositivo WireGuard em userspace.
type Node struct {
	name   string
	dev    *device.Device
	tunDev tun.Device
	priv   []byte // Curve25519, base64-decoded
}

// NewNode cria o dispositivo. privKeyB64 é a chave privada WireGuard
// (NÃO a Ed25519 de identidade — são chaves distintas por design).
func NewNode(name string, privKeyB64 string, listenPort int) (*Node, error) {
	priv, err := base64.StdEncoding.DecodeString(privKeyB64)
	if err != nil || len(priv) != 32 {
		return nil, errors.New("chave privada WG inválida (base64, 32 bytes)")
	}

	tunDev, err := tun.CreateTUN(name, device.DefaultMTU)
	if err != nil {
		return nil, fmt.Errorf("create tun: %w", err)
	}

	logger := device.NewLogger(device.LogLevelError, "stahc:"+name)
	dev := device.NewDevice(tunDev, conn.NewDefaultBind(), logger)

	// UAPI do wireguard-go usa chaves em hex (wg(8)).
	privHex := hex.EncodeToString(priv)
	cfg := fmt.Sprintf("private_key=%s\nlisten_port=%d\n", privHex, listenPort)
	if err := dev.IpcSet(cfg); err != nil {
		tunDev.Close()
		return nil, fmt.Errorf("ipcset: %w", err)
	}
	dev.Up()

	return &Node{name: name, dev: dev, tunDev: tunDev, priv: priv}, nil
}

// GenKey gera um par de chaves WireGuard (Curve25519) — equivalente
// ao `wg genkey`. A privada é 32 bytes aleatórios; a pública é
// X25519(priv, basepoint).
func GenKey() (privB64, pubB64 string, err error) {
	var priv [32]byte
	if _, err = rand.Read(priv[:]); err != nil {
		return "", "", err
	}
	var basepoint [32]byte
	basepoint[0] = 9
	pub, err := curve25519.X25519(priv[:], basepoint[:])
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(priv[:]),
		base64.StdEncoding.EncodeToString(pub), nil
}

// AddPeer configura um peer: pubKeyB64 do remoto, endpoint host:port,
// allowedIP no formato CIDR (ex.: fd00:57ac::2/128), keepalive em segundos.
func (n *Node) AddPeer(pubKeyB64, endpoint, allowedIP string, keepaliveSec int) error {
	raw, err := base64.StdEncoding.DecodeString(pubKeyB64)
	if err != nil || len(raw) != 32 {
		return errors.New("chave pública WG inválida (base64, 32 bytes)")
	}
	cfg := fmt.Sprintf("public_key=%s\nreplace_allowed_ips=true\nallowed_ip=%s\nendpoint=%s\npersistent_keepalive_interval=%d\n",
		hex.EncodeToString(raw), allowedIP, endpoint, keepaliveSec)
	if err := n.dev.IpcSet(cfg); err != nil {
		return fmt.Errorf("ipcset peer: %w", err)
	}
	return nil
}

// PublicKey retorna a chave pública WireGuard deste nó (base64).
func (n *Node) PublicKey() (string, error) {
	// device não expõe pubkey diretamente; derivamos da privada
	// via device.NewPrivateKey? API pública: usar IpcGet.
	res, err := n.dev.IpcGet()
	if err != nil {
		return "", err
	}
	for _, line := range splitLines(res) {
		if len(line) > 13 && line[:13] == "public_key=" {
			// IpcGet retorna hex; normalizamos para base64
			raw, err := hex.DecodeString(line[13:])
			if err != nil {
				return "", err
			}
			return base64.StdEncoding.EncodeToString(raw), nil
		}
	}
	return "", errors.New("public_key não encontrado no IpcGet")
}

var errNotSupported = errors.New("não suportado nesta plataforma")

// Wait bloqueia até o device ser encerrado (Sinal de vida do PoC).
func (n *Node) Wait() {
	// device.Up() já roda em goroutines; bloqueamos num canal
	// simples até Close(). Para o PoC basta dormir — o processo
	// fica vivo enquanto main não retornar.
	select {}
}

// Close derruba o dispositivo e o TUN.
func (n *Node) Close() {
	n.dev.Close()
	if n.tunDev != nil {
		n.tunDev.Close()
	}
}

func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

var _ = time.Second // reservado para keepalive default futuro
