// Package redeem implementa o resgate de convite via Noise XX
// (docs/protocolo.md §2 e §4).
package redeem

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	"stahc/internal/handshake"
	"stahc/internal/invite"
	pb "stahc/internal/protocol/pb"
)

// Bootstrap é o nó que resgata convites (PoC: registrador em memória).
type Bootstrap struct {
	static handshake.DHKey
	ln     net.Listener

	mu           sync.Mutex
	redeemed     map[string]bool // id_convite já usado
	members      []*pb.PeerInfo  // malha atual (seed inicial + resgatados)
	fingerprints map[string]*pb.HwFingerprint
	badFP        map[string]bool // hash de fingerprint marcado como abusivo
	nextIP       int             // contador simples para PoC

	// OnJoin é chamado após resgate bem-sucedido com o PeerInfo do
	// novo membro — o chamador (seed membro da malha) deve fazer
	// hot-add no WG, pois o bootstrap é quem primeiro conhece o peer.
	OnJoin func(p *pb.PeerInfo)

	// OnObserve emite telemetria de abuso para a malha
	// (HONEYPOT_FEED, docs/protocolo.md §4.2). SelfIP é o ip_fixo
	// do observador (seed). Agregação anti-amplificação: nível ≥2
	// emite na hora; 0/1 no máximo 1 feed por (alvo,motivo)/15min.
	OnObserve func(f *pb.HoneypotFeed)
	SelfIP    string
	Prefix    string // prefixo IPv6 dos ip_fixo (default fd00:57ac::)

	obsAgg map[string]*obsAgg // chave "alvo|motivo" → agregador
	obsMu  sync.Mutex         // separado de mu: observe roda com e sem lock

	statePath string // se != "", persiste registro em JSON
}

// obsAgg agrega ocorrências de um mesmo (alvo,motivo) entre emissões.
type obsAgg struct {
	count uint32
	last  time.Time
}

// state é o formato do arquivo de registro persistente.
type state struct {
	StaticPriv   string                       `json:"static_priv"` // DH25519 bootstrap (b64)
	Members      []*pb.PeerInfo               `json:"members"`
	Redeemed     []string                     `json:"redeemed"`
	NextIP       int                          `json:"next_ip"`
	Fingerprints map[string]*pb.HwFingerprint `json:"fingerprints"`
	BadFP        map[string]bool              `json:"bad_fp"`
}

// NewBootstrapStateful é como NewBootstrapKey, mas carrega/salva o
// registro em path (JSON, 0600): membros, convites usados, fingerprints
// e a chave estática do bootstrap — reiniciar não zera a malha.
func NewBootstrapStateful(seedMembers []*pb.PeerInfo, path string) (*Bootstrap, error) {
	b := &Bootstrap{
		redeemed:     map[string]bool{},
		members:      seedMembers,
		fingerprints: map[string]*pb.HwFingerprint{},
		badFP:        map[string]bool{},
		obsAgg:       map[string]*obsAgg{},
		nextIP:       0x100,
		statePath:    path,
	}

	if path != "" {
		if raw, err := os.ReadFile(path); err == nil {
			var st state
			if err := json.Unmarshal(raw, &st); err == nil {
				if priv, err := base64.StdEncoding.DecodeString(st.StaticPriv); err == nil && len(priv) == 32 {
					b.static.Private = priv
				}
				b.members = mergeMembers(seedMembers, st.Members)
				for _, id := range st.Redeemed {
					b.redeemed[id] = true
				}
				b.fingerprints = st.Fingerprints
				if st.BadFP != nil {
					b.badFP = st.BadFP
				}
				if st.NextIP > 0 {
					b.nextIP = st.NextIP
				}
			}
		}
	}

	if len(b.static.Private) != 32 {
		kp, err := handshake.GenKey()
		if err != nil {
			return nil, err
		}
		b.static = kp
	} else {
		// Deriva a pública a partir da privada salva.
		pub, err := handshake.PubFromPriv(b.static.Private)
		if err != nil {
			return nil, err
		}
		b.static.Public = pub
	}
	return b, nil
}

