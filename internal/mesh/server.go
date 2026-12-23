// Package mesh implementa a camada de aplicação sobre o túnel WG:
// chat 1:1 e troca de peers (PEER_EXCHANGE) com hot-add no dispositivo.
package mesh

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/protobuf/encoding/protojson"

	"stahc/internal/asset"
	"stahc/internal/blocks"
	"stahc/internal/crypto"
	"stahc/internal/protocol"
	pb "stahc/internal/protocol/pb"
	"stahc/internal/transport/wg"
	"stahc/internal/version"
)

// Server atende envelopes dentro do túnel e mantém a tabela WG
// sincronizada com os peers conhecidos.
type Server struct {
	node  *wg.Node
	myIP  string // fd00:57ac::X deste membro
	port  int    // porta TCP da malha (para re-anunciar)
	peers map[string]*pb.PeerInfo
	mu    sync.Mutex

	self        *pb.PeerInfo               // nossa identidade WG (para heartbeat)
	presence    map[string]time.Time       // último sinal de vida por ip_fixo
	online      map[string]bool            // último estado reportado
	offline     map[string]time.Time       // desde quando está offline (para eviction)
	assets      map[string]*assetRx        // assets sendo recebidos por hash
	providers   map[string]map[string]bool // hash -> ip_fixo que anunciaram ter
	blocks      *blocks.List               // blocklist local de ip_fixo
	knownBlocks map[string]bool            // snapshot da blocklist no último sync (block/unblock)
	signer      *crypto.Identity           // identidade Ed25519 (assina BLOCK_NOTICE)

	outbox          map[string][]*pb.Envelope // MSG_1TO1 pendentes por ip_fixo (store-and-forward)
	seenMsgs        map[string]bool           // msg_ids já entregues (dedup)
	presenceTimeout time.Duration             // janela de online (3× heartbeat)
	storeDir        string                    // ~/.config/stahc — outbox.json + history.jsonl
	updateAssetHash string                    // sha256 do pacote de update (asset gossip)
	updateNotas     string                    // notas da versão anunciada
	releaseSigner   *crypto.Identity          // chave de release local (assina notices)
	releasePub      string                    // pubkey de release confiável ("" = aceita tudo, PoC)
	chatHook        func(ChatEvent)           // callback p/ UI (nil = só stderr)
	messageHook     func(ChatEvent)           // callback p/ toast de mensagem (nil = só stderr)
	presenceHook    func(ipFixo string)       // callback p/ offline→online (nil = só stderr)
	contacts        *blocks.List              // contatos locais (contacts.json)
	groups          *blocks.List              // grupos locais (groups.json)
	groupACLs       map[string]*groupACL      // roster por grupo (GROUP_NOTICE)
	aclLoaded       bool
	outboxLoaded    bool // outbox.json já carregado (após signer+dir)

	peerProfiles   map[string]peerProfile // último alias/psm/status por ip (peer-profiles.json)
	profilesLoaded bool

	evictAfter time.Duration // offline por mais que isso → remove da tabela

	// Autenticação da UI local — enquanto nenhuma das duas estiver
	// ativa, o heartbeat anuncia Online:false (presença = "offline"
	// p/ peers) e o gossip periódico de updates fica suspenso.
	//   uiAuthed:    login real na tela (user/senha)
	//   verifyAuthed: bootstrap-login do stahc-verify (ui-session) —
	//                o verify desloga no fim para não deixar o nó
	//                "online" sem ninguém ter logado de verdade.
	uiAuthed     atomic.Bool
	verifyAuthed atomic.Bool
}

// UIAuthed reporta se a UI local está autenticada (login real ou
// sessão de verificação ativa).
func (s *Server) UIAuthed() bool { return s.uiAuthed.Load() || s.verifyAuthed.Load() }

// SetUIAuthed marca/desmarca o login real da UI. Na transição do
// estado efetivo dispara sendPresenceAll — os peers veem o online (com
// o perfil persistido do alias.json) ou o offline na hora.
func (s *Server) SetUIAuthed(v bool) { s.setAuthedFlag(&s.uiAuthed, v) }

// SetVerifyAuthed idem para a sessão bootstrap do verify — não afeta
// um login real ativo (o efetivo só cai se nenhuma das duas valer).
func (s *Server) SetVerifyAuthed(v bool) { s.setAuthedFlag(&s.verifyAuthed, v) }

func (s *Server) setAuthedFlag(f *atomic.Bool, v bool) {
	was := s.UIAuthed()
	f.Store(v)
	if s.UIAuthed() != was {
		go s.sendPresenceAll()
	}
}

// NewServer cria o servidor de malha. peersIniciais são configurados
// no WG pelo chamador (join/wg); aqui servem só para dedup de anúncios.
func NewServer(node *wg.Node, myIP string, port int, peersIniciais []*pb.PeerInfo) *Server {
	s := &Server{
		node: node, myIP: myIP, port: port,
		peers:     map[string]*pb.PeerInfo{},
		outbox:    map[string][]*pb.Envelope{},
		seenMsgs:  map[string]bool{},
		presence:  map[string]time.Time{},
		online:    map[string]bool{},
		offline:   map[string]time.Time{},
		providers: map[string]map[string]bool{},
	}
	s.evictAfter = 10 * time.Minute
	for _, p := range peersIniciais {
		if p.IpFixo != "" {
			s.peers[p.IpFixo] = p
		}
	}
	return s
}

// SetStoreDir aponta o diretório de estado (~/.config/stahc) e
// carrega a outbox persistida, se houver.
// groupACL é o roster de um grupo: admin fixo + papéis por ip_fixo.
// Persistido em group_acl.json; populado por GROUP_NOTICE assinado.
type groupACL struct {
	AdminIP  string            `json:"admin_ip"`
	AdminPub string            `json:"admin_pub"`
	Membros  map[string]string `json:"membros"` // ip_fixo → "admin"|"secretario"|"membro"
}

func (s *Server) SetStoreDir(dir string) {
	s.storeDir = dir
	s.loadOutbox()
	s.loadGroupACL()
}

// loadGroupACL carrega os rosters persistidos (group_acl.json).
func (s *Server) loadGroupACL() {
	if s.storeDir == "" || s.aclLoaded {
		return
	}
	s.aclLoaded = true
	raw, err := os.ReadFile(filepath.Join(s.storeDir, "group_acl.json"))
	if err != nil {
		return
	}
	var data map[string]*groupACL
	if json.Unmarshal(raw, &data) == nil {
		s.groupACLs = data
	}
}

// saveGroupACL persiste os rosters (tmp+rename, 0600).
func (s *Server) saveGroupACL() {
	if s.storeDir == "" || s.groupACLs == nil {
		return
	}
	raw, err := json.Marshal(s.groupACLs)
	if err != nil {
		return
	}
	path := filepath.Join(s.storeDir, "group_acl.json")
	tmp := path + ".tmp"
	if os.WriteFile(tmp, raw, 0o600) == nil {
		os.Rename(tmp, path)
	}
}

// aclMemberOf reporta se meu ip consta no roster do grupo.
// Sem roster conhecido → aberto (transição); com roster → só membros.
func (s *Server) aclMemberOf(grupo string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	acl, ok := s.groupACLs[grupo]
	if !ok || acl == nil {
		return true
	}
	_, member := acl.Membros[s.myIP]
	return member
}

// learnGroupAdmin registra o criador do grupo na primeira MSG_GROUP
// assinada vista — a assinatura autentica o ip_fixo do admin (TOFU).
func (s *Server) learnGroupAdmin(grupo, de, pub string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.groupACLs == nil {
		s.groupACLs = map[string]*groupACL{}
	}
	if _, ok := s.groupACLs[grupo]; ok {
		return
	}
	s.groupACLs[grupo] = &groupACL{
		AdminIP: de, AdminPub: pub,
		Membros: map[string]string{de: "admin"},
	}
	s.saveGroupACL()
}

// loadOutbox carrega a fila persistida uma única vez — precisa rodar
// depois de SetSigner (chave de cifragem) e SetStoreDir (caminho).
func (s *Server) loadOutbox() {
	if s.storeDir == "" || s.outboxLoaded {
		return
	}
	s.outboxLoaded = true
	raw, err := os.ReadFile(filepath.Join(s.storeDir, "outbox.json"))
	if err != nil {
		return
	}
	if s.signer != nil && len(raw) >= 8 && string(raw[:8]) == "STAHCENC" {
		dec, err := crypto.DecryptStore(s.signer.StoreKey(), raw)
		if err != nil {
			return // chave errada — não carrega lixo
		}
		raw = dec
	}
	var data map[string][]struct {
		De, Para, Texto, MsgID string
		Ts                     int64
	}
	if json.Unmarshal(raw, &data) != nil {
		return
	}
	for ip, msgs := range data {
		for _, m := range msgs {
			env, err := protocol.NewEnvelope(pb.MessageType_MSG_1TO1, 1,
				&pb.ChatMessage{De: m.De, Para: m.Para, Texto: m.Texto, Ts: m.Ts}, m.MsgID)
			if err == nil {
				s.outbox[ip] = append(s.outbox[ip], env)
			}
		}
	}
}

// saveOutbox persiste a fila (tmp+rename, 0600).
func (s *Server) saveOutbox() {
	if s.storeDir == "" {
		return
	}
	type item struct {
		De, Para, Texto, MsgID string
		Ts                     int64
	}
	data := map[string][]item{}
	for ip, q := range s.outbox {
		for _, env := range q {
			m := &pb.ChatMessage{}
			if protocol.DecodePayload(env, m) != nil {
				continue
			}
			data[ip] = append(data[ip], item{m.De, m.Para, m.Texto, env.MsgId, m.Ts})
		}
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return
	}
	if s.signer != nil {
		if enc, err := crypto.EncryptStore(s.signer.StoreKey(), raw); err == nil {
			raw = enc
		}
	}
	path := filepath.Join(s.storeDir, "outbox.json")
	tmp := path + ".tmp"
	if os.WriteFile(tmp, raw, 0o600) == nil {
		os.Rename(tmp, path)
	}
}

