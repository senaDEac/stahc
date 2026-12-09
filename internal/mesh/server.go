// Package mesh implementa a camada de aplicação sobre o túnel WG:
// chat 1:1 e troca de peers (PEER_EXCHANGE) com hot-add no dispositivo.
package mesh

import (
	"fmt"
	"net"
	"os"
	"sync"

	"stahc/internal/protocol"
	pb "stahc/internal/protocol/pb"
	"stahc/internal/transport/wg"
)

// Server atende envelopes dentro do túnel e mantém a tabela WG
// sincronizada com os peers conhecidos.
type Server struct {
	node  *wg.Node
	myIP  string // fd00:57ac::X deste membro
	port  int    // porta TCP da malha (para re-anunciar)
	peers map[string]*pb.PeerInfo
	mu    sync.Mutex
}

// NewServer cria o servidor de malha. peersIniciais são configurados
// no WG pelo chamador (join/wg); aqui servem só para dedup de anúncios.
func NewServer(node *wg.Node, myIP string, port int, peersIniciais []*pb.PeerInfo) *Server {
	s := &Server{node: node, myIP: myIP, port: port, peers: map[string]*pb.PeerInfo{}}
	for _, p := range peersIniciais {
		if p.IpFixo != "" {
			s.peers[p.IpFixo] = p
		}
	}
	return s
}

// Peers retorna os peers conhecidos (cópia).
func (s *Server) Peers() []*pb.PeerInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*pb.PeerInfo, 0, len(s.peers))
	for _, p := range s.peers {
		out = append(out, p)
	}
	return out
}

// Addr do listener de malha para um IP fixo.
func Addr(ipFixo string, port int) string {
	return fmt.Sprintf("[%s]:%d", ipFixo, port)
}

// Serve escuta envelopes até ln fechar. Despacha por tipo:
// PEER_EXCHANGE → hot-add no WG; MSG_1TO1 → log no console.
func (s *Server) Serve(ln net.Listener) error {
	for c := range protocol.AcceptLoop(ln) {
		go s.handleConn(c)
	}
	return nil
}

func (s *Server) handleConn(c *protocol.Conn) {
	defer c.Close()
	for {
		env, err := c.Recv()
		if err != nil {
			return
		}
		switch env.Tipo {
		case pb.MessageType_PEER_EXCHANGE:
			p := &pb.PeerInfo{}
			if err := protocol.DecodePayload(env, p); err == nil {
				s.addPeer(p)
			}
		case pb.MessageType_MSG_1TO1:
			m := &pb.ChatMessage{}
			if err := protocol.DecodePayload(env, m); err == nil {
				fmt.Fprintf(os.Stderr, "[%s] %s\n", m.De, m.Texto)
			}
		}
	}
}

// Learn injeta um PeerInfo aprendido por outro canal (ex.: resgate
// no bootstrap) — equivale a recebê-lo via PEER_EXCHANGE.
func (s *Server) Learn(p *pb.PeerInfo) { s.addPeer(p) }

// addPeer registra e configura um peer anunciado. Idempotente por IP fixo.
func (s *Server) addPeer(p *pb.PeerInfo) {
	if p.IpFixo == "" || p.IpFixo == s.myIP || p.WgPubkey == "" {
		return
	}
	s.mu.Lock()
	if old, ok := s.peers[p.IpFixo]; ok && old.WgPubkey == p.WgPubkey {
		s.mu.Unlock()
		return // já conhecido
	}
	s.peers[p.IpFixo] = p
	s.mu.Unlock()

	cidr := p.IpFixo + "/128"
	if p.Endpoint != "" {
		if err := s.node.AddPeer(p.WgPubkey, p.Endpoint, cidr, 25); err != nil {
			fmt.Fprintf(os.Stderr, "peer %s: %v\n", p.IpFixo, err)
			return
		}
	}
	if err := s.node.AddRoute(cidr); err != nil {
		fmt.Fprintf(os.Stderr, "rota %s: %v\n", cidr, err)
	}

	// Gossip: repassa o peer novo aos demais conhecidos — propaga
	// a malha sem servidor central (relatorio §3.4).
	for _, q := range s.Peers() {
		if q.IpFixo != p.IpFixo {
			go Announce(p, q.IpFixo, s.port)
		}
	}
}

// Announce envia nosso PeerInfo para um peer (dial no IP:porta da malha).
func Announce(my *pb.PeerInfo, peerIP string, port int) error {
	c, err := protocol.Dial(Addr(peerIP, port))
	if err != nil {
		return err
	}
	defer c.Close()
	env, err := protocol.NewEnvelope(pb.MessageType_PEER_EXCHANGE, 1, my, "")
	if err != nil {
		return err
	}
	return c.Send(env)
}