// mergeMembers une seeds e membros persistidos, dedup por ip_fixo.
func mergeMembers(seeds, saved []*pb.PeerInfo) []*pb.PeerInfo {
	seen := map[string]bool{}
	out := []*pb.PeerInfo{}
	for _, p := range append(append([]*pb.PeerInfo{}, seeds...), saved...) {
		if p.IpFixo == "" || seen[p.IpFixo] {
			continue
		}
		seen[p.IpFixo] = true
		out = append(out, p)
	}
	return out
}

// persist grava o estado em disco (chamado com mu já travado).
func (b *Bootstrap) persist() {
	if b.statePath == "" {
		return
	}
	redeemed := make([]string, 0, len(b.redeemed))
	for id := range b.redeemed {
		redeemed = append(redeemed, id)
	}
	st := state{
		StaticPriv:   base64.StdEncoding.EncodeToString(b.static.Private),
		Members:      b.members,
		Redeemed:     redeemed,
		NextIP:       b.nextIP,
		Fingerprints: b.fingerprints,
		BadFP:        b.badFP,
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return
	}
	os.MkdirAll(filepath.Dir(b.statePath), 0o700)
	tmp := b.statePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return
	}
	os.Rename(tmp, b.statePath)
}

// NewBootstrapKey gera o par de chaves do bootstrap.
// seedMembers: membros iniciais da malha (ex.: os dois pais), no formato PeerInfo.
func NewBootstrapKey(seedMembers []*pb.PeerInfo) (*Bootstrap, handshake.DHKey, error) {
	kp, err := handshake.GenKey()
	if err != nil {
		return nil, kp, err
	}
	return &Bootstrap{
		static:       kp,
		redeemed:     map[string]bool{},
		members:      seedMembers,
		fingerprints: map[string]*pb.HwFingerprint{},
		badFP:        map[string]bool{},
		nextIP:       0x100,
	}, kp, nil
}

// StaticPubB64 retorna a chave pública do bootstrap em base64.
func (b *Bootstrap) StaticPubB64() string {
	return base64.StdEncoding.EncodeToString(b.static.Public)
}

// Listen abre o listener TCP do bootstrap.
func (b *Bootstrap) Listen(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	b.ln = ln
	return nil
}

// Addr retorna o endereço real do listener (resolve ":0" → porta sorteada).
func (b *Bootstrap) Addr() string {
	if b.ln == nil {
		return ""
	}
	return b.ln.Addr().String()
}

// Serve aceita conexões de resgate até Close.
func (b *Bootstrap) Serve() error {
	for {
		c, err := b.ln.Accept()
		if err != nil {
			return err
		}
		go b.handle(c)
	}
}

// Close encerra o listener.
func (b *Bootstrap) Close() error {
	if b.ln == nil {
		return nil
	}
	return b.ln.Close()
}

// Members retorna a malha atual conhecida pelo bootstrap.
func (b *Bootstrap) Members() []*pb.PeerInfo {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]*pb.PeerInfo(nil), b.members...)
}

func (b *Bootstrap) handle(c net.Conn) {
	defer c.Close()
	sess, _, payload, err := handshake.ResponderHandshake(c, b.static)
	if err != nil {
		return // handshake falhou — descarte silencioso (§3.6)
	}
	defer sess.Close()

	req := &pb.RedeemRequest{}
	if err := proto.Unmarshal(payload, req); err != nil {
		return
	}

	resp, joined := b.validate(req, c.RemoteAddr().String())
	raw, _ := proto.Marshal(resp)
	sess.Send(raw)
	if joined != nil && b.OnJoin != nil {
		go b.OnJoin(joined)
	}
}

// ipOf monta um ip_fixo a partir do prefixo configurado.
func (b *Bootstrap) ipOf(sufixo string) string {
	p := b.Prefix
	if p == "" {
		p = "fd00:57ac::"
	}
	return p + sufixo
}