// logHistory anexa a mensagem entregue/recebida em history.jsonl.
func (s *Server) logHistory(dir string, m *pb.ChatMessage, msgID string) {
	if s.storeDir == "" {
		return
	}
	raw, _ := json.Marshal(map[string]any{
		"dir": dir, "de": m.De, "para": m.Para,
		"texto": m.Texto, "ts": m.Ts, "msg_id": msgID,
	})
	line := raw
	if s.signer != nil {
		if enc, err := crypto.EncryptStore(s.signer.StoreKey(), raw); err == nil {
			line = append([]byte("E1:"), base64.RawURLEncoding.EncodeToString(enc)...)
		}
	}
	f, err := os.OpenFile(filepath.Join(s.storeDir, "history.jsonl"),
		os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(line, '\n'))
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

// TailscaleAddrs lista os endereços das interfaces tailscale* — usados
// para listeners de malha extras quando o ip_fixo do peer não é
// alcançável fora do túnel WG (ex.: seed com addr fd00:57ac::).
func TailscaleAddrs() []string {
	var out []string
	ifaces, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, it := range ifaces {
		if !strings.HasPrefix(it.Name, "tailscale") {
			continue
		}
		addrs, err := it.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.IsGlobalUnicast() {
				out = append(out, ipn.IP.String())
			}
		}
	}
	return out
}

// peerAddrs retorna os endereços candidatos para falar com um peer:
// ip_fixo:port primeiro; fallback para o host do endpoint WG reportado
// (ex.: IP tailscale com listener extra) — cobre ip_fixo que só é
// alcançável dentro do túnel WG quando o túnel está incompleto.
func (s *Server) peerAddrs(ipFixo string) []string {
	addrs := []string{Addr(ipFixo, s.port)}
	s.mu.Lock()
	p, ok := s.peers[ipFixo]
	s.mu.Unlock()
	if ok && p.Endpoint != "" {
		if host, _, err := net.SplitHostPort(p.Endpoint); err == nil && host != "" {
			if alt := net.JoinHostPort(host, strconv.Itoa(s.port)); alt != addrs[0] {
				addrs = append(addrs, alt)
			}
		}
	}
	return addrs
}

