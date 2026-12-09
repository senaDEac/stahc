// Package transport abstrai o transporte da malha.
//
// Estado atual: stub. O plano (relatorio §2.5) é wireguard-go +
// gVisor netstack com IP fixo fd00:stahc::X, e todo o tráfego stahc
// dentro do túnel. Este pacote concentrará essa implementação.
package transport

// Transport é o canal de mensagens entre peers.
// As implementações futuras: WireGuard embutido (primário),
// SSH/TCP direto (bootstrap/admin).
type Transport interface {
	// Send entrega um envelope serializado a um peer.
	Send(peerAddr string, data []byte) error
	// Recv aguarda o próximo envelope de qualquer peer.
	Recv() (peerAddr string, data []byte, err error)
	// Close encerra o transporte.
	Close() error
}