// observe registra um evento de abuso e, se a agregação permitir,
// emite HoneypotFeed via OnObserve (docs/protocolo.md §4.2).
// nível ≥2 emite imediatamente; 0/1 no máximo 1 feed por
// (alvo,motivo) a cada 15min — o resto só incrementa o contador.
// Seguro chamar com ou sem b.mu (usa obsMu próprio).
func (b *Bootstrap) observe(nivel pb.HoneypotNivel, motivo string, req *pb.RedeemRequest, alvo string) {
	if b.OnObserve == nil {
		return
	}
	fpHash, vmEv := "", []string(nil)
	if req.HwFingerprint != nil {
		fpHash = req.HwFingerprint.Hash
		if len(req.HwFingerprint.VmEvidence) > 0 {
			vmEv = []string{string(req.HwFingerprint.VmEvidence)}
		}
	}
	key := alvo + "|" + motivo
	b.obsMu.Lock()
	if b.obsAgg == nil {
		b.obsAgg = map[string]*obsAgg{}
	}
	a := b.obsAgg[key]
	if a == nil {
		a = &obsAgg{}
		b.obsAgg[key] = a
	}
	a.count++
	emit := nivel >= pb.HoneypotNivel_HONEYPOT_IMEDIATO ||
		time.Since(a.last) >= 15*time.Minute
	if emit {
		a.last = time.Now()
	}
	count := a.count
	b.obsMu.Unlock()
	if !emit {
		return
	}
	f := &pb.HoneypotFeed{
		De: b.SelfIP, Ts: time.Now().Unix(), Alvo: alvo,
		Nivel: nivel, Motivo: motivo, IdConvite: req.IdConvite,
		FpHash: fpHash, VmEvidence: vmEv, Tentativas: count, Ttl: 4,
	}
	b.OnObserve(f)
}

// honeypotResponse devolve um sucesso plausível para alvos de
// honeypot: IP determinístico da faixa ::f000-::ffff (nunca roteia),
// peers reais da malha — mas o membro não é registrado nem recebe
// hot-add, então o túnel WG nunca estabelece.
func (b *Bootstrap) honeypotResponse(req *pb.RedeemRequest) *pb.RedeemResponse {
	sum := sha256.Sum256([]byte(req.IdConvite))
	fakeIP := b.ipOf(fmt.Sprintf("f%03x", sum[0]))
	peers := append([]*pb.PeerInfo(nil), b.members...)
	return &pb.RedeemResponse{
		IpFixo:          fakeIP,
		ConfigWireguard: []byte("poc"),
		PeersIniciais:   []string{b.ipOf("1")},
		Peers:           peers,
	}
}

