//go:build linux

package wg

import (
	"encoding/base64"
	"errors"
	"fmt"

	"golang.zx2c4.com/wireguard/tun"
)

// NewNodeFromFD cria o dispositivo WireGuard sobre um fd de túnel já
// aberto — usado no Android, onde o VpnService.establish() devolve o
// ParcelFileDescriptor que vira o TUN do app (CreateUnmonitoredTUNFromFD
// não usa netlink nem seta MTU: IP/rotas/MTU são configurados pelo
// VpnService.Builder no lado Java).
//
// fd é o descritor emprestado pelo chamador — o app deve manter o
// ParcelFileDescriptor vivo enquanto o nó existir.
func NewNodeFromFD(name string, fd int, privKeyB64 string, listenPort int) (*Node, error) {
	priv, err := base64.StdEncoding.DecodeString(privKeyB64)
	if err != nil || len(priv) != 32 {
		return nil, errors.New("chave privada WG inválida (base64, 32 bytes)")
	}
	tunDev, tunName, err := tun.CreateUnmonitoredTUNFromFD(fd)
	if err != nil {
		return nil, fmt.Errorf("tun from fd: %w", err)
	}
	if tunName != "" {
		name = tunName
	}
	n, err := newNodeFromDevice(name, tunDev, priv, listenPort)
	if err != nil {
		tunDev.Close()
		return nil, err
	}
	return n, nil
}