// dialPeer conecta ao peer tentando ip_fixo e depois os fallbacks.
func (s *Server) dialPeer(ipFixo string) (*protocol.Conn, error) {
	var lastErr error
	for _, a := range s.peerAddrs(ipFixo) {
		c, err := protocol.Dial(a)
		if err == nil {
			return c, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

// Serve escuta envelopes até ln fechar. Despacha por tipo:
// PEER_EXCHANGE → hot-add no WG; MSG_1TO1 → log no console.
func (s *Server) Serve(ln net.Listener) error {
	for c := range protocol.AcceptLoop(ln) {
		go s.handleConn(c)
	}
	return nil
}

// gossipRateLimited reporta se o tipo de envelope é gossip propagável
// (sujeito a rate-limit anti-spam por conexão).
func gossipRateLimited(t pb.MessageType) bool {
	switch t {
	case pb.MessageType_MSG_GROUP, pb.MessageType_UPDATE_PROPAGATE,
		pb.MessageType_ASSET_OFFER, pb.MessageType_BLOCK_NOTICE,
		pb.MessageType_GROUP_NOTICE, pb.MessageType_HONEYPOT_FEED:
		return true
	}
	return false
}

func (s *Server) handleConn(c *protocol.Conn) {
	defer c.Close()
	// token bucket por conexão: burst 120, repõe 10/s — cobre o sync
	// inicial de assets/ofertas; limita tempestade de msg_id variado.
	var tokens = 120.0
	var last = time.Now()
	for {
		env, err := c.Recv()
		if err != nil {
			return
		}
		if gossipRateLimited(env.Tipo) {
			now := time.Now()
			tokens += now.Sub(last).Seconds() * 10
			if tokens > 120 {
				tokens = 120
			}
			last = now
			if tokens < 1 {
				continue // spam — dropa sem processar nem repropagar
			}
			tokens--
		}
		switch env.Tipo {
		case pb.MessageType_PEER_EXCHANGE:
			p := &pb.PeerInfo{}
			if err := protocol.DecodePayload(env, p); err == nil {
				s.touch(p.IpFixo)
				s.addPeer(p)
			}
		case pb.MessageType_PRESENCE:
			p := &pb.Presence{}
			if err := protocol.DecodePayload(env, p); err == nil {
				if s.blocked(p.IpFixo) {
					s.setOnline(p.IpFixo, false)
					continue
				}
				if p.Peer != nil {
					s.addPeer(p.Peer)
				}
				if p.Online {
					s.touch(p.IpFixo)
					s.setOnline(p.IpFixo, true)
				} else {
					// "estou saindo": offline imediato — zera o
					// timestamp para Presence()/Online() já
					// reportarem false sem esperar o sweep
					s.markOffline(p.IpFixo)
				}
			}
		case pb.MessageType_DIRECTORY_QUERY:
			q := &pb.DirectoryQuery{}
			if err := protocol.DecodePayload(env, q); err == nil {
				s.touch(q.Solicitante)
				s.answerDirectory(c)
			}
		case pb.MessageType_ASSET_OFFER:
			o := &pb.AssetOffer{}
			if err := protocol.DecodePayload(env, o); err == nil && o.De != "" {
				s.touch(o.De)
				s.addAssetProvider(o)
			}
		case pb.MessageType_ASSET_REQUEST:
			r := &pb.AssetRequest{}
			if err := protocol.DecodePayload(env, r); err == nil {
				s.touch(r.De)
				go s.serveAsset(c, r)
			}
		case pb.MessageType_ASSET_DATA:
			d := &pb.AssetData{}
			if err := protocol.DecodePayload(env, d); err == nil {
				s.recvAsset(d)
			}
		case pb.MessageType_BLOCK_NOTICE:
			bn := &pb.BlockNotice{}
			if err := protocol.DecodePayload(env, bn); err == nil {
				s.touch(bn.De)
				s.addBlockNotice(bn)
			}
		case pb.MessageType_TYPING:
			t := &pb.Typing{}
			if err := protocol.DecodePayload(env, t); err == nil {
				if !s.blocked(t.De) {
					s.touch(t.De)
					if s.chatHook != nil {
						s.chatHook(ChatEvent{De: t.De, Para: t.Para, Typing: true})
					}
				}
			}
		case pb.MessageType_UPDATE_PROPAGATE:
			u := &pb.UpdateNotice{}
			if err := protocol.DecodePayload(env, u); err == nil && u.Versao != "" {
				if u.De != "" {
					s.touch(u.De)
				}
				if !s.verifyUpdate(u) {
					fmt.Fprintf(os.Stderr, "update %s de %s rejeitado: assinatura inválida\n", u.Versao, u.De)
					continue
				}
				if !s.seen(env.MsgId) {
					if version.Newer(u.Versao, version.Version) {
						fmt.Fprintf(os.Stderr, "update disponível: %s (de %s)\n", u.Versao, u.De)
						if u.AssetHash != "" && u.De != "" {
							go s.fetchUpdate(u)
						}
					}
					s.gossipUpdate(u, env.MsgId)
				}
			}
		case pb.MessageType_MSG_GROUP:
			g := &pb.GroupMessage{}
			if err := protocol.DecodePayload(env, g); err == nil && g.Grupo != "" {
				if g.De != "" && s.blocked(g.De) {
					continue
				}
				if !s.verifyGroupMsg(g) {
					fmt.Fprintf(os.Stderr, "msg grupo %s de %s rejeitada: assinatura inválida\n", g.Grupo, g.De)
					continue
				}
				if g.Pubkey != "" {
					s.learnGroupAdmin(g.Grupo, g.De, g.Pubkey) // admin = 1º remetente assinado
				}
				if s.seen(env.MsgId) {
					continue // já visto neste gossip — evita tempestade
				}
				s.touch(g.De)
				member := s.memberOfGroup(g.Grupo) && s.aclMemberOf(g.Grupo)
				if member {
					s.logHistory("in", &pb.ChatMessage{De: g.De, Para: "grupo:" + g.Grupo, Texto: g.Texto, Ts: g.Ts}, env.MsgId)
					fmt.Fprintf(os.Stderr, "[%s][%s] %s\n", g.Grupo, g.De, g.Texto)
					if s.chatHook != nil {
						s.chatHook(ChatEvent{Grupo: g.Grupo, De: g.De, Texto: g.Texto})
					}
				}
				s.gossipGroup(g, env.MsgId) // propaga mesmo sem exibir
			}
		case pb.MessageType_GROUP_NOTICE:
			n := &pb.GroupNotice{}
			if err := protocol.DecodePayload(env, n); err == nil && n.Grupo != "" {
				s.touch(n.Admin)
				if !s.seen(env.MsgId) {
					s.applyGroupNotice(n)
					s.gossipGroupNotice(n, env.MsgId)
				}
			}
		case pb.MessageType_HONEYPOT_FEED:
			f := &pb.HoneypotFeed{}
			if err := protocol.DecodePayload(env, f); err == nil && f.De != "" {
				s.touch(f.De)
				if !s.verifyHoneyFeed(f) {
					fmt.Fprintf(os.Stderr, "honeypot feed de %s rejeitado: assinatura inválida\n", f.De)
					continue
				}
				if !s.checkIdentity(f.De, f.Pubkey) {
					continue
				}
				if s.seen(env.MsgId) {
					continue
				}
				s.appendHoneyFeed(f)
				s.gossipHoneyFeed(f, env.MsgId)
			}
		case pb.MessageType_MSG_1TO1:
			m := &pb.ChatMessage{}
			if err := protocol.DecodePayload(env, m); err == nil {
				if s.blocked(m.De) {
					continue
				}
				if !s.verifyChatMsg(m) {
					fmt.Fprintf(os.Stderr, "msg de %s rejeitada: assinatura inválida\n", m.De)
					continue
				}
				if s.seen(env.MsgId) {
					continue // reenvio de store-and-forward — dedup
				}
				s.touch(m.De)
				s.logHistory("in", m, env.MsgId)
				fmt.Fprintf(os.Stderr, "[%s] %s\n", m.De, m.Texto)
				if s.chatHook != nil {
					s.chatHook(ChatEvent{De: m.De, Para: m.Para, Texto: m.Texto})
				}
				if s.messageHook != nil {
					s.messageHook(ChatEvent{De: m.De, Para: m.Para, Texto: m.Texto})
				}
				// sem auto-add: a lista de contatos só tem entradas
				// que o próprio usuário criou (via /api/contact ou CLI)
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
		// Mesmo peer: aproveita para completar campos que faltavam
		// (ex.: id_pubkey aprendido depois via PRESENCE/announce).
		learnedEP := false
		if old.IdPubkey == "" {
			old.IdPubkey = p.IdPubkey
		}
		if old.Endpoint == "" && p.Endpoint != "" {
			old.Endpoint = p.Endpoint
			learnedEP = true
		}
		// Perfil (alias/psm/status/avatar) viaja no PeerInfo do
		// heartbeat — atualiza sempre que o peer reportar valor novo.
		if p.Alias != "" {
			old.Alias = p.Alias
		}
		old.Psm = p.Psm
		// Invisível→visível com o peer online = "acabou de entrar"
		// para quem vê (mesmo aviso do offline→online).
		cameVisible := s.online[p.IpFixo] && old.Status == "Invisível" &&
			p.Status != "" && p.Status != "Invisível"
		old.Status = p.Status
		// Avatar (miniatura JPEG) viaja no heartbeat — atualiza
		// quando o peer reporta um novo.
		if len(p.Avatar) > 0 {
			old.Avatar = p.Avatar
		}
		s.mu.Unlock()
		s.rememberPeerProfile(p.IpFixo, old.Alias, old.Psm, old.Status)
		// Endpoint aprendido tardiamente (ex.: seed que antes não
		// reportava): sem AddPeer a rota existe mas o túnel WG nunca
		// é configurado — ip_fixo vira buraco negro.
		if learnedEP {
			cidr := p.IpFixo + "/128"
			if err := s.node.AddPeer(p.WgPubkey, p.Endpoint, cidr, 25); err != nil {
				fmt.Fprintf(os.Stderr, "peer %s: %v\n", p.IpFixo, err)
			} else if err := s.node.AddRoute(cidr); err != nil {
				fmt.Fprintf(os.Stderr, "rota %s: %v\n", cidr, err)
			}
		}
		if cameVisible && s.presenceHook != nil {
			s.presenceHook(p.IpFixo)
		}
		return
	}
	s.peers[p.IpFixo] = p
	s.mu.Unlock()
	s.rememberPeerProfile(p.IpFixo, p.Alias, p.Psm, p.Status)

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

// SetBlocks registra a blocklist local — peers nela têm mensagens,
// presença e digitando descartados silenciosamente.
func (s *Server) SetBlocks(l *blocks.List) { s.blocks = l }

// --- perfil do membro (alias.json: {"alias","psm"}) ---
// O perfil viaja no PeerInfo (alias/psm) dentro de PRESENCE e
// PEER_EXCHANGE — peers aprendem nome e recado pelo heartbeat.

// StoreDir devolve o diretório de estado do nó (~/.config/stahc).
func (s *Server) StoreDir() string { return s.storeDir }

func (s *Server) profilePath() string {
	if s.storeDir == "" {
		return ""
	}
	return filepath.Join(s.storeDir, "alias.json")
}

// LoadProfile carrega alias.json para self.Alias/self.Psm. Chamar
// depois de SetStoreDir + SetSelf.
func (s *Server) LoadProfile() {
	p := s.profilePath()
	if p == "" {
		return
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var prof struct {
		Alias  string `json:"alias"`
		Psm    string `json:"psm"`
		Status string `json:"status"`
	}
	if json.Unmarshal(raw, &prof) != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.self != nil {
		s.self.Alias = prof.Alias
		s.self.Psm = prof.Psm
		s.self.Status = prof.Status
	}
}

// Profile devolve alias/psm/status atuais de self.
func (s *Server) Profile() (alias, psm, status string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.self != nil {
		return s.self.Alias, s.self.Psm, s.self.Status
	}
	return "", "", ""
}

// SetProfile grava alias.json e atualiza self; dispara um PRESENCE
// imediato para propagar a mudança sem esperar o próximo heartbeat.
func (s *Server) SetProfile(alias, psm, status string) error {
	p := s.profilePath()
	if p == "" {
		return fmt.Errorf("storeDir não configurado")
	}
	raw, err := json.MarshalIndent(map[string]string{"alias": alias, "psm": psm, "status": status}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(p, raw, 0o600); err != nil {
		return err
	}
	s.mu.Lock()
	if s.self != nil {
		s.self.Alias = alias
		s.self.Psm = psm
		s.self.Status = status
	}
	s.mu.Unlock()
	go s.sendPresenceAll()
	return nil
}

// --- perfis de peers persistidos (peer-profiles.json) ---
// O último alias/psm/status reportado por cada peer fica gravado —
// se o peer cair (ou ainda não fez PEER_EXCHANGE neste boot), a UI
// mostra o perfil da última conexão em vez do ip_fixo cru.

type peerProfile struct {
	Alias  string `json:"alias,omitempty"`
	Psm    string `json:"psm,omitempty"`
	Status string `json:"status,omitempty"`
}

func (s *Server) peerProfilesPath() string {
	if s.storeDir == "" {
		return ""
	}
	return filepath.Join(s.storeDir, "peer-profiles.json")
}

func (s *Server) loadPeerProfiles() {
	if s.profilesLoaded {
		return
	}
	s.profilesLoaded = true
	p := s.peerProfilesPath()
	if p == "" {
		return
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var m map[string]peerProfile
	if json.Unmarshal(raw, &m) == nil {
		s.peerProfiles = m
	}
}

// PeerProfile devolve o último perfil conhecido do ip (da última
// conexão), para fallback quando o PeerInfo ao vivo não existe.
func (s *Server) PeerProfile(ip string) (alias, psm, status string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadPeerProfiles()
	if pr, ok := s.peerProfiles[ip]; ok {
		return pr.Alias, pr.Psm, pr.Status
	}
	return "", "", ""
}

// rememberPeerProfile grava o perfil reportado quando algum campo
// mudou — chamadas frequentes do heartbeat não regravam à toa.
func (s *Server) rememberPeerProfile(ip, alias, psm, status string) {
	p := s.peerProfilesPath()
	if p == "" {
		return
	}
	s.mu.Lock()
	s.loadPeerProfiles()
	if s.peerProfiles == nil {
		s.peerProfiles = map[string]peerProfile{}
	}
	old := s.peerProfiles[ip]
	if old.Alias == alias && old.Psm == psm && old.Status == status {
		s.mu.Unlock()
		return
	}
	s.peerProfiles[ip] = peerProfile{Alias: alias, Psm: psm, Status: status}
	m := make(map[string]peerProfile, len(s.peerProfiles))
	for k, v := range s.peerProfiles {
		m[k] = v
	}
	s.mu.Unlock()
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(p, raw, 0o600)
}

// --- avatar do membro (avatar-thumb.jpg no storeDir) ---
// A miniatura (~96px JPEG) viaja no campo PeerInfo.avatar do
// PRESENCE/PEER_EXCHANGE — peers guardam o blob no próprio PeerInfo.

const avatarThumbName = "avatar-thumb.jpg"

// LoadAvatar carrega avatar-thumb.jpg para self.Avatar. Chamar
// depois de SetStoreDir + SetSelf.
func (s *Server) LoadAvatar() {
	p := s.avatarPath()
	if p == "" {
		return
	}
	raw, err := os.ReadFile(p)
	if err != nil || len(raw) == 0 || len(raw) > 256<<10 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.self != nil {
		s.self.Avatar = raw
	}
}

func (s *Server) avatarPath() string {
	if s.storeDir == "" {
		return ""
	}
	return filepath.Join(s.storeDir, avatarThumbName)
}

// SetAvatar define a miniatura propagada: grava no storeDir, atualiza
// self e dispara PRESENCE para propagar na hora.
func (s *Server) SetAvatar(b []byte) error {
	if len(b) == 0 || len(b) > 256<<10 {
		return fmt.Errorf("avatar inválido (vazio ou >256KB)")
	}
	p := s.avatarPath()
	if p == "" {
		return fmt.Errorf("storeDir não configurado")
	}
	if err := os.WriteFile(p, b, 0o600); err != nil {
		return err
	}
	s.mu.Lock()
	if s.self != nil {
		s.self.Avatar = b
	}
	s.mu.Unlock()
	go s.sendPresenceAll()
	return nil
}

// PeerAvatar devolve a miniatura de perfil de um peer pelo ip_fixo
// (nil se ele não propagou foto).
func (s *Server) PeerAvatar(ip string) []byte {
	for _, p := range s.Peers() {
		if p.IpFixo == ip && len(p.Avatar) > 0 {
			return p.Avatar
		}
	}
	return nil
}

// blocked reporta se o ip está na blocklist.
func (s *Server) blocked(ip string) bool {
	return s.blocks != nil && ip != "" && ip != s.myIP && s.blocks.Contains(ip)
}

// SetSelf registra nossa identidade WG — usada no heartbeat PRESENCE.
func (s *Server) SetSelf(p *pb.PeerInfo) {
	s.self = p
	if s.signer != nil && p.IdPubkey == "" {
		p.IdPubkey = s.signer.PublicKeyB64()
	}
}

// SetSigner registra a identidade Ed25519 do membro: assina
// BLOCK_NOTICE e preenche self.IdPubkey para os peers aprenderem
// o binding ip_fixo -> chave pública.
func (s *Server) SetSigner(id *crypto.Identity) {
	s.signer = id
	if s.self != nil {
		s.self.IdPubkey = id.PublicKeyB64()
	}
	s.loadOutbox() // seed chama SetStoreDir antes de SetSigner
}

// Online reporta se o peer está online (visto dentro do timeout).
func (s *Server) Online(ipFixo string, timeout time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.presence[ipFixo]
	return ok && time.Since(t) <= timeout
}

// Presence retorna ip_fixo → online para todos os peers conhecidos.
func (s *Server) Presence(timeout time.Duration) map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]bool, len(s.peers))
	for ip := range s.peers {
		out[ip] = false
		if t, ok := s.presence[ip]; ok && time.Since(t) <= timeout {
			out[ip] = true
		}
	}
	return out
}

// touch registra um sinal de vida do peer (qualquer envelope válido).
func (s *Server) touch(ipFixo string) {
	if ipFixo == "" || ipFixo == s.myIP {
		return
	}
	s.mu.Lock()
	s.presence[ipFixo] = time.Now()
	delete(s.offline, ipFixo)
	s.mu.Unlock()
}

// markOffline aplica um PRESENCE online=false: zera o timestamp de
// presença (Presence()/Online() voltam false imediatamente, sem
// esperar o sweep de ~45s) e registra a transição p/ log/eviction.
func (s *Server) markOffline(ipFixo string) {
	if ipFixo == "" || ipFixo == s.myIP {
		return
	}
	s.mu.Lock()
	s.presence[ipFixo] = time.Time{}
	s.mu.Unlock()
	s.setOnline(ipFixo, false)
}

// setOnline aplica o flag online do Presence e loga transições.
// Um heartbeat recebido já marca presença; online=false força offline.
func (s *Server) setOnline(ipFixo string, online bool) {
	if ipFixo == "" || ipFixo == s.myIP {
		return
	}
	s.mu.Lock()
	prev, seen := s.online[ipFixo]
	s.online[ipFixo] = online
	if online {
		delete(s.offline, ipFixo)
	} else if !seen || prev {
		s.offline[ipFixo] = time.Now()
	}
	s.mu.Unlock()
	if online && (!seen || !prev) {
		go s.flushOutbox(ipFixo) // peer voltou → entrega fila pendente
	}
	if (online && !seen) || (seen && prev != online) {
		fmt.Fprintf(os.Stderr, "presença: %s %s\n", ipFixo, map[bool]string{true: "online", false: "offline"}[online])
	}
	if online && seen && !prev && s.presenceHook != nil {
		// Invisível não anuncia entrada — a volta ao visível é
		// detectada em addPeer (troca de status no heartbeat).
		if s.peerStatus(ipFixo) != "Invisível" {
			s.presenceHook(ipFixo)
		}
	}
}

// peerStatus devolve o status propagado do peer ("" se desconhecido).
func (s *Server) peerStatus(ip string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.peers[ip]; ok {
		return p.Status
	}
	return ""
}

// RunHeartbeat envia Presence a todos os peers a cada interval e
// varre peers sem sinal de vida há mais de 3 intervalos (offline).
// Roda até o processo morrer — serveMesh/join vivem em foreground.
func (s *Server) RunHeartbeat(interval time.Duration) {
	if interval <= 0 {
		return
	}
	timeout := 3 * interval
	s.presenceTimeout = timeout
	tick := time.NewTicker(interval)
	defer tick.Stop()
	s.sendPresenceAll()
	ticks := 0
	for range tick.C {
		s.sendPresenceAll()
		s.sweepPresence(timeout)
		s.broadcastNewBlocks()
		ticks++
		if ticks%updateRebroadcastTicks == 0 && s.UIAuthed() {
			// reanuncia a versão: peers que entraram depois do boot
			// ou perderam o gossip inicial ainda ficam sabendo.
			// Suspenso enquanto a UI não autenticou — UPDATE_PROPAGATE
			// tocaria a presença do peer e furaria o "offline" do login.
			s.BroadcastUpdates()
		}
	}
}

// updateRebroadcastTicks é o período (em ticks de heartbeat) do
// reenvio do UPDATE_PROPAGATE. Com presence=15s, ~10 min.
const updateRebroadcastTicks = 40

func (s *Server) sendPresenceAll() {
	for _, p := range s.Peers() {
		if p.IpFixo == "" || p.IpFixo == s.myIP {
			continue
		}
		go func(ip string) {
			var lastErr error
			for _, a := range s.peerAddrs(ip) {
				if err := sendPresenceOnline(s.self, a, s.UIAuthed()); err == nil {
					lastErr = nil
					break
				} else {
					lastErr = err
				}
			}
			if lastErr != nil {
				fmt.Fprintf(os.Stderr, "presence para %s: %v\n", ip, lastErr)
			}
		}(p.IpFixo)
	}
}

// sweepPresence marca offline peers conhecidos sem heartbeat recente.
func (s *Server) sweepPresence(timeout time.Duration) {
	now := time.Now()
	s.mu.Lock()
	stale := []string{}
	for ip, t := range s.presence {
		if now.Sub(t) > timeout {
			stale = append(stale, ip)
		}
	}
	s.mu.Unlock()
	for _, ip := range stale {
		s.mu.Lock()
		if s.online[ip] {
			s.online[ip] = false
			s.offline[ip] = now
			s.mu.Unlock()
			fmt.Fprintf(os.Stderr, "presença: %s offline (sem heartbeat)\n", ip)
		} else {
			if _, ok := s.offline[ip]; !ok {
				s.offline[ip] = now
			}
			s.mu.Unlock()
		}
		// evita crescer sem bound: esquece o timestamp velho
		s.mu.Lock()
		delete(s.presence, ip)
		s.mu.Unlock()
	}
	s.evictPeers(now)
}

// evictPeers remove da tabela peers offline há mais de evictAfter.
// A config WG/rota é mantida — se o peer voltar, qualquer envelope
// seu (heartbeat, announce) o readiciona via addPeer.
func (s *Server) evictPeers(now time.Time) {
	if s.evictAfter <= 0 {
		return
	}
	s.mu.Lock()
	var evicted []string
	for ip, since := range s.offline {
		if now.Sub(since) > s.evictAfter {
			evicted = append(evicted, ip)
		}
	}
	for _, ip := range evicted {
		delete(s.peers, ip)
		delete(s.online, ip)
		delete(s.presence, ip)
		delete(s.offline, ip)
	}
	s.mu.Unlock()
	for _, ip := range evicted {
		fmt.Fprintf(os.Stderr, "peer %s removido (offline > %s)\n", ip, s.evictAfter)
	}
}

// answerDirectory responde DIRECTORY_QUERY com a malha conhecida:
// peers + estado de presença (timeout de 3× o intervalo de heartbeat).
func (s *Server) answerDirectory(c *protocol.Conn) {
	const presenceTimeout = 45 * time.Second
	ans := &pb.DirectoryAnswer{}
	for _, p := range s.Peers() {
		if p.IpFixo == "" || p.IpFixo == s.myIP {
			continue
		}
		ans.Entries = append(ans.Entries, &pb.PeerEntry{
			Peer:     p,
			Online:   s.Online(p.IpFixo, presenceTimeout),
			LastSeen: s.lastSeen(p.IpFixo),
			Assets:   s.assetsOf(p.IpFixo),
		})
	}
	// O próprio respondente entra como fonte: seus assets locais são
	// anunciados via ASSET_OFFER, mas o directory também os lista.
	if s.self != nil {
		selfEntry := &pb.PeerEntry{
			Peer:   &pb.PeerInfo{WgPubkey: s.self.WgPubkey, IpFixo: s.myIP, IdPubkey: s.self.IdPubkey},
			Online: s.UIAuthed(),
		}
		if hashes, err := asset.List(); err == nil {
			selfEntry.Assets = hashes
		}
		ans.Entries = append([]*pb.PeerEntry{selfEntry}, ans.Entries...)
	}
	env, err := protocol.NewEnvelope(pb.MessageType_DIRECTORY_ANSWER, 1, ans, "")
	if err != nil {
		return
	}
	c.Send(env)
}

// lastSeen retorna unix-millis do último sinal de vida (0 = nunca).
func (s *Server) lastSeen(ipFixo string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t, ok := s.presence[ipFixo]; ok {
		return t.UnixMilli()
	}
	return 0
}

const assetChunk = 32 * 1024 // 32 KiB por ASSET_DATA

// serveAsset atende um ASSET_REQUEST: lê o asset local e envia
// ASSET_DATA em chunks na mesma conexão.
func (s *Server) serveAsset(c *protocol.Conn, r *pb.AssetRequest) {
	path, err := asset.Path(r.Hash)
	if err != nil {
		return // não temos — silêncio (o requester tenta outro peer)
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	if r.Offset > 0 {
		f.Seek(int64(r.Offset), io.SeekStart)
	}
	buf := make([]byte, assetChunk)
	var off uint64 = uint64(r.Offset)
	for {
		n, err := f.Read(buf)
		if n == 0 && err == io.EOF {
			// arquivo múltiplo exato do chunk: sinaliza fim vazio
			d := &pb.AssetData{Hash: r.Hash, Offset: off, Fim: true}
			env, e := protocol.NewEnvelope(pb.MessageType_ASSET_DATA, 1, d, "")
			if e == nil {
				c.Send(env)
			}
			return
		}
		if n > 0 {
			fim := err == io.EOF
			d := &pb.AssetData{Hash: r.Hash, Offset: off, Chunk: buf[:n], Fim: fim}
			env, e := protocol.NewEnvelope(pb.MessageType_ASSET_DATA, 1, d, "")
			if e != nil || c.Send(env) != nil {
				return
			}
			off += uint64(n)
		}
		if err != nil {
			return
		}
	}
}

// recvAsset monta um asset recebido: chunks acumulam em memória e o
// último (fim=true) grava no store. Limite de 64 MiB por asset.
func (s *Server) recvAsset(d *pb.AssetData) {
	if len(d.Hash) != 64 {
		return
	}
	s.mu.Lock()
	if s.assets == nil {
		s.assets = map[string]*assetRx{}
	}
	rx := s.assets[d.Hash]
	if rx == nil {
		if len(s.assets) > 256 {
			s.mu.Unlock()
			return
		}
		rx = &assetRx{buf: map[uint64][]byte{}}
		s.assets[d.Hash] = rx
	}
	rx.buf[d.Offset] = d.Chunk
	var total int
	for _, c := range rx.buf {
		total += len(c)
	}
	s.mu.Unlock()
	if total > 64<<20 {
		s.mu.Lock()
		delete(s.assets, d.Hash)
		s.mu.Unlock()
		return
	}
	if !d.Fim {
		return
	}
	// monta na ordem dos offsets
	var out []byte
	for off := uint64(0); ; off += uint64(assetChunk) {
		chunk, ok := rx.buf[off]
		if !ok {
			break
		}
		out = append(out, chunk...)
		if len(chunk) < assetChunk {
			break
		}
	}
	s.mu.Lock()
	delete(s.assets, d.Hash)
	s.mu.Unlock()
	if _, _, err := asset.Store(out); err == nil {
		fmt.Fprintf(os.Stderr, "asset recebido: %s (%d bytes)\n", d.Hash[:12], len(out))
		go s.BroadcastAssets() // anuncia aos peers que agora temos
	}
	s.mu.Lock()
	delete(s.assets, d.Hash)
	s.mu.Unlock()
}

type assetRx struct {
	buf map[uint64][]byte
}

// assetsOf lista os hashes que um peer anunciou ter.
func (s *Server) assetsOf(ipFixo string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for h, ips := range s.providers {
		if ips[ipFixo] {
			out = append(out, h)
		}
	}
	return out
}

// addAssetProvider registra quem tem um asset e faz gossip do offer
// aos demais peers (dedup por hash+provider).
func (s *Server) addAssetProvider(o *pb.AssetOffer) {
	if o.Hash == "" || o.De == s.myIP {
		return
	}
	s.mu.Lock()
	if s.providers[o.Hash] == nil {
		s.providers[o.Hash] = map[string]bool{}
	}
	if s.providers[o.Hash][o.De] {
		s.mu.Unlock()
		return // já conhecíamos esse provider
	}
	s.providers[o.Hash][o.De] = true
	s.mu.Unlock()
	for _, p := range s.Peers() {
		if p.IpFixo != "" && p.IpFixo != o.De {
			go SendAssetOffer(o, p.IpFixo, s.port)
		}
	}
}

// BroadcastAssets anuncia ao mesh todos os assets do store local.
func (s *Server) BroadcastAssets() {
	hashes, err := asset.List()
	if err != nil {
		return
	}
	for _, h := range hashes {
		size := int64(0)
		if p, err := asset.Path(h); err == nil {
			if fi, err := os.Stat(p); err == nil {
				size = fi.Size()
			}
		}
		offer := &pb.AssetOffer{Hash: h, Size: uint64(size), De: s.myIP}
		for _, p := range s.Peers() {
			if p.IpFixo != "" {
				go SendAssetOffer(offer, p.IpFixo, s.port)
			}
		}
	}
}

// SendAssetOffer envia um ASSET_OFFER a um peer.
func SendAssetOffer(o *pb.AssetOffer, peerIP string, port int) error {
	c, err := protocol.Dial(Addr(peerIP, port))
	if err != nil {
		return err
	}
	defer c.Close()
	env, err := protocol.NewEnvelope(pb.MessageType_ASSET_OFFER, 1, o, "")
	if err != nil {
		return err
	}
	return c.Send(env)
}

// broadcastNewBlocks emite BLOCK_NOTICE para ips adicionados à
// blocklist local e unblock para ips removidos desde a última
// verificação (gossip de bloqueio bidirecional).
func (s *Server) broadcastNewBlocks() {
	if s.blocks == nil {
		return
	}
	cur := map[string]bool{}
	for _, ip := range s.blocks.All() {
		cur[ip] = true
	}
	s.mu.Lock()
	var added, removed []string
	for ip := range cur {
		if s.knownBlocks == nil || !s.knownBlocks[ip] {
			added = append(added, ip)
		}
	}
	for ip := range s.knownBlocks {
		if !cur[ip] {
			removed = append(removed, ip)
		}
	}
	s.knownBlocks = cur
	s.mu.Unlock()
	emit := func(ip string, unblock bool) {
		n := &pb.BlockNotice{IpFixo: ip, De: s.myIP, EmitidoEm: time.Now().Unix(), Unblock: unblock}
		s.signBlockNotice(n)
		for _, p := range s.Peers() {
			if p.IpFixo != "" {
				go SendBlockNotice(n, p.IpFixo, s.port)
			}
		}
	}
	for _, ip := range added {
		emit(ip, false)
	}
	for _, ip := range removed {
		emit(ip, true)
	}
}

// blockPayload é o texto canônico assinado num BLOCK_NOTICE.
func blockPayload(bn *pb.BlockNotice) []byte {
	return []byte(fmt.Sprintf("%s|%s|%d|%t", bn.IpFixo, bn.De, bn.EmitidoEm, bn.Unblock))
}

// signBlockNotice assina o aviso com a identidade Ed25519 local.
func (s *Server) signBlockNotice(bn *pb.BlockNotice) {
	if s.signer == nil {
		return
	}
	sig := s.signer.Sign(blockPayload(bn))
	bn.Assinatura = base64.RawURLEncoding.EncodeToString(sig)
}

// verifyBlockNotice checa a assinatura contra a chave pública que o
// emissor (bn.De) anunciou via PeerInfo.id_pubkey.
func (s *Server) verifyBlockNotice(bn *pb.BlockNotice) bool {
	if bn.Assinatura == "" {
		return false
	}
	s.mu.Lock()
	var pub string
	if p, ok := s.peers[bn.De]; ok {
		pub = p.IdPubkey
	}
	s.mu.Unlock()
	if pub == "" {
		return false // emissor desconhecido — não há como verificar
	}
	sig, err := base64.RawURLEncoding.DecodeString(bn.Assinatura)
	if err != nil {
		return false
	}
	return crypto.Verify(pub, blockPayload(bn), sig) == nil
}

// addBlockNotice aplica um BLOCK_NOTICE recebido: bloqueia o ip
// localmente (se ainda não estiver) e propaga aos demais peers.
func (s *Server) addBlockNotice(bn *pb.BlockNotice) {
	if bn.IpFixo == "" || bn.IpFixo == s.myIP || s.blocks == nil {
		return
	}
	if !s.verifyBlockNotice(bn) {
		fmt.Fprintf(os.Stderr, "block notice de %s ignorado: assinatura inválida\n", bn.De)
		return
	}
	if bn.Unblock {
		s.addUnblockNotice(bn)
		return
	}
	if s.blocks.Contains(bn.IpFixo) {
		return // já bloqueado — não repropaga (evita tempestade)
	}
	if err := s.blocks.Add(bn.IpFixo); err != nil {
		return
	}
	s.mu.Lock()
	if s.knownBlocks == nil {
		s.knownBlocks = map[string]bool{}
	}
	s.knownBlocks[bn.IpFixo] = true // não reemitir como bloqueio próprio
	s.mu.Unlock()
	fmt.Fprintf(os.Stderr, "block: %s (aviso de %s)\n", bn.IpFixo, bn.De)
	s.setOnline(bn.IpFixo, false)
	for _, p := range s.Peers() {
		if p.IpFixo != "" && p.IpFixo != bn.De {
			go SendBlockNotice(bn, p.IpFixo, s.port)
		}
	}
}

// addUnblockNotice aplica um BLOCK_NOTICE de revogação: remove o ip
// da blocklist local e propaga aos demais peers.
func (s *Server) addUnblockNotice(bn *pb.BlockNotice) {
	if !s.blocks.Contains(bn.IpFixo) {
		return // nada a revogar — não repropaga
	}
	if err := s.blocks.Remove(bn.IpFixo); err != nil {
		return
	}
	s.mu.Lock()
	delete(s.knownBlocks, bn.IpFixo)
	s.mu.Unlock()
	fmt.Fprintf(os.Stderr, "unblock: %s (aviso de %s)\n", bn.IpFixo, bn.De)
	for _, p := range s.Peers() {
		if p.IpFixo != "" && p.IpFixo != bn.De {
			go SendBlockNotice(bn, p.IpFixo, s.port)
		}
	}
}

// seen registra um msg_id; retorna true se já era conhecido (dedup).
func (s *Server) seen(msgID string) bool {
	if msgID == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.seenMsgs[msgID] {
		return true
	}
	s.seenMsgs[msgID] = true
	if len(s.seenMsgs) > 8192 { // janela simples — PoC
		s.seenMsgs = map[string]bool{}
	}
	return false
}

// chatSignPayload / groupSignPayload são os textos canônicos assinados.
// ttl fica de fora (muda a cada re-gossip); pubkey entra para impedir
// substituição de chave sem invalidar a assinatura.
func chatSignPayload(m *pb.ChatMessage) []byte {
	return []byte(fmt.Sprintf("%s|%s|%s|%d|%s", m.De, m.Para, m.Texto, m.Ts, m.Pubkey))
}

func groupSignPayload(g *pb.GroupMessage) []byte {
	return []byte(fmt.Sprintf("%s|%s|%s|%d|%s", g.Grupo, g.De, g.Texto, g.Ts, g.Pubkey))
}

// SignChatMsg/SignGroupMsg preenchem pubkey+assinatura Ed25519 —
// exportados para o CLI stateless (stahc send) assinar também.
func SignChatMsg(id *crypto.Identity, m *pb.ChatMessage) {
	if id == nil {
		return
	}
	m.Pubkey = id.PublicKeyB64()
	m.Assinatura = base64.RawURLEncoding.EncodeToString(id.Sign(chatSignPayload(m)))
}

func SignGroupMsg(id *crypto.Identity, g *pb.GroupMessage) {
	if id == nil {
		return
	}
	g.Pubkey = id.PublicKeyB64()
	g.Assinatura = base64.RawURLEncoding.EncodeToString(id.Sign(groupSignPayload(g)))
}

func (s *Server) signChat(m *pb.ChatMessage)   { SignChatMsg(s.signer, m) }
func (s *Server) signGroup(g *pb.GroupMessage) { SignGroupMsg(s.signer, g) }

// checkIdentity aplica TOFU: peer desconhecido → aceita e aprende a
// chave; peer com id_pubkey divergente → rejeita (possível sequestro
// de ip_fixo). Retorna false para descartar a mensagem.
func (s *Server) checkIdentity(ip, pub string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.peers[ip]
	if !ok {
		return true
	}
	if p.IdPubkey == "" {
		p.IdPubkey = pub
		return true
	}
	return p.IdPubkey == pub
}

// verifyChatMsg/verifyGroupMsg: mensagens sem assinatura passam
// (transição legado); assinadas exigem assinatura válida e chave
// consistente com o binding ip_fixo→id_pubkey já conhecido.
func (s *Server) verifyChatMsg(m *pb.ChatMessage) bool {
	if m.Assinatura == "" || m.Pubkey == "" {
		return true
	}
	sig, err := base64.RawURLEncoding.DecodeString(m.Assinatura)
	if err != nil || crypto.Verify(m.Pubkey, chatSignPayload(m), sig) != nil {
		return false
	}
	return s.checkIdentity(m.De, m.Pubkey)
}

func (s *Server) verifyGroupMsg(g *pb.GroupMessage) bool {
	if g.Assinatura == "" || g.Pubkey == "" {
		return true
	}
	sig, err := base64.RawURLEncoding.DecodeString(g.Assinatura)
	if err != nil || crypto.Verify(g.Pubkey, groupSignPayload(g), sig) != nil {
		return false
	}
	return s.checkIdentity(g.De, g.Pubkey)
}

// noticeSignPayload é o texto canônico assinado num GroupNotice.
func noticeSignPayload(n *pb.GroupNotice) []byte {
	return []byte(fmt.Sprintf("%s|%s|%s|%s|%s|%d|%s",
		n.Grupo, n.Admin, n.AdminPub, n.Ip, n.Papel, n.Ts, n.Pubkey))
}

// SignGroupNotice preenche pubkey+assinatura do emissor — exportado
// para o CLI stateless (stahc grouprole) assinar também.
func SignGroupNotice(id *crypto.Identity, n *pb.GroupNotice) {
	if id == nil {
		return
	}
	n.Pubkey = id.PublicKeyB64()
	n.Assinatura = base64.RawURLEncoding.EncodeToString(id.Sign(noticeSignPayload(n)))
}

// verifyGroupNotice checa a assinatura do notice.
func verifyGroupNotice(n *pb.GroupNotice) bool {
	if n.Assinatura == "" || n.Pubkey == "" {
		return false
	}
	sig, err := base64.RawURLEncoding.DecodeString(n.Assinatura)
	if err != nil {
		return false
	}
	return crypto.Verify(n.Pubkey, noticeSignPayload(n), sig) == nil
}

// authorizedNotice decide se o emissor pode aplicar o notice:
// - papéis "admin"/"secretario" → só o admin assina;
// - "membro"/"" → admin ou secretário (secretário não mexe em staff);
// - n.Admin/n.AdminPub precisam bater com o roster conhecido.
func (s *Server) authorizedNotice(n *pb.GroupNotice) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	acl, ok := s.groupACLs[n.Grupo]
	if !ok || acl == nil {
		return false // sem roster, não há como verificar o admin
	}
	if n.Admin != acl.AdminIP || n.AdminPub != acl.AdminPub {
		return false
	}
	if n.Pubkey == acl.AdminPub {
		return true
	}
	if n.Papel == "admin" || n.Papel == "secretario" {
		return false
	}
	// secretário? resolve ip do assinante via binding id_pubkey dos peers
	for ip, papel := range acl.Membros {
		if papel != "secretario" {
			continue
		}
		if p, ok := s.peers[ip]; ok && p.IdPubkey == n.Pubkey {
			return true
		}
	}
	return false
}

// applyGroupNotice valida e aplica um GROUP_NOTICE ao roster local.
func (s *Server) applyGroupNotice(n *pb.GroupNotice) {
	if !verifyGroupNotice(n) || !s.authorizedNotice(n) {
		fmt.Fprintf(os.Stderr, "group notice %s/%s rejeitado: não autorizado\n", n.Grupo, n.Ip)
		return
	}
	s.mu.Lock()
	acl := s.groupACLs[n.Grupo]
	if n.Papel == "" {
		delete(acl.Membros, n.Ip)
	} else {
		acl.Membros[n.Ip] = n.Papel
	}
	s.saveGroupACL()
	s.mu.Unlock()
	fmt.Fprintf(os.Stderr, "grupo %s: %s → %s (aviso de %s)\n",
		n.Grupo, n.Ip, n.Papel, n.Admin)
}

// GroupRole aplica uma mudança de papel localmente e gossip — chamado
// pelo nó quando o usuário administra um grupo do qual é admin/secretário.
func (s *Server) GroupRole(grupo, ip, papel string) error {
	s.mu.Lock()
	acl, ok := s.groupACLs[grupo]
	if !ok || acl == nil {
		s.mu.Unlock()
		return fmt.Errorf("grupo %s sem roster conhecido", grupo)
	}
	myRole := acl.Membros[s.myIP]
	staff := papel == "admin" || papel == "secretario"
	allowed := myRole == "admin" || (!staff && myRole == "secretario")
	if !allowed {
		s.mu.Unlock()
		return fmt.Errorf("sem permissão: papel %s não pode atribuir %s", myRole, papel)
	}
	s.mu.Unlock()

	n := &pb.GroupNotice{
		Grupo: grupo, Admin: acl.AdminIP, AdminPub: acl.AdminPub,
		Ip: ip, Papel: papel, Ts: time.Now().Unix(), Ttl: 4,
	}
	if s.signer != nil {
		n.Pubkey = s.signer.PublicKeyB64()
		n.Assinatura = base64.RawURLEncoding.EncodeToString(s.signer.Sign(noticeSignPayload(n)))
	}
	env, err := protocol.NewEnvelope(pb.MessageType_GROUP_NOTICE, 1, n, protocol.NewMsgID())
	if err != nil {
		return err
	}
	s.applyGroupNotice(n) // aplica local também
	for _, p := range s.Peers() {
		if p.IpFixo == "" || p.IpFixo == s.myIP {
			continue
		}
		go s.deliver(env, p.IpFixo)
	}
	return nil
}

// gossipGroupNotice repropaga GROUP_NOTICE com TTL-1 (dedup por msg_id).
func (s *Server) gossipGroupNotice(n *pb.GroupNotice, msgID string) {
	if n.Ttl <= 1 {
		return
	}
	n.Ttl--
	env, err := protocol.NewEnvelope(pb.MessageType_GROUP_NOTICE, 1, n, msgID)
	if err != nil {
		return
	}
	for _, p := range s.Peers() {
		if p.IpFixo == "" || p.IpFixo == s.myIP {
			continue
		}
		go s.deliver(env, p.IpFixo)
	}
}

// SendChatTo entrega MSG_1TO1 ao peer. Se o peer está offline (ou o
// envio falha), a mensagem entra na outbox e é entregue quando ele
// voltar — store-and-forward no remetente (docs/protocolo.md §5).
func (s *Server) SendChatTo(para, texto string) error {
	m := &pb.ChatMessage{De: s.myIP, Para: para, Texto: texto, Ts: time.Now().UnixMilli()}
	s.signChat(m)
	env, err := protocol.NewEnvelope(pb.MessageType_MSG_1TO1, 1, m, protocol.NewMsgID())
	if err != nil {
		return err
	}
	timeout := s.presenceTimeout
	if timeout <= 0 {
		timeout = 45 * time.Second
	}
	if s.Online(para, timeout) {
		go func() {
			if err := s.deliver(env, para); err != nil {
				s.enqueue(para, env)
				fmt.Fprintf(os.Stderr, "msg para %s enfileirada (offline): %v\n", para, err)
			}
		}()
		return nil
	}
	s.enqueue(para, env)
	return nil
}

// SendGroupTo publica uma mensagem de grupo para todos os peers
// online — cada um repropaga com TTL decrescente (gossip).
func (s *Server) SendGroupTo(grupo, texto string) error {
	g := &pb.GroupMessage{
		Grupo: grupo, De: s.myIP, Texto: texto,
		Ts: time.Now().Unix(), Ttl: 4,
	}
	s.signGroup(g)
	if g.Pubkey != "" {
		s.learnGroupAdmin(grupo, s.myIP, g.Pubkey) // quem fala primeiro é admin (TOFU)
	}
	env, err := protocol.NewEnvelope(pb.MessageType_MSG_GROUP, 1, g, protocol.NewMsgID())
	if err != nil {
		return err
	}
	s.logHistory("out", &pb.ChatMessage{De: s.myIP, Para: "grupo:" + grupo, Texto: texto, Ts: g.Ts * 1000}, env.MsgId)
	for _, p := range s.Peers() {
		if p.IpFixo == "" || p.IpFixo == s.myIP {
			continue
		}
		go s.deliver(env, p.IpFixo)
	}
	return nil
}

// gossipGroup repropaga uma GroupMessage recebida aos demais peers,
// decrementando o TTL. Para quando ttl zera.
func (s *Server) gossipGroup(g *pb.GroupMessage, msgID string) {
	if g.Ttl <= 1 {
		return
	}
	g.Ttl--
	env, err := protocol.NewEnvelope(pb.MessageType_MSG_GROUP, 1, g, msgID)
	if err != nil {
		return
	}
	for _, p := range s.Peers() {
		if p.IpFixo == "" || p.IpFixo == s.myIP || p.IpFixo == g.De {
			continue
		}
		go s.deliver(env, p.IpFixo)
	}
}

// contiguousAsset retorna o maior prefixo contíguo de chunks a partir
// do offset 0 — ponto seguro para retomar um download interrompido.
func contiguousAsset(chunks map[uint64][]byte) uint64 {
	var off uint64
	for {
		ch, ok := chunks[off]
		if !ok {
			return off
		}
		off += uint64(len(ch))
		if len(ch) < assetChunk {
			return off
		}
	}
}

// FetchAsset baixa um asset de um peer e grava no store local.
// Retorna o tamanho em bytes. Usado pelo CLI e pelo auto-update.
// Em falha, retenta até 4 vezes resumindo do último offset contíguo.
func FetchAsset(hash, from, me string, port int) (int, error) {
	chunks := map[uint64][]byte{}
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		n, done, err := fetchAssetOnce(hash, from, me, port, chunks)
		if done {
			return n, nil
		}
		lastErr = err
		if contiguousAsset(chunks) == 0 && attempt > 0 {
			break // sem progresso — não adianta insistir
		}
	}
	return 0, lastErr
}

// fetchAssetOnce executa uma tentativa de download a partir do offset
// contíguo atual; preenche chunks e retorna (bytes totais, concluído, erro).
func fetchAssetOnce(hash, from, me string, port int, chunks map[uint64][]byte) (int, bool, error) {
	start := contiguousAsset(chunks)
	c, err := protocol.Dial(Addr(from, port))
	if err != nil {
		return 0, false, err
	}
	defer c.Close()
	env, err := protocol.NewEnvelope(pb.MessageType_ASSET_REQUEST, 1,
		&pb.AssetRequest{Hash: hash, De: me, Offset: start}, "")
	if err != nil {
		return 0, false, err
	}
	if err := c.Send(env); err != nil {
		return 0, false, err
	}
	var total int
	for {
		resp, err := c.Recv()
		if err != nil {
			return 0, false, fmt.Errorf("conexão encerrada antes do fim do asset")
		}
		if resp.Tipo != pb.MessageType_ASSET_DATA {
			continue
		}
		d := &pb.AssetData{}
		if err := protocol.DecodePayload(resp, d); err != nil || d.Hash != hash {
			continue
		}
		chunks[d.Offset] = d.Chunk
		total += len(d.Chunk)
		if total > 64<<20 {
			return 0, false, fmt.Errorf("asset grande demais (>64MiB)")
		}
		if !d.Fim {
			continue
		}
		var out []byte
		for off := uint64(0); ; off += uint64(assetChunk) {
			ch, ok := chunks[off]
			if !ok {
				break
			}
			out = append(out, ch...)
			if len(ch) < assetChunk {
				break
			}
		}
		got, _, err := asset.Store(out)
		if err != nil {
			return 0, false, err
		}
		if got != hash {
			return 0, false, fmt.Errorf("hash divergente: esperado %s, recebido %s", hash, got)
		}
		return len(out), true, nil
	}
}

// ChatEvent é uma mensagem de chat recebida pela malha, entregue à UI.
type ChatEvent struct {
	Grupo  string // "" = mensagem 1:1
	De     string
	Para   string // ip_fixo destinatário (1:1)
	Texto  string
	Typing bool // true = indicador "digitando..." (sem texto)
}

// SetChatHook registra callback para mensagens recebidas (MSG_1TO1 e
// MSG_GROUP). A UI usa para alimentar a janela sem fazer polling.
func (s *Server) SetChatHook(fn func(ChatEvent)) { s.chatHook = fn }

// SetMessageHook registra callback para mensagens recebidas que devem
// gerar um toast desktop (quando a janela do chat não está apta).
// Mesma dedup de 3s por conversa do SetChatHook.
func (s *Server) SetMessageHook(fn func(ChatEvent)) { s.messageHook = fn }

// SetPresenceHook registra callback quando um peer conhecido transita
// de offline para online ("acabou de entrar"). A primeira vista após
// o start não dispara — sem estado prévio não há transição real.
func (s *Server) SetPresenceHook(fn func(string)) { s.presenceHook = fn }

// SetContacts registra a lista de contatos locais — a UI exibe só eles.
func (s *Server) SetContacts(l *blocks.List) { s.contacts = l }

// Contacts retorna os ip_fixo dos contatos configurados.
func (s *Server) Contacts() []string {
	if s.contacts == nil {
		return nil
	}
	return s.contacts.All()
}

// AddContact registra um contato (CLI e /api/contact — explícito;
// mensagens recebidas NÃO auto-adicionam).
func (s *Server) AddContact(ip string) {
	if s.contacts != nil {
		_ = s.contacts.Add(ip)
	}
}

// AddContactEntry registra um contato já formatado ("alias|ip" ou "ip").
func (s *Server) AddContactEntry(entry string) {
	if s.contacts != nil && entry != "" {
		_ = s.contacts.Add(entry)
	}
}

// RemoveContact remove um contato pelo ip_fixo (aceita entrada
// "alias|ip" ou ip puro — remove a entrada cujo ip confere).
func (s *Server) RemoveContact(ip string) {
	if s.contacts == nil {
		return
	}
	for _, e := range s.contacts.All() {
		ein := e
		if i := strings.LastIndex(ein, "|"); i >= 0 {
			ein = ein[i+1:]
		}
		if ein == ip {
			_ = s.contacts.Remove(e)
		}
	}
}

// Groups lista os grupos locais do usuário (groups.json).
func (s *Server) Groups() []string {
	if s.groups == nil {
		return nil
	}
	return s.groups.All()
}

// JoinGroup/LeaveGroup entram/saiem de um grupo localmente
// (groups.json — membership de exibição; ACL real é o GroupNotice).
func (s *Server) JoinGroup(nome string) {
	if s.groups != nil && nome != "" {
		_ = s.groups.Add(nome)
	}
}

func (s *Server) LeaveGroup(nome string) {
	if s.groups != nil {
		_ = s.groups.Remove(nome)
	}
}

// SetGroups registra a lista de grupos locais do usuário.
// Lista vazia/ausente = participa de todos (default aberto).
func (s *Server) SetGroups(l *blocks.List) { s.groups = l }

// memberOfGroup reporta se o grupo está na lista local.
// Sem lista configurada, tudo é "membro" (comportamento legado).
func (s *Server) memberOfGroup(grupo string) bool {
	if s.groups == nil {
		return true
	}
	all := s.groups.All()
	if len(all) == 0 {
		return true
	}
	for _, g := range all {
		if g == grupo {
			return true
		}
	}
	return false
}

// SetReleaseSigner registra a chave de release local: os notices
// UPDATE_PROPAGATE passam a ser assinados (campo assinatura/pub).
func (s *Server) SetReleaseSigner(id *crypto.Identity) {
	s.releaseSigner = id
	s.releasePub = id.PublicKeyB64()
}

// SetReleasePub configura a chave pública de release confiável.
// Quando definida, UPDATE_PROPAGATE sem assinatura válida dessa
// chave é descartado (anti update malicioso via gossip).
func (s *Server) SetReleasePub(pub string) { s.releasePub = pub }

// updatePayload é o texto canônico assinado num UpdateNotice.
func updatePayload(u *pb.UpdateNotice) []byte {
	return []byte(fmt.Sprintf("%s|%s|%d", u.Versao, u.AssetHash, u.Ts))
}

// verifyUpdate checa a assinatura do notice contra a release_pub
// anunciada. Sem releasePub configurada, aceita (modo PoC).
func (s *Server) verifyUpdate(u *pb.UpdateNotice) bool {
	trusted := s.releasePub
	if u.ReleasePub != "" && trusted == "" {
		trusted = u.ReleasePub // ainda não configurada: confia no anúncio
	}
	if trusted == "" {
		return true
	}
	if u.ReleasePub != trusted || u.Assinatura == "" {
		return false
	}
	sig, err := base64.RawURLEncoding.DecodeString(u.Assinatura)
	if err != nil {
		return false
	}
	return crypto.Verify(trusted, updatePayload(u), sig) == nil
}

// SetUpdateInfo configura o asset_hash/notas que BroadcastUpdates
// anuncia — o pacote de update deve estar no store de assets local
// para os peers conseguirem baixá-lo via asset gossip.
func (s *Server) SetUpdateInfo(assetHash, notas string) {
	s.updateAssetHash = assetHash
	s.updateNotas = notas
}

// BroadcastUpdates anuncia nossa versão aos peers (UPDATE_PROPAGATE
// com TTL — cada receptor repropaga).
func (s *Server) BroadcastUpdates() {
	u := &pb.UpdateNotice{
		Versao: version.Version, De: s.myIP,
		Notas: s.updateNotas, AssetHash: s.updateAssetHash,
		Ts: time.Now().Unix(), Ttl: 4,
	}
	if s.releaseSigner != nil {
		u.ReleasePub = s.releaseSigner.PublicKeyB64()
		sig := s.releaseSigner.Sign(updatePayload(u))
		u.Assinatura = base64.RawURLEncoding.EncodeToString(sig)
	}
	env, err := protocol.NewEnvelope(pb.MessageType_UPDATE_PROPAGATE, 1, u, protocol.NewMsgID())
	if err != nil {
		return
	}
	for _, p := range s.Peers() {
		if p.IpFixo != "" {
			go s.deliver(env, p.IpFixo)
		}
	}
}

// fetchUpdate baixa o pacote de update anunciado (asset_hash) do
// peer que divulgou a versão e grava no store de assets.
func (s *Server) fetchUpdate(u *pb.UpdateNotice) {
	n, err := FetchAsset(u.AssetHash, u.De, s.myIP, s.port)
	if err != nil {
		fmt.Fprintf(os.Stderr, "update %s: download de %s falhou: %v\n", u.Versao, u.De, err)
		return
	}
	short := u.AssetHash
	if len(short) > 12 {
		short = short[:12]
	}
	fmt.Fprintf(os.Stderr, "update %s baixado de %s (%d bytes, hash %s…)\n",
		u.Versao, u.De, n, short)
}

// gossipUpdate repropaga um UpdateNotice recebido com ttl-1.
func (s *Server) gossipUpdate(u *pb.UpdateNotice, msgID string) {
	if u.Ttl <= 1 {
		return
	}
	u.Ttl--
	env, err := protocol.NewEnvelope(pb.MessageType_UPDATE_PROPAGATE, 1, u, msgID)
	if err != nil {
		return
	}
	for _, p := range s.Peers() {
		if p.IpFixo == "" || p.IpFixo == s.myIP || p.IpFixo == u.De {
			continue
		}
		go s.deliver(env, p.IpFixo)
	}
}

// deliver tenta enviar um envelope a um peer. Em caso de MSG_1TO1
// entregue, registra no histórico local.
func (s *Server) deliver(env *pb.Envelope, peerIP string) error {
	c, err := s.dialPeer(peerIP)
	if err != nil {
		return err
	}
	defer c.Close()
	if err := c.Send(env); err != nil {
		return err
	}
	if env.Tipo == pb.MessageType_MSG_1TO1 {
		m := &pb.ChatMessage{}
		if protocol.DecodePayload(env, m) == nil {
			s.logHistory("out", m, env.MsgId)
		}
	}
	return nil
}

func (s *Server) enqueue(ip string, env *pb.Envelope) {
	s.mu.Lock()
	s.outbox[ip] = append(s.outbox[ip], env)
	s.mu.Unlock()
	s.saveOutbox()
}

// flushOutbox entrega a fila pendente de um peer (chamado quando ele
// aparece online). Para no primeiro erro e reenfileira o restante.
func (s *Server) flushOutbox(ip string) {
	for {
		s.mu.Lock()
		q := s.outbox[ip]
		if len(q) == 0 {
			s.mu.Unlock()
			return
		}
		env := q[0]
		s.mu.Unlock()
		if err := s.deliver(env, ip); err != nil {
			return // continua offline — próxima transição online tenta de novo
		}
		s.mu.Lock()
		if len(s.outbox[ip]) > 0 && s.outbox[ip][0] == env {
			s.outbox[ip] = s.outbox[ip][1:]
			if len(s.outbox[ip]) == 0 {
				delete(s.outbox, ip)
			}
		}
		s.mu.Unlock()
		s.saveOutbox()
	}
}

// SendBlockNotice envia um BLOCK_NOTICE a um peer.
func SendBlockNotice(bn *pb.BlockNotice, peerIP string, port int) error {
	c, err := protocol.Dial(Addr(peerIP, port))
	if err != nil {
		return err
	}
	defer c.Close()
	env, err := protocol.NewEnvelope(pb.MessageType_BLOCK_NOTICE, 1, bn, "")
	if err != nil {
		return err
	}
	return c.Send(env)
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

// SendPresence envia um heartbeat PRESENCE para um peer.
func SendPresence(self *pb.PeerInfo, peerIP string, port int) error {
	return sendPresenceAddr(self, Addr(peerIP, port))
}

// sendPresenceAddr envia PRESENCE para um endereço já resolvido
// (usado pelo fallback de peerAddrs).
func sendPresenceAddr(self *pb.PeerInfo, addr string) error {
	return sendPresenceOnline(self, addr, true)
}

// sendPresenceOnline envia PRESENCE com o flag online arbitrário —
// false = "estou saindo" (offline imediato no receptor).
func sendPresenceOnline(self *pb.PeerInfo, addr string, online bool) error {
	ipFixo := ""
	if self != nil {
		ipFixo = self.IpFixo
	}
	c, err := protocol.Dial(addr)
	if err != nil {
		return err
	}
	defer c.Close()
	env, err := protocol.NewEnvelope(pb.MessageType_PRESENCE, 1, &pb.Presence{
		IpFixo: ipFixo,
		Peer:   self,
		Online: online,
		Ts:     time.Now().UnixMilli(),
	}, "")
	if err != nil {
		return err
	}
	return c.Send(env)
}

// BroadcastOffline avisa todos os peers que estamos saindo — cada
// receptor marca offline na hora (markOffline), sem esperar o sweep
// de ~45s do heartbeat. Chamado por /api/quit antes do os.Exit.
func (s *Server) BroadcastOffline() {
	for _, p := range s.Peers() {
		if p.IpFixo == "" || p.IpFixo == s.myIP {
			continue
		}
		ip := p.IpFixo
		go func() {
			for _, a := range s.peerAddrs(ip) {
				if err := sendPresenceOnline(s.self, a, false); err == nil {
					break
				}
			}
		}()
	}
}

// --- HONEYPOT_FEED (docs/protocolo.md §4.2) ---
// Telemetria de ataques observada pelo bootstrap de resgate, replicada
// na malha como gossip assinado. Consultiva: nenhuma ação automática.

// honeyPayload é o texto canônico assinado num HoneypotFeed.
// vm_evidence vai como CSV de NOMES (nunca valores, §3.2); ttl fora.
func honeyPayload(f *pb.HoneypotFeed) []byte {
	return []byte(fmt.Sprintf("%s|%s|%s|%s|%s|%s|%d|%d|%s|%s",
		f.De, f.Alvo, f.Nivel.String(), f.Motivo, f.IdConvite, f.FpHash,
		f.Ts, f.Tentativas, strings.Join(f.VmEvidence, ","), f.Pubkey))
}

// SignHoneyFeed preenche pubkey+assinatura — exportado para testes/CLI.
func SignHoneyFeed(id *crypto.Identity, f *pb.HoneypotFeed) {
	if id == nil {
		return
	}
	f.Pubkey = id.PublicKeyB64()
	f.Assinatura = base64.RawURLEncoding.EncodeToString(id.Sign(honeyPayload(f)))
}

// verifyHoneyFeed exige assinatura válida — feed sem assinatura é drop
// (não há transição legada para este tipo).
func (s *Server) verifyHoneyFeed(f *pb.HoneypotFeed) bool {
	if f.Assinatura == "" || f.Pubkey == "" {
		return false
	}
	sig, err := base64.RawURLEncoding.DecodeString(f.Assinatura)
	if err != nil {
		return false
	}
	return crypto.Verify(f.Pubkey, honeyPayload(f), sig) == nil
}

// PublishHoney emite um feed local: assina com a identidade do nó,
// força de=s.myIP e ttl=4, registra em honeypot_feed.jsonl e envia a
// todos os peers. Chamado pelo callback OnObserve do bootstrap.
func (s *Server) PublishHoney(f *pb.HoneypotFeed) {
	if f == nil {
		return
	}
	f.De = s.myIP
	f.Ttl = 4
	SignHoneyFeed(s.signer, f)
	s.appendHoneyFeed(f)
	env, err := protocol.NewEnvelope(pb.MessageType_HONEYPOT_FEED, 1, f, protocol.NewMsgID())
	if err != nil {
		return
	}
	for _, p := range s.Peers() {
		if p.IpFixo == "" || p.IpFixo == s.myIP {
			continue
		}
		go s.deliver(env, p.IpFixo)
	}
	fmt.Fprintf(os.Stderr, "honeypot: %s alvo=%s nivel=%s motivo=%s tentativas=%d\n",
		f.De, f.Alvo, f.Nivel.String(), f.Motivo, f.Tentativas)
}

// appendHoneyFeed grava o evento em honeypot_feed.jsonl (0600,
// append-only — "logs imutáveis", §3.2).
func (s *Server) appendHoneyFeed(f *pb.HoneypotFeed) {
	dir := s.storeDir
	if dir == "" {
		return
	}
	path := filepath.Join(dir, "honeypot_feed.jsonl")
	raw, err := protojson.Marshal(f)
	if err != nil {
		return
	}
	fh, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	defer fh.Close()
	fh.Write(append(raw, '\n'))
	fmt.Fprintf(os.Stderr, "honeypot[%s]: alvo=%s nivel=%s motivo=%s\n",
		f.De, f.Alvo, f.Nivel.String(), f.Motivo)
}

// gossipHoneyFeed repropaga com ttl-1 (dedup por msg_id).
func (s *Server) gossipHoneyFeed(f *pb.HoneypotFeed, msgID string) {
	if f.Ttl <= 1 {
		return
	}
	f.Ttl--
	env, err := protocol.NewEnvelope(pb.MessageType_HONEYPOT_FEED, 1, f, msgID)
	if err != nil {
		return
	}
	for _, p := range s.Peers() {
		if p.IpFixo == "" || p.IpFixo == s.myIP {
			continue
		}
		go s.deliver(env, p.IpFixo)
	}
}

// SendTyping avisa um peer que estamos digitando (MSG TYPING).
// Chamadas devem ser throttled pelo cliente (ex.: 1 a cada 3s).
func (s *Server) SendTyping(para string) {
	env, err := protocol.NewEnvelope(pb.MessageType_TYPING, 1,
		&pb.Typing{De: s.myIP, Para: para, Ts: time.Now().UnixMilli()}, "")
	if err != nil {
		return
	}
	go s.deliver(env, para)
}

// HistEntry é uma mensagem do histórico local (history.jsonl).
type HistEntry struct {
	Dir   string // "in" | "out"
	De    string
	Para  string
	Texto string
	Ts    int64 // unix millis
}

// History lê as últimas n mensagens do history.jsonl (decifra linhas
// E1: com a chave derivada da identidade local). with filtra por
// ip_fixo da outra ponta ("" = tudo). Ordenado por ts.
func (s *Server) History(with string, n int) []HistEntry {
	if s.storeDir == "" {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(s.storeDir, "history.jsonl"))
	if err != nil {
		return nil
	}
	var key [32]byte
	hasKey := false
	if s.signer != nil {
		key, hasKey = s.signer.StoreKey(), true
	}
	var out []HistEntry
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "E1:") {
			blob, err := base64.RawURLEncoding.DecodeString(line[3:])
			if err != nil || !hasKey {
				continue
			}
			dec, err := crypto.DecryptStore(key, blob)
			if err != nil {
				continue
			}
			line = string(dec)
		}
		var m HistEntry
		if json.Unmarshal([]byte(line), &m) != nil {
			continue
		}
		if with != "" && m.De != with && m.Para != with {
			continue
		}
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Ts < out[j].Ts })
	if n > 0 && len(out) > n {
		out = out[len(out)-n:]
	}
	return out
}