// validate aplica as regras do resgate com resposta graduada
// (docs/protocolo.md §4): bloqueio / honeypot / sucesso.
// Retorna a resposta e, em caso de sucesso, o PeerInfo do novo membro.
func (b *Bootstrap) validate(req *pb.RedeemRequest, alvo string) (*pb.RedeemResponse, *pb.PeerInfo) {
	// Valida assinatura + expiração do convite serializado.
	inv, err := invite.Parse(req.Convite)
	if err != nil || inv.IdConvite != req.IdConvite || inv.Credencial != req.Credencial {
		b.observe(pb.HoneypotNivel_HONEYPOT_OBSERVACAO, "convite_invalido", req, alvo)
		return &pb.RedeemResponse{}, nil // rejeição silenciosa
	}
	if invite.Expired(inv) {
		b.observe(pb.HoneypotNivel_HONEYPOT_OBSERVACAO, "expirado", req, alvo)
		return &pb.RedeemResponse{}, nil
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	fpHash, isVM := "", false
	if req.HwFingerprint != nil {
		fpHash = req.HwFingerprint.Hash
		isVM = len(req.HwFingerprint.VmEvidence) > 0
	}

	// Resposta graduada (docs/protocolo.md §4):
	// - fingerprint reincidente de abuso → bloqueio (resposta vazia)
	// - VM ou reuso de convite → honeypot: sucesso plausível, mas o
	//   membro nunca entra na malha (túnel não fecha)
	if fpHash != "" && b.badFP[fpHash] {
		b.observe(pb.HoneypotNivel_HONEYPOT_BLOQUEIO, "fp_bloqueado", req, alvo)
		return &pb.RedeemResponse{}, nil
	}
	if isVM || b.redeemed[req.IdConvite] {
		motivo := "convite_reuso"
		nivel := pb.HoneypotNivel_HONEYPOT_OBSERVACAO
		if isVM {
			motivo, nivel = "vm_detectada", pb.HoneypotNivel_HONEYPOT_IMEDIATO
		}
		b.observe(nivel, motivo, req, alvo)
		b.redeemed[req.IdConvite] = true // queima o convite também no honeypot
		if fpHash != "" {
			b.badFP[fpHash] = true
		}
		if req.HwFingerprint != nil {
			b.fingerprints[req.IdConvite] = req.HwFingerprint
		}
		b.persist()
		return b.honeypotResponse(req), nil
	}

	b.redeemed[req.IdConvite] = true
	if req.HwFingerprint != nil {
		b.fingerprints[req.IdConvite] = req.HwFingerprint
	}

	ip := b.ipOf(fmt.Sprintf("%x", b.nextIP))
	b.nextIP++

	peers := append([]*pb.PeerInfo(nil), b.members...)

	// Registra o novo membro na malha. Endpoint vem do report do
	// próprio membro (WG roaming resolve mudanças futuras).
	var joined *pb.PeerInfo
	if req.WgPubkey != "" {
		joined = &pb.PeerInfo{
			WgPubkey: req.WgPubkey,
			Endpoint: req.WgEndpoint,
			IpFixo:   ip,
			IdPubkey: req.ChaveEd25519Pub,
		}
		b.members = append(b.members, joined)
	}
	b.persist()

	return &pb.RedeemResponse{
		IpFixo:          ip,
		ConfigWireguard: []byte("poc"),
		PeersIniciais:   []string{b.ipOf("1")},
		Peers:           peers,
	}, joined
}

// RedeemResult é o resultado do resgate pelo novo membro.
type RedeemResult struct {
	Session *handshake.Session
	Resp    *pb.RedeemResponse
	PeerPub []byte // estática do bootstrap (para pinning)
}

// Close fecha a sessão de resgate.
func (r *RedeemResult) Close() error { return r.Session.Close() }

// Do executa o resgate: conecta, handshake XX, envia RedeemRequest
// como payload da última mensagem do handshake, recebe RedeemResponse.
// wgPubB64/wgEndpoint: chave pública e endpoint WG do novo membro.
func Do(addr, inviteStr, memberPubB64, wgPubB64, wgEndpoint string, fp *pb.HwFingerprint, expectBootstrapPub []byte) (*RedeemResult, error) {
	inv, err := invite.Parse(inviteStr)
	if err != nil {
		return nil, fmt.Errorf("convite inválido: %w", err)
	}
	if invite.Expired(inv) {
		return nil, fmt.Errorf("convite expirado")
	}

	conn, err := handshake.DialTCP(addr)
	if err != nil {
		return nil, err
	}

	static, err := handshake.GenKey() // DH do membro no handshake (efêmero no PoC)
	if err != nil {
		conn.Close()
		return nil, err
	}

	req := &pb.RedeemRequest{
		IdConvite:       inv.IdConvite,
		Credencial:      inv.Credencial,
		ChaveEd25519Pub: memberPubB64,
		HwFingerprint:   fp,
		Convite:         inviteStr,
		WgPubkey:        wgPubB64,
		WgEndpoint:      wgEndpoint,
	}
	payload, _ := proto.Marshal(req)

	sess, peerPub, err := handshake.InitiatorHandshake(conn, static, payload)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("handshake: %w", err)
	}

	// Pinning: se o pacote trouxe a pubkey do bootstrap, confere.
	if len(expectBootstrapPub) > 0 && string(peerPub) != string(expectBootstrapPub) {
		sess.Close()
		return nil, fmt.Errorf("bootstrap pubkey divergente — possível MITM")
	}

	raw, err := sess.Recv()
	if err != nil {
		sess.Close()
		return nil, fmt.Errorf("resposta: %w", err)
	}
	resp := &pb.RedeemResponse{}
	if err := proto.Unmarshal(raw, resp); err != nil {
		sess.Close()
		return nil, err
	}
	return &RedeemResult{Session: sess, Resp: resp, PeerPub: peerPub}, nil
}
