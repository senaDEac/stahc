// stahc — chat P2P estilo MSN (Fase 0/1: identidade, convite, envelope).
package main

import (
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"stahc/internal/asset"
	"stahc/internal/backup"
	"stahc/internal/blocks"
	"stahc/internal/crypto"
	"stahc/internal/hw"
	"stahc/internal/invite"
	"stahc/internal/mesh"
	"stahc/internal/pkgpack"
	"stahc/internal/protocol"
	pb "stahc/internal/protocol/pb"
	"stahc/internal/redeem"
	"stahc/internal/transport/wg"
	"stahc/internal/ui"
	"stahc/internal/version"
)

const usage = `uso: stahc <comando> [flags]

comandos:
  id        mostra identidade Ed25519 e fingerprint de hardware
  invite    gera um convite de uso único
  pack      gera convite-pacote .stahcpkg (app + identidade do novo membro)
  inspect   valida e exibe um convite serializado
  wgkey     gera par de chaves WireGuard (Curve25519)
  wg        sobe nó WireGuard (PoC — requer /dev/net/tun)
  chat      escuta mensagens no túnel (requer nó wg ativo)
  send      envia mensagem de chat 1:1
  redeemd   sobe bootstrap de resgate (Noise XX)
  redeem    resgata um convite no bootstrap
  join      resgata convite e entra na malha WG (-invite ou -pkg/-key)
  seed      seed completo: WG + resgate + malha (emite convites)
  backup    gera backup criptografado do membro (.stahcbkp + frase)
  restore   restaura backup com a frase de recuperação
  roster    consulta membros+presença de um peer da malha
  block     bloqueia/desbloqueia ip_fixo (blocklist local)
  asset     assets P2P content-addressed (import/list/get)
  contact   gerencia contatos locais (-add ip [-name n] / -del / -list)
  group     gerencia grupos locais (-join / -leave / -list)
  history   histórico local de mensagens (-with ip -n N)
  alias     consulta/define o apelido de exibição do membro
  status    saúde local do nó (estado em disco, totais)
  version   versão do binário
  release   builda release versionado e registra como asset
  releasekey gera chave de assinatura de updates (Ed25519)

flags do invite:
  -endpoints  lista IP:porta de bootstrap separada por vírgula
  -ttl        validade do convite (ex.: 24h, 30m) — default 24h
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}

	var err error
	switch os.Args[1] {
	case "id":
		err = ui.ShowIdentity()
	case "invite":
		err = cmdInvite(os.Args[2:])
	case "pack":
		err = cmdPack(os.Args[2:])
	case "inspect":
		err = cmdInspect(os.Args[2:])
	case "wgkey":
		err = cmdWGKey(os.Args[2:])
	case "wg":
		err = cmdWG(os.Args[2:])
	case "chat":
		err = cmdChat(os.Args[2:])
	case "send":
		err = cmdSend(os.Args[2:])
	case "redeemd":
		err = cmdRedeemDaemon(os.Args[2:])
	case "redeem":
		err = cmdRedeem(os.Args[2:])
	case "join":
		err = cmdJoin(os.Args[2:])
	case "seed":
		err = cmdSeed(os.Args[2:])
	case "backup":
		err = cmdBackup(os.Args[2:])
	case "restore":
		err = cmdRestore(os.Args[2:])
	case "asset":
		err = cmdAsset(os.Args[2:])
	case "roster":
		err = cmdRoster(os.Args[2:])
	case "block":
		err = cmdBlock(os.Args[2:])
	case "history":
		err = cmdHistory(os.Args[2:])
	case "version":
		fmt.Println(version.Version)
	case "release":
		err = cmdRelease(os.Args[2:])
	case "releasekey":
		err = cmdReleaseKey(os.Args[2:])
	case "contact":
		err = cmdContact(os.Args[2:])
	case "status":
		err = cmdStatus(os.Args[2:])
	case "alias":
		err = cmdAlias(os.Args[2:])
	case "group":
		err = cmdGroup(os.Args[2:])
	case "grouprole":
		err = cmdGroupRole(os.Args[2:])
	case "firewall":
		err = cmdFirewall(os.Args[2:])
	default:
		fmt.Fprintf(os.Stderr, "comando desconhecido: %s\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(1)
	}
}

func cmdInvite(args []string) error {
	fs := flag.NewFlagSet("invite", flag.ExitOnError)
	endpoints := fs.String("endpoints", "", "lista IP:porta separada por vírgula")
	ttlStr := fs.String("ttl", "24h", "validade do convite")
	if err := fs.Parse(args); err != nil {
		return err
	}

	eps := splitEndpoints(*endpoints)
	if len(eps) == 0 {
		return fmt.Errorf("informe -endpoints com ao menos um bootstrap node")
	}
	ttl, err := time.ParseDuration(*ttlStr)
	if err != nil {
		return fmt.Errorf("ttl inválido: %w", err)
	}

	id, err := crypto.LoadOrCreate()
	if err != nil {
		return err
	}
	s, inv, err := invite.Create(id, eps, ttl)
	if err != nil {
		return err
	}
	fmt.Println(s)
	fmt.Fprintf(os.Stderr, "convite %s — expira em %s\n", inv.IdConvite,
		time.Unix(inv.ExpiraEm, 0).Format(time.RFC3339))
	return nil
}

// splitEndpoints converte "a:1,b:2" em lista, ignorando vazios.
func splitEndpoints(s string) []string {
	var out []string
	for _, e := range strings.Split(s, ",") {
		if e = strings.TrimSpace(e); e != "" {
			out = append(out, e)
		}
	}
	return out
}

// cmdPack gera o convite-pacote: identidade Ed25519 + WG do novo membro,
// convite assinado e metadados de bootstrap, tudo num container .stahcpkg
// cifrado (AES-256-GCM). O unlock impresso deve acompanhar o arquivo.
// Ex.: stahc pack -endpoints 100.78.128.59:9997 -out maria.stahcpkg
func cmdPack(args []string) error {
	fs := flag.NewFlagSet("pack", flag.ExitOnError)
	endpoints := fs.String("endpoints", "", "lista IP:porta de bootstrap separada por vírgula")
	ttlStr := fs.String("ttl", "24h", "validade do convite")
	out := fs.String("out", "", "arquivo .stahcpkg de saída (default: stahc-convite-<id>.stahcpkg)")
	ipFixo := fs.String("ip", "", "IP fixo reservado para o novo membro (informativo)")
	bootstrapPub := fs.String("bootstrap-pub", "", "pubkey DH25519 do bootstrap p/ pinning (b64)")
	withBinary := fs.Bool("binary", false, "embute o executável stahc atual no pacote")
	if err := fs.Parse(args); err != nil {
		return err
	}

	eps := splitEndpoints(*endpoints)
	if len(eps) == 0 {
		return fmt.Errorf("informe -endpoints com ao menos um bootstrap node")
	}
	ttl, err := time.ParseDuration(*ttlStr)
	if err != nil {
		return fmt.Errorf("ttl inválido: %w", err)
	}

	emissor, err := crypto.LoadOrCreate()
	if err != nil {
		return err
	}
	membro, err := crypto.Generate() // identidade do NOVO membro — gerada aqui, nunca no destinatário
	if err != nil {
		return err
	}
	wgPriv, wgPub, err := wg.GenKey()
	if err != nil {
		return err
	}
	invStr, inv, err := invite.Create(emissor, eps, ttl)
	if err != nil {
		return err
	}

	var bin []byte
	if *withBinary {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		if bin, err = os.ReadFile(exe); err != nil {
			return fmt.Errorf("ler executável: %w", err)
		}
	}

	unlockDisp, unlock, err := pkgpack.NewUnlock()
	if err != nil {
		return err
	}
	data, err := pkgpack.Build(pkgpack.Options{
		Convite:        invStr,
		IdentityPEM:    membro.MarshalPEM(),
		IdentityPubB64: membro.PublicKeyB64(),
		WgPrivB64:      wgPriv,
		WgPubB64:       wgPub,
		IpFixo:         *ipFixo,
		BootstrapPub:   *bootstrapPub,
		Endpoints:      eps,
		Binary:         bin,
	}, unlock)
	if err != nil {
		return err
	}

	outPath := *out
	if outPath == "" {
		outPath = "stahc-convite-" + inv.IdConvite + ".stahcpkg"
	}
	if err := os.WriteFile(outPath, data, 0o600); err != nil {
		return err
	}

	fmt.Fprintf(os.Stderr, "pacote %s gravado (%d bytes)\n", outPath, len(data))
	fmt.Fprintf(os.Stderr, "convite %s — expira em %s\n", inv.IdConvite,
		time.Unix(inv.ExpiraEm, 0).Format(time.RFC3339))
	fmt.Fprintf(os.Stderr, "UNLOCK (entregar junto ao pacote, ex.: fragmento da URL):\n%s\n", unlockDisp)
	return nil
}

func cmdInspect(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("uso: stahc inspect <convite>")
	}
	inv, err := invite.Parse(args[0])
	if err != nil {
		return err
	}
	status := "válido"
	if invite.Expired(inv) {
		status = "EXPIRADO"
	}
	fmt.Printf("convite %s — %s\n", inv.IdConvite, status)
	fmt.Printf("  endpoints: %s\n", strings.Join(inv.Endpoints, ", "))
	fmt.Printf("  expira: %s\n", time.Unix(inv.ExpiraEm, 0).Format(time.RFC3339))
	fmt.Printf("  emissor: %s\n", inv.EmissorPubkey)
	fmt.Printf("  assinatura: OK\n")
	return nil
}

func cmdWGKey(args []string) error {
	priv, pub, err := wg.GenKey()
	if err != nil {
		return err
	}
	fmt.Printf("private_key = %s\npublic_key  = %s\n", priv, pub)
	return nil
}

// cmdWG sobe um nó WireGuard PoC.
// -peer formato: pubkeyB64,endpoint,allowedCIDR (repetir com vírgula para vários)
//
//	Ex.: stahc wg -name stahc0 -priv <b64> -listen 51820 -addr fd00:57ac::1/128 \
//	      -peer "PUB,100.78.128.59:51820,fd00:57ac::2/128"
func cmdWG(args []string) error {
	fs := flag.NewFlagSet("wg", flag.ExitOnError)
	name := fs.String("name", "stahc0", "nome da interface TUN")
	priv := fs.String("priv", "", "chave privada WG (base64)")
	listen := fs.Int("listen", 51820, "porta UDP de escuta")
	addr := fs.String("addr", "", "endereço IPv6 do túnel (ex.: fd00:57ac::1/128)")
	peers := fs.String("peer", "", "peers: pub,endpoint,cidr separados por ';' para vários")
	meshPort := fs.Int("mesh", 7777, "porta TCP da malha (chat/peer-exchange); 0 desativa")
	presence := fs.Duration("presence", 15*time.Second, "intervalo do heartbeat PRESENCE; 0 desativa")
	consoleTo := fs.String("console", "", "ip_fixo para chat interativo no stdin (console)")
	endpoint := fs.String("endpoint", "", "endpoint WG público a reportar (IP:porta)")
	uiFlag := fs.Bool("ui", false, "abre UI web local (http://127.0.0.1:porta)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *priv == "" || *addr == "" {
		return fmt.Errorf("informe -priv e -addr")
	}
	if runtime.GOOS != "linux" {
		return fmt.Errorf("wg PoC só implementado para linux por ora (TUN real)")
	}

	node, err := wg.NewNode(*name, *priv, *listen)
	if err != nil {
		return err
	}
	defer node.Close()

	peersCfg := []struct{ pub, ep, cidr string }{}
	if *peers != "" {
		for _, p := range strings.Split(*peers, ";") {
			parts := strings.Split(strings.TrimSpace(p), ",")
			if len(parts) != 3 {
				return fmt.Errorf("peer mal formado (esperado pub,endpoint,cidr): %s", p)
			}
			pub, ep, cidr := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2])
			if err := node.AddPeer(pub, ep, cidr, 25); err != nil {
				return err
			}
			peersCfg = append(peersCfg, struct{ pub, ep, cidr string }{pub, ep, cidr})
		}
	}

	pub, err := node.PublicKey()
	if err == nil {
		fmt.Fprintf(os.Stderr, "nó %s no ar — pubkey WG: %s\n", *name, pub)
	}

	// Configura endereço e rotas via netlink (equivalente ao wg-quick).
	routeCIDRs := make([]string, 0, len(peersCfg))
	for _, pc := range peersCfg {
		routeCIDRs = append(routeCIDRs, pc.cidr)
	}
	if err := node.Configure(*addr, routeCIDRs); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "endereço %s atribuído a %s — túnel ativo (Ctrl+C para sair)\n", *addr, *name)

	if *meshPort > 0 {
		self := &pb.PeerInfo{WgPubkey: pub, IpFixo: strings.SplitN(*addr, "/", 2)[0], Endpoint: *endpoint}
		signer, err := crypto.LoadOrCreate()
		if err != nil {
			return err
		}
		return serveMesh(node, *addr, *meshPort, peersInfoFromCfg(peersCfg), self, signer, *presence, *consoleTo, *uiFlag)
	}
	node.Wait()
	return nil
}

// peersInfoFromCfg converte a config -peer em PeerInfo para o mesh.Server.
func peersInfoFromCfg(cfg []struct{ pub, ep, cidr string }) []*pb.PeerInfo {
	out := make([]*pb.PeerInfo, 0, len(cfg))
	for _, pc := range cfg {
		out = append(out, &pb.PeerInfo{
			WgPubkey: pc.pub,
			Endpoint: pc.ep,
			IpFixo:   strings.SplitN(pc.cidr, "/", 2)[0],
		})
	}
	return out
}

// serveMesh sobe o listener de malha no IP do túnel e despacha envelopes.
// self é nosso PeerInfo (heartbeat); presence é o intervalo do heartbeat
// (<=0 desativa). addrCIDR no formato "fd00:57ac::X/128".
func serveMesh(node *wg.Node, addrCIDR string, port int, initial []*pb.PeerInfo, self *pb.PeerInfo, signer *crypto.Identity, presence time.Duration, consoleTo string, uiFlag bool) error {
	myIP := strings.SplitN(addrCIDR, "/", 2)[0]
	ln, err := protocol.Listen(mesh.Addr(myIP, port))
	if err != nil {
		return err
	}
	defer ln.Close()
	fmt.Fprintf(os.Stderr, "malha ouvindo em %s\n", ln.Addr())
	srv := mesh.NewServer(node, myIP, port, initial)
	srv.SetSelf(self)
	if signer != nil {
		srv.SetSigner(signer)
	}
	if bl, err := blocks.Open(mustBlockPath()); err == nil {
		srv.SetBlocks(bl)
		srv.SetStoreDir(filepath.Dir(mustBlockPath()))
		if cl, err := blocks.Open(contactPath()); err == nil {
			srv.SetContacts(cl)
		}
		if gl, err := blocks.Open(groupPath()); err == nil {
			srv.SetGroups(gl)
		}
		srv.LoadProfile()
		srv.LoadAvatar()
	}
	applyUpdateEnv(srv)
	serveMeshTailscale(srv, port)
	go srv.RunHeartbeat(presence)
	go func() {
		time.Sleep(2 * time.Second) // deixa a malha estabilizar
		srv.BroadcastAssets()
		srv.BroadcastUpdates()
	}()
	if consoleTo != "" {
		go consoleLoop(myIP, consoleTo, port, srv)
	}
	if uiFlag {
		// RunChat sobe a UI web local e retorna; Serve já roda em
		// goroutine. select{} mantém o nó vivo headless.
		go srv.Serve(ln)
		ui.RunChat(srv, myIP)
		select {}
	}
	return srv.Serve(ln)
}

// serveMeshTailscale abre listeners de malha extras nos endereços
// tailscale* — fallback quando o ip_fixo do peer não é alcançável
// fora do túnel WG (ex.: seed com addr fd00:57ac::). O tráfego nesses
// listeners chega criptografado pelo próprio tailscale.
func serveMeshTailscale(srv *mesh.Server, port int) {
	for _, ta := range mesh.TailscaleAddrs() {
		ln, err := protocol.Listen(net.JoinHostPort(ta, strconv.Itoa(port)))
		if err != nil {
			continue
		}
		fmt.Fprintf(os.Stderr, "malha também ouvindo em %s (tailscale)\n", ln.Addr())
		go srv.Serve(ln)
	}
}

// cmdSeed sobe um seed completo: nó WG + bootstrap de resgate + malha.
// É o único que registra convites; membros não emitem (relatorio §3.4).
// No resgate bem-sucedido, faz hot-add do novo peer no WG e repassa
// via gossip — o novo membro nasce alcançável sem passo manual.
//
//	Ex.: stahc seed -name stahc0 -priv <b64> -listen 51820 \
//	      -addr fd00:57ac::2/128 -redeem :9997 \
//	      -peer "PUB,100.100.51.5:51820,fd00:57ac::1/128" \
//	      -member "PUB,100.100.51.5:51820,fd00:57ac::1"
func cmdSeed(args []string) error {
	fs := flag.NewFlagSet("seed", flag.ExitOnError)
	name := fs.String("name", "stahc0", "nome da interface TUN")
	priv := fs.String("priv", "", "chave privada WG (base64)")
	listen := fs.Int("listen", 51820, "porta UDP WG")
	addr := fs.String("addr", "", "endereço IPv6 do túnel (ex.: fd00:57ac::2/128)")
	peers := fs.String("peer", "", "peers WG estáticos: pub,endpoint,cidr por ';'")
	redeemAddr := fs.String("redeem", "", "endereço TCP do bootstrap de resgate")
	prefix := fs.String("prefix", "fd00:57ac::", "prefixo IPv6 dos ip_fixo atribuídos")
	members := fs.String("member", "", "membros seed da malha: wgpub,endpoint,ip por ';'")
	stateFile := fs.String("state", "", "arquivo de registro persistente (JSON)")
	meshPort := fs.Int("mesh", 7777, "porta TCP da malha; 0 desativa")
	presence := fs.Duration("presence", 15*time.Second, "intervalo do heartbeat PRESENCE; 0 desativa")
	endpoint := fs.String("endpoint", "", "endpoint WG público a reportar (IP:porta) — sem ele os peers não configuram o túnel WG até este ip_fixo")
	uiFlag := fs.Bool("ui", false, "abre UI web local (http://127.0.0.1:porta)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *priv == "" || *addr == "" {
		return fmt.Errorf("informe -priv e -addr")
	}
	if runtime.GOOS != "linux" {
		return fmt.Errorf("seed só implementado para linux por ora")
	}

	// 1. Nó WG (igual cmdWG).
	node, err := wg.NewNode(*name, *priv, *listen)
	if err != nil {
		return err
	}
	defer node.Close()

	peersCfg := []struct{ pub, ep, cidr string }{}
	if *peers != "" {
		for _, p := range strings.Split(*peers, ";") {
			parts := strings.Split(strings.TrimSpace(p), ",")
			if len(parts) != 3 {
				return fmt.Errorf("peer mal formado: %s", p)
			}
			pub, ep, cidr := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2])
			if err := node.AddPeer(pub, ep, cidr, 25); err != nil {
				return err
			}
			peersCfg = append(peersCfg, struct{ pub, ep, cidr string }{pub, ep, cidr})
		}
	}
	routeCIDRs := make([]string, 0, len(peersCfg))
	for _, pc := range peersCfg {
		routeCIDRs = append(routeCIDRs, pc.cidr)
	}
	if err := node.Configure(*addr, routeCIDRs); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "seed WG no ar — %s (%d peers)\n", *addr, len(peersCfg))

	// 2. Bootstrap de resgate — criado antes da malha: os membros
	// persistidos no state reconstroem WG + peers no restart.
	myIP := strings.SplitN(*addr, "/", 2)[0]
	var b *redeem.Bootstrap
	if *redeemAddr != "" {
		var err error
		b, err = redeem.NewBootstrapStateful(parseMembers(*members), *stateFile)
		if err != nil {
			return err
		}
		defer b.Close()
	}

	// Membros registrados no bootstrap que não estão no -peer estático:
	// hot-add no WG + entram na malha (restart não perde a malha).
	seenIP := map[string]bool{}
	for _, pc := range peersCfg {
		seenIP[strings.SplitN(pc.cidr, "/", 2)[0]] = true
	}
	if b != nil {
		for _, m := range b.Members() {
			if m.IpFixo == "" || m.IpFixo == myIP || seenIP[m.IpFixo] ||
				m.WgPubkey == "" || m.Endpoint == "" {
				continue
			}
			cidr := m.IpFixo + "/128"
			if err := node.AddPeer(m.WgPubkey, m.Endpoint, cidr, 25); err != nil {
				fmt.Fprintf(os.Stderr, "membro %s: %v\n", m.IpFixo, err)
				continue
			}
			if err := node.AddRoute(cidr); err != nil {
				fmt.Fprintf(os.Stderr, "rota %s: %v\n", cidr, err)
			}
			seenIP[m.IpFixo] = true
			peersCfg = append(peersCfg, struct{ pub, ep, cidr string }{m.WgPubkey, m.Endpoint, cidr})
			fmt.Fprintf(os.Stderr, "membro restaurado: %s\n", m.IpFixo)
		}
	}

	// 3. Servidor de malha (chat + peer exchange + presença).
	initial := peersInfoFromCfg(peersCfg)
	var srv *mesh.Server
	if *meshPort > 0 {
		ln, err := protocol.Listen(mesh.Addr(myIP, *meshPort))
		if err != nil {
			return err
		}
		defer ln.Close()
		srv = mesh.NewServer(node, myIP, *meshPort, initial)
		if bl, err := blocks.Open(mustBlockPath()); err == nil {
			srv.SetBlocks(bl)
			srv.SetStoreDir(filepath.Dir(mustBlockPath()))
			if cl, err := blocks.Open(contactPath()); err == nil {
				srv.SetContacts(cl)
			}
			if gl, err := blocks.Open(groupPath()); err == nil {
				srv.SetGroups(gl)
			}
		}
		applyUpdateEnv(srv)
		serveMeshTailscale(srv, *meshPort)
		if pub, err := node.PublicKey(); err == nil {
			srv.SetSelf(&pb.PeerInfo{WgPubkey: pub, IpFixo: myIP, Endpoint: *endpoint})
		} else {
			fmt.Fprintf(os.Stderr, "seed: public key WG: %v\n", err)
		}
		srv.LoadProfile() // depois de SetSelf — self precisa existir
		srv.LoadAvatar()
		if id, err := crypto.LoadOrCreate(); err == nil {
			srv.SetSigner(id)
		}
		go srv.RunHeartbeat(*presence)
		go func() {
			time.Sleep(2 * time.Second)
			srv.BroadcastAssets()
			srv.BroadcastUpdates()
		}()
		fmt.Fprintf(os.Stderr, "malha ouvindo em %s\n", ln.Addr())
		go srv.Serve(ln)
	}

	// 4. Listen do bootstrap + OnJoin injeta o novo membro na malha.
	if b != nil {
		if err := b.Listen(*redeemAddr); err != nil {
			return err
		}
		b.OnJoin = func(p *pb.PeerInfo) {
			fmt.Fprintf(os.Stderr, "join: %s wg=%s ep=%s\n", p.IpFixo, p.WgPubkey, p.Endpoint)
			if srv != nil {
				srv.Learn(p) // hot-add + gossip aos demais peers
			}
		}
		// HONEYPOT_FEED: telemetria de abuso do resgate → gossip na malha.
		b.SelfIP = myIP
		b.Prefix = *prefix
		b.OnObserve = func(f *pb.HoneypotFeed) {
			if srv != nil {
				srv.PublishHoney(f)
			}
		}
		fmt.Fprintf(os.Stderr, "bootstrap de resgate em %s — pubkey: %s\n",
			b.Addr(), b.StaticPubB64())
		go b.Serve()
	}

	if *uiFlag && srv != nil {
		// RunChat sobe a UI web local e retorna; malha/heartbeat já
		// rodam em goroutines — o nó segue servindo headless.
		ui.RunChat(srv, myIP)
	}
	node.Wait()
	return nil
}

// cmdChat escuta envelopes MSG_1TO1 no endereço do túnel.
// Ex.: stahc chat -me fd00:57ac::1 -port 7777
func cmdChat(args []string) error {
	fs := flag.NewFlagSet("chat", flag.ExitOnError)
	me := fs.String("me", "", "meu IP fixo no túnel (ex.: fd00:57ac::1)")
	port := fs.Int("port", 7777, "porta TCP no túnel")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *me == "" {
		return fmt.Errorf("informe -me com seu IP do túnel")
	}
	addr := fmt.Sprintf("[%s]:%d", *me, *port)
	ln, err := protocol.Listen(addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	fmt.Fprintf(os.Stderr, "chat ouvindo em %s — Ctrl+C para sair\n", addr)

	conns := protocol.AcceptLoop(ln)
	for c := range conns {
		go func(c *protocol.Conn) {
			defer c.Close()
			for {
				env, err := c.Recv()
				if err != nil {
					return
				}
				if env.Tipo != pb.MessageType_MSG_1TO1 {
					continue
				}
				var msg pb.ChatMessage
				if err := protocol.DecodePayload(env, &msg); err != nil {
					fmt.Fprintln(os.Stderr, "payload inválido:", err)
					continue
				}
				ts := time.UnixMilli(msg.Ts).Format("15:04:05")
				fmt.Printf("%s [%s] %s\n", ts, msg.De, msg.Texto)
			}
		}(c)
	}
	return nil
}

// cmdSend envia uma mensagem de chat 1:1.
// Ex.: stahc send -me fd00:57ac::1 -to fd00:57ac::2:7777 -msg "oi"
func cmdSend(args []string) error {
	fs := flag.NewFlagSet("send", flag.ExitOnError)
	me := fs.String("me", "", "meu IP fixo no túnel")
	to := fs.String("to", "", "destino host:port (ex.: fd00:57ac::2:7777)")
	msg := fs.String("msg", "", "texto da mensagem")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *me == "" || *to == "" || *msg == "" {
		return fmt.Errorf("informe -me, -to e -msg")
	}
	// -to pode vir sem colchetes; garante formato [ip]:porta
	toAddr := *to
	if !strings.Contains(toAddr, "]") {
		// IPv6 sem colchetes: separa no ÚLTIMO ':' (host pode ter vários)
		i := strings.LastIndex(toAddr, ":")
		if i < 0 {
			return fmt.Errorf("-to inválido (use ip:porta)")
		}
		toAddr = net.JoinHostPort(toAddr[:i], toAddr[i+1:])
	}
	c, err := protocol.Dial(toAddr)
	if err != nil {
		return err
	}
	defer c.Close()
	// assina com a identidade local — receptores autenticam o "de"
	m := &pb.ChatMessage{De: *me, Para: *to, Texto: *msg, Ts: time.Now().UnixMilli()}
	if id, err := crypto.LoadOrCreate(); err == nil {
		mesh.SignChatMsg(id, m)
	}
	env, err := protocol.NewEnvelope(pb.MessageType_MSG_1TO1, 1, m, protocol.NewMsgID())
	if err != nil {
		return err
	}
	if err := c.Send(env); err != nil {
		return err
	}
	fmt.Println("enviado")
	return nil
}

// cmdRedeemDaemon sobe o bootstrap de resgate.
// -member "wgpub,endpoint,ip_fixo" — seed da malha (repetir com ';').
// Ex.: stahc redeemd -listen :9997 -member "PUB,100.100.51.5:51820,fd00:57ac::1"
func cmdRedeemDaemon(args []string) error {
	fs := flag.NewFlagSet("redeemd", flag.ExitOnError)
	listen := fs.String("listen", ":9997", "endereço TCP do bootstrap")
	members := fs.String("member", "", "membros seed: wgpub,endpoint,ip separados por ';'")
	if err := fs.Parse(args); err != nil {
		return err
	}
	b, _, err := redeem.NewBootstrapKey(parseMembers(*members))
	if err != nil {
		return err
	}
	if err := b.Listen(*listen); err != nil {
		return err
	}
	defer b.Close()
	fmt.Fprintf(os.Stderr, "bootstrap de resgate em %s — %d membros seed\n", *listen, len(b.Members()))
	fmt.Fprintf(os.Stderr, "pubkey DH25519 (pinada nos pacotes): %s\n", b.StaticPubB64())
	return b.Serve()
}

// parseMembers converte "wgpub,endpoint,ip;wgpub2,endpoint2,ip2" em PeerInfo.
func parseMembers(s string) []*pb.PeerInfo {
	var out []*pb.PeerInfo
	for _, m := range strings.Split(s, ";") {
		m = strings.TrimSpace(m)
		if m == "" {
			continue
		}
		p := strings.Split(m, ",")
		if len(p) != 3 {
			continue
		}
		out = append(out, &pb.PeerInfo{
			WgPubkey: strings.TrimSpace(p[0]),
			Endpoint: strings.TrimSpace(p[1]),
			IpFixo:   strings.TrimSpace(p[2]),
		})
	}
	return out
}

// cmdRedeem executa o resgate de um convite.
// Ex.: stahc redeem -to 100.78.128.59:9997 -invite "stahc-invite1...."
func cmdRedeem(args []string) error {
	fs := flag.NewFlagSet("redeem", flag.ExitOnError)
	to := fs.String("to", "", "bootstrap host:port")
	inv := fs.String("invite", "", "convite serializado")
	expectPub := fs.String("expect-pub", "", "pubkey DH25519 esperada do bootstrap (b64)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *to == "" || *inv == "" {
		return fmt.Errorf("informe -to e -invite")
	}

	id, err := crypto.LoadOrCreate()
	if err != nil {
		return err
	}
	fp, err := hwCollect()
	if err != nil {
		return err
	}

	var expect []byte
	if *expectPub != "" {
		raw, err := base64.StdEncoding.DecodeString(*expectPub)
		if err != nil || len(raw) != 32 {
			return fmt.Errorf("-expect-pub inválida")
		}
		expect = raw
	}

	res, err := redeem.Do(*to, *inv, id.PublicKeyB64(), "", "", fp, expect)
	if err != nil {
		return err
	}
	defer res.Close()

	if res.Resp.IpFixo == "" {
		return fmt.Errorf("resgate rejeitado pelo bootstrap")
	}
	fmt.Printf("resgatado!\n")
	fmt.Printf("  IP fixo: %s\n", res.Resp.IpFixo)
	fmt.Printf("  peers: %v\n", res.Resp.PeersIniciais)
	fmt.Printf("  bootstrap pubkey: %x\n", res.PeerPub)
	return nil
}

func hwCollect() (*pb.HwFingerprint, error) {
	return hw.Collect()
}

// cmdJoin resgata o convite e sobe o nó WireGuard com os peers recebidos.
// Aceita convite serializado (-to/-invite) ou convite-pacote
// (-pkg arquivo.stahcpkg -key stahc-key1....).
//
//	Ex.: stahc join -to 100.78.128.59:9997 -invite "stahc-invite1...." \
//	      -name stahc1 -listen 51821
//	  ou: stahc join -pkg maria.stahcpkg -key stahc-key1.XY...
func cmdJoin(args []string) error {
	fs := flag.NewFlagSet("join", flag.ExitOnError)
	to := fs.String("to", "", "bootstrap host:port")
	inv := fs.String("invite", "", "convite serializado")
	pkgPath := fs.String("pkg", "", "convite-pacote .stahcpkg")
	keyStr := fs.String("key", "", "unlock do pacote (stahc-key1....)")
	forceIdentity := fs.Bool("force-identity", false, "com -pkg: sobrescreve identity.key divergente (backup automático)")
	name := fs.String("name", "stahc1", "nome da interface TUN")
	listen := fs.Int("listen", 51821, "porta UDP WG")
	endpoint := fs.String("endpoint", "", "endpoint WG público a reportar (IP:porta)")
	expectPub := fs.String("expect-pub", "", "pubkey DH25519 esperada do bootstrap (b64)")
	meshPort := fs.Int("mesh", 7777, "porta TCP da malha; 0 desativa")
	stateFile := fs.String("state", "", "estado do membro (JSON); se existe, retoma sem resgatar")
	presence := fs.Duration("presence", 15*time.Second, "intervalo do heartbeat PRESENCE; 0 desativa")
	consoleTo := fs.String("console", "", "ip_fixo para chat interativo no stdin (console)")
	uiFlag := fs.Bool("ui", false, "abre UI web local (http://127.0.0.1:porta)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	resuming := false
	if *stateFile != "" {
		if _, err := os.Stat(*stateFile); err == nil {
			resuming = true
		}
	}
	if !resuming {
		if *pkgPath != "" {
			if *keyStr == "" {
				return fmt.Errorf("-pkg requer -key (unlock do pacote)")
			}
		} else if *to == "" || *inv == "" {
			return fmt.Errorf("informe -to e -invite, ou -pkg/-key (ou -state de um membro existente)")
		}
	}
	if runtime.GOOS != "linux" {
		return fmt.Errorf("join só implementado para linux por ora (TUN real)")
	}

	// Abre o convite-pacote, se houver: traz convite, identidade,
	// chaves WG e endpoints do novo membro.
	var pkg *pkgpack.Package
	if *pkgPath != "" {
		raw, err := os.ReadFile(*pkgPath)
		if err != nil {
			return err
		}
		unlock, err := pkgpack.ParseUnlock(*keyStr)
		if err != nil {
			return err
		}
		pkg, err = pkgpack.Open(raw, unlock)
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "pacote aberto — convite %s, %d endpoints\n",
			pkg.Manifest.Convite[:min(24, len(pkg.Manifest.Convite))], len(pkg.Manifest.Endpoints))
	}
	inviteStr := *inv
	if pkg != nil {
		inviteStr = pkg.Manifest.Convite
	}

	// 1. Identidade do membro (do pacote, ou local).
	var id *crypto.Identity
	var err error
	if pkg != nil {
		id, err = crypto.ParseIdentity(pkg.IdentityPEM)
	} else {
		id, err = crypto.LoadOrCreate()
	}
	if err != nil {
		return err
	}
	if pkg != nil {
		// A identidade do pacote é a identidade do membro: sem isso,
		// send/grouprole/history e o resume assinariam com identity.key
		// divergente e os peers rejeitariam (checkIdentity).
		if err := adoptPackageIdentity(id, *forceIdentity); err != nil {
			return err
		}
	}
	fp, err := hwCollect()
	if err != nil {
		return err
	}

	// Se há estado salvo, retoma sem resgatar (mesma chave WG e IP).
	var wgPriv, wgPub, ipFixo string
	var peers []*pb.PeerInfo
	if *stateFile != "" {
		if st, err := loadMemberState(*stateFile); err == nil {
			wgPriv, wgPub, ipFixo, peers = st.WgPriv, st.WgPub, st.IpFixo, st.Peers
			fmt.Fprintf(os.Stderr, "retomando membro %s (estado %s)\n", ipFixo, *stateFile)
		}
	}

	if ipFixo == "" {
		// 2. Resgata o convite (Noise XX). Com pacote, chaves WG e
		// pinning do bootstrap já vêm embarcados.
		if pkg != nil {
			wgPriv, wgPub = pkg.Manifest.WgPriv, pkg.Manifest.WgPub
		} else {
			wgPriv, wgPub, err = wg.GenKey()
			if err != nil {
				return err
			}
		}
		expectB64 := *expectPub
		if expectB64 == "" && pkg != nil {
			expectB64 = pkg.Manifest.BootstrapPub
		}
		var expect []byte
		if expectB64 != "" {
			raw, err := base64.StdEncoding.DecodeString(expectB64)
			if err != nil || len(raw) != 32 {
				return fmt.Errorf("pubkey de bootstrap inválida")
			}
			expect = raw
		}
		toAddrs := []string{*to}
		if *to == "" && pkg != nil {
			toAddrs = pkg.Manifest.Endpoints
		}
		var res *redeem.RedeemResult
		var lastErr error
		for _, addr := range toAddrs {
			if addr == "" {
				continue
			}
			res, lastErr = redeem.Do(addr, inviteStr, id.PublicKeyB64(), wgPub, *endpoint, fp, expect)
			if lastErr == nil {
				break
			}
			fmt.Fprintf(os.Stderr, "resgate em %s falhou: %v\n", addr, lastErr)
		}
		if res == nil {
			if lastErr != nil {
				return lastErr
			}
			return fmt.Errorf("nenhum endpoint de bootstrap disponível")
		}
		defer res.Close()
		if res.Resp.IpFixo == "" {
			return fmt.Errorf("resgate rejeitado pelo bootstrap")
		}
		ipFixo = res.Resp.IpFixo
		peers = res.Resp.Peers
		fmt.Fprintf(os.Stderr, "resgatado — IP %s, %d peers\n", ipFixo, len(peers))
		fmt.Fprintf(os.Stderr, "wg pubkey: %s\n", wgPub)
	}

	// 3. Sobe o nó WG com os peers conhecidos.
	node, err := wg.NewNode(*name, wgPriv, *listen)
	if err != nil {
		return err
	}
	defer node.Close()

	addrCIDR := ipFixo + "/128"
	routes := []string{}
	for _, p := range peers {
		if p.Endpoint == "" || p.WgPubkey == "" || p.IpFixo == "" {
			continue
		}
		cidr := p.IpFixo + "/128"
		if err := node.AddPeer(p.WgPubkey, p.Endpoint, cidr, 25); err != nil {
			return fmt.Errorf("peer %s: %w", p.IpFixo, err)
		}
		routes = append(routes, cidr)
	}
	if err := node.Configure(addrCIDR, routes); err != nil {
		return err
	}

	fmt.Fprintf(os.Stderr, "nó %s no ar — %s (%d peers) — túnel ativo\n",
		*name, addrCIDR, len(routes))

	// Persiste o estado do membro para retomada futura.
	if *stateFile != "" {
		if err := saveMemberState(*stateFile, &memberState{
			WgPriv: wgPriv, WgPub: wgPub, IpFixo: ipFixo, Peers: peers,
		}); err != nil {
			fmt.Fprintf(os.Stderr, "aviso: não salvou estado: %v\n", err)
		}
	}

	if *meshPort <= 0 {
		node.Wait()
		return nil
	}

	// 4. Anuncia nosso PeerInfo aos peers e serve a malha.
	me := &pb.PeerInfo{WgPubkey: wgPub, Endpoint: *endpoint, IpFixo: ipFixo, IdPubkey: id.PublicKeyB64()}
	for _, p := range peers {
		if p.IpFixo == "" {
			continue
		}
		if err := mesh.Announce(me, p.IpFixo, *meshPort); err != nil {
			fmt.Fprintf(os.Stderr, "announce para %s: %v\n", p.IpFixo, err)
		}
	}
	return serveMesh(node, addrCIDR, *meshPort, peers, me, id, *presence, *consoleTo, *uiFlag)
}

// adoptPackageIdentity garante que ~/.config/stahc/identity.key seja a
// identidade vinda do pacote — é ela que o resgate registra e que a malha
// anuncia via IdPubkey. Sem isso, comandos stateless (send, grouprole,
// history) e o resume (join -state, que usa LoadOrCreate) assinariam com
// uma chave divergente e os peers rejeitariam por checkIdentity.
//
// Se já houver identity.key igual, é no-op. Se divergir (ou estiver
// corrompido), falha — a menos que force, caso em que a chave antiga é
// movida para identity.key.bak-<unixts> antes de gravar a do pacote.
func adoptPackageIdentity(id *crypto.Identity, force bool) error {
	path, err := crypto.IdentityPath()
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return err
		}
		if err := id.Save(path); err != nil {
			return fmt.Errorf("não persistiu identidade do pacote: %w", err)
		}
		fmt.Fprintf(os.Stderr, "identidade do pacote gravada em %s\n", path)
		return nil
	}
	old, perr := crypto.ParseIdentity(raw)
	if perr == nil && old.PublicKeyB64() == id.PublicKeyB64() {
		return nil // mesma identidade — nada a fazer
	}
	if !force {
		return fmt.Errorf("identity.key local diverge da identidade do pacote — "+
			"o membro assina com a chave do pacote e os peers rejeitariam mensagens "+
			"assinadas com a chave local. Mova %s para um backup ou rode com "+
			"-force-identity para substituí-la (backup automático)", path)
	}
	bak := fmt.Sprintf("%s.bak-%d", path, time.Now().Unix())
	if err := os.WriteFile(bak, raw, 0o600); err != nil {
		return fmt.Errorf("backup da identidade antiga falhou: %w", err)
	}
	if err := id.Save(path); err != nil {
		return fmt.Errorf("não persistiu identidade do pacote: %w", err)
	}
	fmt.Fprintf(os.Stderr, "identity.key divergente substituída pela do pacote (backup em %s)\n", bak)
	return nil
}

// memberState é o estado persistido de um membro na malha.
type memberState struct {
	WgPriv string         `json:"wg_priv"`
	WgPub  string         `json:"wg_pub"`
	IpFixo string         `json:"ip_fixo"`
	Peers  []*pb.PeerInfo `json:"peers"`
}

func loadMemberState(path string) (*memberState, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	st := &memberState{}
	if err := json.Unmarshal(raw, st); err != nil {
		return nil, err
	}
	if st.WgPriv == "" || st.IpFixo == "" {
		return nil, fmt.Errorf("estado incompleto")
	}
	return st, nil
}

func saveMemberState(path string, st *memberState) error {
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o600)
}

// cmdBackup gera o backup criptografado do membro: identidade Ed25519
// + estado WG (memberState JSON) num .stahcbkp (AES-256-GCM, Argon2id).
// A frase de recuperação é impressa uma única vez — sem ela o arquivo
// é irrecuperável. O usuário sincroniza o arquivo na própria nuvem.
//
//	Ex.: stahc backup -state member-maria.json -out maria.stahcbkp
func cmdBackup(args []string) error {
	fs := flag.NewFlagSet("backup", flag.ExitOnError)
	statePath := fs.String("state", "", "arquivo de estado do membro (JSON)")
	out := fs.String("out", "", "arquivo .stahcbkp de saída")
	phraseStr := fs.String("phrase", "", "frase de recuperação existente (12 palavras); vazio gera nova")
	if err := fs.Parse(args); err != nil {
		return err
	}

	bundle := &backup.Bundle{Created: time.Now().Unix()}

	// Identidade local, se existir.
	if dir, err := crypto.Dir(); err == nil {
		if pem, err := os.ReadFile(filepath.Join(dir, "identity.key")); err == nil {
			bundle.IdentityPEM = string(pem)
		}
	}
	if *statePath != "" {
		raw, err := os.ReadFile(*statePath)
		if err != nil {
			return err
		}
		if !json.Valid(raw) {
			return fmt.Errorf("estado não é JSON válido: %s", *statePath)
		}
		bundle.MemberState = raw
	}
	if bundle.IdentityPEM == "" && bundle.MemberState == nil {
		return fmt.Errorf("nada para fazer backup — informe -state ou tenha identidade local")
	}

	phrase := ""
	if *phraseStr != "" {
		p, err := backup.PhraseFromString(*phraseStr)
		if err != nil {
			return err
		}
		phrase = p
	} else {
		p, err := backup.Phrase()
		if err != nil {
			return err
		}
		phrase = p
	}

	data, err := backup.Seal(bundle, phrase)
	if err != nil {
		return err
	}
	outPath := *out
	if outPath == "" {
		outPath = "stahc-backup-" + time.Now().Format("20060102-150405") + ".stahcbkp"
	}
	if err := os.WriteFile(outPath, data, 0o600); err != nil {
		return err
	}

	fmt.Fprintf(os.Stderr, "backup %s gravado (%d bytes)\n", outPath, len(data))
	if *phraseStr == "" {
		fmt.Fprintln(os.Stderr, "FRASE DE RECUPERAÇÃO (guarde em local seguro — mostrada uma única vez):")
		fmt.Fprintln(os.Stderr, phrase)
	}
	return nil
}

// cmdRestore restaura um backup .stahcbkp: grava o member state no
// caminho indicado e a identidade em ~/.config/stahc/identity.key
// (somente se ainda não existir — uma identidade local diferente
// nunca é sobrescrita silenciosamente).
//
//	Ex.: stahc restore -in maria.stahcbkp -phrase "palavra1 ... palavra12" \
//	      -state member-maria.json
func cmdRestore(args []string) error {
	fs := flag.NewFlagSet("restore", flag.ExitOnError)
	in := fs.String("in", "", "arquivo .stahcbkp")
	phraseStr := fs.String("phrase", "", "frase de recuperação (12 palavras)")
	statePath := fs.String("state", "", "onde gravar o member state restaurado (obrigatório se o backup tiver)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *in == "" || *phraseStr == "" {
		return fmt.Errorf("informe -in e -phrase")
	}
	phrase, err := backup.PhraseFromString(*phraseStr)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(*in)
	if err != nil {
		return err
	}
	b, err := backup.Open(raw, phrase)
	if err != nil {
		return err
	}

	if len(b.MemberState) > 0 {
		if *statePath == "" {
			return fmt.Errorf("backup contém member state — informe -state <path>")
		}
		if err := os.MkdirAll(filepath.Dir(*statePath), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(*statePath, b.MemberState, 0o600); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "member state restaurado em %s\n", *statePath)
	}
	if b.IdentityPEM != "" {
		dir, err := crypto.Dir()
		if err != nil {
			return err
		}
		path := filepath.Join(dir, "identity.key")
		if _, err := os.Stat(path); err == nil {
			fmt.Fprintln(os.Stderr, "aviso: identity.key já existe — não sobrescrito")
		} else if _, err := crypto.ParseIdentity([]byte(b.IdentityPEM)); err != nil {
			return fmt.Errorf("identidade no backup inválida: %w", err)
		} else if err := os.WriteFile(path, []byte(b.IdentityPEM), 0o600); err != nil {
			return err
		} else {
			fmt.Fprintf(os.Stderr, "identidade restaurada em %s\n", path)
		}
	}
	return nil
}

// cmdRoster consulta a malha num peer: envia DIRECTORY_QUERY e imprime
// a tabela de membros com estado de presença.
//
//	Ex.: stahc roster -to fd00:57ac::2 [-me fd00:57ac::103] [-port 7777]
func cmdRoster(args []string) error {
	fs := flag.NewFlagSet("roster", flag.ExitOnError)
	to := fs.String("to", "", "ip_fixo do peer a consultar")
	me := fs.String("me", "", "meu ip_fixo (aparece no log do peer)")
	port := fs.Int("port", 7777, "porta TCP da malha")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *to == "" {
		return fmt.Errorf("informe -to <ip_fixo>")
	}

	c, err := protocol.Dial(mesh.Addr(*to, *port))
	if err != nil {
		return err
	}
	defer c.Close()
	env, err := protocol.NewEnvelope(pb.MessageType_DIRECTORY_QUERY, 1,
		&pb.DirectoryQuery{Solicitante: *me}, "")
	if err != nil {
		return err
	}
	if err := c.Send(env); err != nil {
		return err
	}
	resp, err := c.Recv()
	if err != nil {
		return fmt.Errorf("sem resposta: %w", err)
	}
	if resp.Tipo != pb.MessageType_DIRECTORY_ANSWER {
		return fmt.Errorf("resposta inesperada: tipo %v", resp.Tipo)
	}
	ans := &pb.DirectoryAnswer{}
	if err := protocol.DecodePayload(resp, ans); err != nil {
		return err
	}
	fmt.Printf("%-18s %-6s %-12s %s\n", "ip_fixo", "online", "endpoint", "wg_pubkey")
	for _, e := range ans.Entries {
		ep := ""
		if e.Peer != nil {
			ep = e.Peer.Endpoint
		}
		pub := ""
		if e.Peer != nil {
			pub = e.Peer.WgPubkey
			if len(pub) > 12 {
				pub = pub[:12] + "…"
			}
		}
		fmt.Printf("%-18s %-6v %-12s %s\n", e.Peer.GetIpFixo(), e.Online, ep, pub)
	}
	return nil
}

// consoleLoop é o chat interativo mínimo: stdin em raw mode, cada
// linha vira MSG_1TO1 para consoleTo; atividade de teclas envia
// TYPING com throttle de 3s. Enter envia, Ctrl+C sai.
// Requer TTY — sem TTY retorna sem fazer nada.
func consoleLoop(myIP, to string, port int, srv *mesh.Server) {
	if runtime.GOOS != "linux" {
		return
	}
	fd := int(os.Stdin.Fd())
	old, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return // stdin não é TTY
	}
	newT := *old
	newT.Lflag &^= unix.ECHO | unix.ICANON | unix.ISIG
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, &newT); err != nil {
		return
	}
	defer unix.IoctlSetTermios(fd, unix.TCSETS, old)

	fmt.Fprintf(os.Stderr, "\nconsole ativo — mensagens vão para %s (Enter envia, Ctrl+C sai)\n> ", to)
	var line []rune
	var lastTyping time.Time
	sendTyping := func() {
		if time.Since(lastTyping) < 3*time.Second {
			return
		}
		lastTyping = time.Now()
		go func() {
			c, err := protocol.Dial(mesh.Addr(to, port))
			if err != nil {
				return
			}
			defer c.Close()
			env, err := protocol.NewEnvelope(pb.MessageType_TYPING, 1,
				&pb.Typing{De: myIP, Para: to, Ts: time.Now().UnixMilli()}, "")
			if err == nil {
				c.Send(env)
			}
		}()
	}

	buf := make([]byte, 256)
	for {
		n, err := os.Stdin.Read(buf)
		if err != nil || n == 0 {
			return
		}
		for _, ch := range buf[:n] {
			switch {
			case ch == 3: // Ctrl+C
				fmt.Fprintln(os.Stderr, "\nconsole encerrado")
				return
			case ch == '\r' || ch == '\n':
				if len(line) == 0 {
					continue
				}
				texto := string(line)
				line = line[:0]
				fmt.Fprintf(os.Stderr, "\n> ")
				go func() {
					if strings.HasPrefix(texto, "/g ") {
						rest := strings.TrimPrefix(texto, "/g ")
						grupo, msg, _ := strings.Cut(rest, " ")
						if grupo != "" && msg != "" {
							if err := srv.SendGroupTo(grupo, msg); err != nil {
								fmt.Fprintf(os.Stderr, "console: %v\n", err)
							}
						}
						return
					}
					if err := srv.SendChatTo(to, texto); err != nil {
						fmt.Fprintf(os.Stderr, "console: %v\n", err)
					}
				}()
			case ch == 127 || ch == 8: // backspace
				if len(line) > 0 {
					line = line[:len(line)-1]
					fmt.Fprint(os.Stderr, "\b \b")
				}
			case ch >= 32 && ch < 127:
				line = append(line, rune(ch))
				fmt.Fprintf(os.Stderr, "%c", ch)
				sendTyping()
			}
		}
	}
}

// cmdAsset gerencia assets content-addressed (relatorio §3.8):
//
//	stahc asset -import arquivo        → publica no store local (sha256)
//	stahc asset -list                  → lista hashes locais
//	stahc asset -get <hash> -from <ip> → baixa de um peer da malha
func cmdAsset(args []string) error {
	fs := flag.NewFlagSet("asset", flag.ExitOnError)
	importPath := fs.String("import", "", "arquivo local para publicar no store")
	list := fs.Bool("list", false, "lista assets locais")
	getHash := fs.String("get", "", "hash sha256 do asset a baixar")
	from := fs.String("from", "", "ip_fixo do peer que tem o asset")
	via := fs.String("via", "", "ip_fixo de um peer p/ consultar o diretório (auto-source)")
	me := fs.String("me", "", "meu ip_fixo (opcional, para o log do peer)")
	port := fs.Int("port", 7777, "porta TCP da malha")
	if err := fs.Parse(args); err != nil {
		return err
	}

	switch {
	case *importPath != "":
		hash, size, err := asset.Import(*importPath)
		if err != nil {
			return err
		}
		fmt.Printf("asset publicado: %s (%d bytes)\n", hash, size)
		return nil
	case *list:
		hashes, err := asset.List()
		if err != nil {
			return err
		}
		for _, h := range hashes {
			fmt.Println(h)
		}
		return nil
	case *getHash != "":
		if *from != "" {
			return assetGet(*getHash, *from, *me, *port)
		}
		if *via == "" {
			return fmt.Errorf("informe -from <ip> ou -via <ip> (consulta diretório)")
		}
		return assetGetVia(*getHash, *via, *me, *port)
	default:
		return fmt.Errorf("uso: stahc asset -import <arq> | -list | -get <hash> -from <ip>")
	}
}

// assetGet baixa um asset de um peer via mesh.FetchAsset.
func assetGet(hash, from, me string, port int) error {
	n, err := mesh.FetchAsset(hash, from, me, port)
	if err != nil {
		return err
	}
	fmt.Printf("asset %s baixado (%d bytes)\n", hash[:12], n)
	return nil
}

// assetGetVia consulta o diretório num peer (-via) e baixa o asset
// do primeiro provider online que anunciar tê-lo.
func assetGetVia(hash, via, me string, port int) error {
	c, err := protocol.Dial(mesh.Addr(via, port))
	if err != nil {
		return err
	}
	env, err := protocol.NewEnvelope(pb.MessageType_DIRECTORY_QUERY, 1,
		&pb.DirectoryQuery{Solicitante: me}, "")
	if err != nil {
		c.Close()
		return err
	}
	if err := c.Send(env); err != nil {
		c.Close()
		return err
	}
	resp, err := c.Recv()
	c.Close()
	if err != nil {
		return fmt.Errorf("diretório sem resposta: %w", err)
	}
	if resp.Tipo != pb.MessageType_DIRECTORY_ANSWER {
		return fmt.Errorf("resposta inesperada do diretório")
	}
	ans := &pb.DirectoryAnswer{}
	if err := protocol.DecodePayload(resp, ans); err != nil {
		return err
	}
	var sources, allPeers []string
	for _, e := range ans.Entries {
		if !e.Online || e.Peer == nil || e.Peer.IpFixo == "" {
			continue
		}
		allPeers = append(allPeers, e.Peer.IpFixo)
		for _, h := range e.Assets {
			if h == hash {
				sources = append(sources, e.Peer.IpFixo)
			}
		}
	}
	if len(sources) == 0 {
		// fallback: nenhum provider anunciado — varre todos os peers;
		// quem tiver o asset no store responde (serveAsset é sob demanda)
		sources = allPeers
		if len(sources) == 0 {
			return fmt.Errorf("nenhum peer online no diretório de %s", via)
		}
		fmt.Fprintf(os.Stderr, "nenhum provider anunciado — varrendo %d peers...\n", len(sources))
	}
	// afinidade: contatos locais primeiro (quem você conhece tende a
	// ter conteúdo em comum e link mais estável)
	if cp := contactPath(); cp != "" {
		if cl, err := blocks.Open(cp); err == nil {
			contato := map[string]bool{}
			for _, e := range cl.All() {
				contato[contactIP(e)] = true
			}
			sort.SliceStable(sources, func(i, j int) bool {
				return contato[sources[i]] && !contato[sources[j]]
			})
		}
	}
	var lastErr error
	tried := map[string]bool{}
	for _, src := range sources {
		tried[src] = true
		fmt.Fprintf(os.Stderr, "tentando fonte %s...\n", src)
		if err := assetGet(hash, src, me, port); err == nil {
			return nil
		} else {
			lastErr = err
		}
	}
	// fallback: providers anunciaram mas falharam — tenta os demais
	// peers do diretório (asset pode existir sem offer propagado)
	for _, src := range allPeers {
		if tried[src] {
			continue
		}
		fmt.Fprintf(os.Stderr, "fallback: tentando %s...\n", src)
		if err := assetGet(hash, src, me, port); err == nil {
			return nil
		} else {
			lastErr = err
		}
	}
	return lastErr
}

// cmdRelease builda o binário com a versão informada, importa no
// store de assets e imprime o hash para popular STAHC_UPDATE_HASH.
//
//	stahc release -version 0.2.0 [-notes "..."]
func cmdRelease(args []string) error {
	fs := flag.NewFlagSet("release", flag.ExitOnError)
	versao := fs.String("version", "", "versão semver do release (obrigatório)")
	notas := fs.String("notes", "", "notas do release")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *versao == "" {
		return fmt.Errorf("informe -version x.y.z")
	}
	out := filepath.Join(os.TempDir(), "stahc-"+*versao)
	cmd := exec.Command("go", "build",
		"-ldflags", "-X stahc/internal/version.Version="+*versao,
		"-o", out, "./cmd/stahc")
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("build: %w", err)
	}
	hash, size, err := asset.Import(out)
	if err != nil {
		return err
	}
	fmt.Printf("release %s publicado como asset\n", *versao)
	fmt.Printf("  hash: %s (%d bytes)\n", hash, size)
	fmt.Printf("  binário: %s\n", out)
	fmt.Printf("  para anunciar nos nós:\n")
	fmt.Printf("    STAHC_UPDATE_HASH=%s STAHC_UPDATE_NOTAS=%q stahc join|wg|seed ...\n",
		hash, *notas)
	return nil
}

// cmdReleaseKey gera ~/.config/stahc/release.key (Ed25519) — a chave
// que assina UPDATE_PROPAGATE nos nós que a possuem. A pública vai
// para STAHC_RELEASE_PUB nos demais membros.
//
//	stahc releasekey [-force]
func cmdReleaseKey(args []string) error {
	fs := flag.NewFlagSet("releasekey", flag.ExitOnError)
	force := fs.Bool("force", false, "sobrescreve release.key existente")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p := mustBlockPath()
	if p == "" {
		return fmt.Errorf("home indisponível")
	}
	path := filepath.Join(filepath.Dir(p), "release.key")
	if _, err := os.Stat(path); err == nil && !*force {
		return fmt.Errorf("release.key já existe (use -force para sobrescrever)")
	}
	id, err := crypto.Generate()
	if err != nil {
		return err
	}
	if err := id.Save(path); err != nil {
		return err
	}
	fmt.Printf("release.key criada em %s\n", path)
	fmt.Printf("pubkey (distribuir como STAHC_RELEASE_PUB nos membros):\n  %s\n", id.PublicKeyB64())
	return nil
}

// applyUpdateEnv lê STAHC_UPDATE_HASH/STAHC_UPDATE_NOTAS e
// STAHC_RELEASE_PUB do ambiente e configura o anúncio UPDATE_PROPAGATE.
// Se existir ~/.config/stahc/release.key, os notices são assinados.
func applyUpdateEnv(srv *mesh.Server) {
	if h := os.Getenv("STAHC_UPDATE_HASH"); h != "" {
		srv.SetUpdateInfo(h, os.Getenv("STAHC_UPDATE_NOTAS"))
	}
	if pub := os.Getenv("STAHC_RELEASE_PUB"); pub != "" {
		srv.SetReleasePub(pub)
	}
	if p := mustBlockPath(); p != "" {
		keyPath := filepath.Join(filepath.Dir(p), "release.key")
		if raw, err := os.ReadFile(keyPath); err == nil {
			if id, err := crypto.ParseIdentity(raw); err == nil {
				srv.SetReleaseSigner(id)
			}
		}
	}
}

func groupPath() string {
	if p := mustBlockPath(); p != "" {
		return filepath.Join(filepath.Dir(p), "groups.json")
	}
	return ""
}

func contactPath() string {
	if p := mustBlockPath(); p != "" {
		return filepath.Join(filepath.Dir(p), "contacts.json")
	}
	return ""
}

func aliasPath() string {
	if p := mustBlockPath(); p != "" {
		return filepath.Join(filepath.Dir(p), "alias.json")
	}
	return ""
}

// contactEntry é uma linha de contacts.json: "alias|ip_fixo" ou só "ip_fixo".
func contactEntry(alias, ip string) string {
	if alias == "" {
		return ip
	}
	return alias + "|" + ip
}

// contactIP extrai o ip_fixo de uma entrada de contacts.json.
func contactIP(entry string) string {
	if i := strings.LastIndex(entry, "|"); i >= 0 {
		return entry[i+1:]
	}
	return entry
}

// cmdContact gerencia a lista de contatos local (contacts.json).
//
//	stahc contact -add fd00:57ac::2 [-name Seed] | -del ip|nome | -list
func cmdContact(args []string) error {
	fs := flag.NewFlagSet("contact", flag.ExitOnError)
	add := fs.String("add", "", "ip_fixo para adicionar aos contatos")
	name := fs.String("name", "", "apelido do contato")
	del := fs.String("del", "", "ip_fixo ou apelido para remover dos contatos")
	fs.Bool("list", false, "lista contatos (padrão)")
	fs.Parse(args)
	p := contactPath()
	if p == "" {
		return fmt.Errorf("home indisponível")
	}
	l, err := blocks.Open(p)
	if err != nil {
		return err
	}
	switch {
	case *add != "":
		entry := contactEntry(*name, *add)
		if err := l.Add(entry); err != nil {
			return err
		}
		fmt.Printf("contato adicionado: %s\n", entry)
	case *del != "":
		removed := false
		for _, e := range l.All() {
			if contactIP(e) == *del || e == *del || strings.SplitN(e, "|", 2)[0] == *del {
				_ = l.Remove(e)
				removed = true
			}
		}
		if !removed {
			return fmt.Errorf("contato não encontrado: %s", *del)
		}
		fmt.Printf("contato removido: %s\n", *del)
	default:
		for _, e := range l.All() {
			if i := strings.LastIndex(e, "|"); i >= 0 {
				fmt.Printf("%s\t%s\n", e[:i], e[i+1:])
			} else {
				fmt.Println(e)
			}
		}
	}
	return nil
}

// cmdStatus mostra a saúde local do nó: versão, estado em disco,
// fila pendente e totais — sem precisar de interface com o processo.
//
//	stahc status
func cmdStatus(args []string) error {
	fs := flag.NewFlagSet("status", flag.ExitOnError)
	fs.Parse(args)
	fmt.Printf("versão: %s\n", version.Version)
	p := mustBlockPath()
	if p == "" {
		return fmt.Errorf("home indisponível")
	}
	dir := filepath.Dir(p)
	show := func(name string) {
		fi, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			fmt.Printf("%-14s ausente\n", name)
			return
		}
		fmt.Printf("%-14s %d bytes (mod %s)\n", name, fi.Size(),
			fi.ModTime().Format("2006-01-02 15:04"))
	}
	for _, f := range []string{"blocks.json", "contacts.json", "outbox.json",
		"history.jsonl", "assets"} {
		show(f)
	}
	// tamanho do histórico em linhas (aproximação de uso)
	if raw, err := os.ReadFile(filepath.Join(dir, "history.jsonl")); err == nil {
		n := 0
		for _, b := range raw {
			if b == '\n' {
				n++
			}
		}
		fmt.Printf("%-14s %d mensagens\n", "histórico", n)
	}
	return nil
}

// cmdAlias consulta ou define o apelido de exibição deste membro
// (propagado aos contatos via heartbeat PRESENCE).
//
//	stahc alias                 # mostra o alias atual
//	stahc alias -set pai        # define o alias e propaga aos contatos
func cmdAlias(args []string) error {
	fs := flag.NewFlagSet("alias", flag.ExitOnError)
	set := fs.String("set", "", "define o apelido de exibição")
	fs.Parse(args)

	p := aliasPath()
	if p == "" {
		return fmt.Errorf("home indisponível")
	}

	if *set != "" {
		prof := map[string]string{}
		if raw, err := os.ReadFile(p); err == nil {
			_ = json.Unmarshal(raw, &prof) // preserva psm e campos futuros
		}
		prof["alias"] = *set
		data, _ := json.MarshalIndent(prof, "", "  ")
		if err := os.WriteFile(p, data, 0o600); err != nil {
			return err
		}
		fmt.Printf("alias definido: %s\n", *set)
		return nil
	}

	raw, err := os.ReadFile(p)
	if err != nil {
		fmt.Println("(sem alias definido)")
		return nil
	}
	var data struct {
		Alias string `json:"alias"`
	}
	if json.Unmarshal(raw, &data) != nil || data.Alias == "" {
		fmt.Println("(sem alias definido)")
		return nil
	}
	fmt.Printf("alias: %s\n", data.Alias)
	return nil
}

// cmdGroup gerencia os grupos locais do usuário (groups.json) —
// membership local: define em quais canais o cliente participa.
// Não é ACL criptográfico; o gossip de MSG_GROUP continua aberto.
//
//	stahc group -join geral | -leave geral | -list
func cmdGroup(args []string) error {
	fs := flag.NewFlagSet("group", flag.ExitOnError)
	join := fs.String("join", "", "entra no grupo")
	leave := fs.String("leave", "", "sai do grupo")
	fs.Bool("list", false, "lista grupos (padrão)")
	fs.Parse(args)
	p := mustBlockPath()
	if p == "" {
		return fmt.Errorf("home indisponível")
	}
	path := groupPath()
	l, err := blocks.Open(path)
	if err != nil {
		return err
	}
	switch {
	case *join != "":
		if err := l.Add(*join); err != nil {
			return err
		}
		fmt.Printf("entrou no grupo: %s\n", *join)
	case *leave != "":
		if err := l.Remove(*leave); err != nil {
			return err
		}
		fmt.Printf("saiu do grupo: %s\n", *leave)
	default:
		for _, g := range l.All() {
			fmt.Println(g)
		}
	}
	return nil
}

// cmdGroupRole emite um GROUP_NOTICE assinado (mudança de papel).
// Stateless: lê o roster local (group_acl.json) para preencher admin,
// assina com identity.key e envia a um peer — o gossip propaga.
//
//	stahc grouprole -grupo geral -ip fd00:57ac::2 -papel secretario \
//	    -to "[fd00:57ac::2]:7777" -me fd00:57ac::2
//
// papéis: membro | secretario | admin | "" (remove). Só funciona se a
// identidade local for admin do grupo (ou secretário p/ membro).
func cmdGroupRole(args []string) error {
	fs := flag.NewFlagSet("grouprole", flag.ExitOnError)
	grupo := fs.String("grupo", "", "nome do grupo")
	ip := fs.String("ip", "", "ip_fixo do membro afetado")
	papel := fs.String("papel", "membro", "membro|secretario|admin|'' p/ remover")
	to := fs.String("to", "", "destino host:port de um peer da malha")
	me := fs.String("me", "", "meu ip_fixo")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *grupo == "" || *ip == "" || *to == "" || *me == "" {
		return fmt.Errorf("informe -grupo, -ip, -to e -me")
	}
	// roster local para preencher admin/admin_pub
	p := mustBlockPath()
	if p == "" {
		return fmt.Errorf("home indisponível")
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(p), "group_acl.json"))
	if err != nil {
		return fmt.Errorf("sem roster local do grupo (grupo_acl.json): %w", err)
	}
	var acls map[string]struct {
		AdminIP  string            `json:"admin_ip"`
		AdminPub string            `json:"admin_pub"`
		Membros  map[string]string `json:"membros"`
	}
	if json.Unmarshal(raw, &acls) != nil {
		return fmt.Errorf("group_acl.json inválido")
	}
	acl, ok := acls[*grupo]
	if !ok {
		return fmt.Errorf("grupo %s sem roster local", *grupo)
	}
	if acl.Membros[*me] != "admin" && !(acl.Membros[*me] == "secretario" && *papel == "membro") {
		return fmt.Errorf("%s não é admin/secretário do grupo %s", *me, *grupo)
	}
	n := &pb.GroupNotice{
		Grupo: *grupo, Admin: acl.AdminIP, AdminPub: acl.AdminPub,
		Ip: *ip, Papel: *papel, Ts: time.Now().Unix(), Ttl: 4,
	}
	id, err := crypto.LoadOrCreate()
	if err != nil {
		return err
	}
	mesh.SignGroupNotice(id, n)
	toAddr := *to
	if !strings.Contains(toAddr, "]") {
		if i := strings.LastIndex(toAddr, ":"); i >= 0 {
			toAddr = net.JoinHostPort(toAddr[:i], toAddr[i+1:])
		}
	}
	c, err := protocol.Dial(toAddr)
	if err != nil {
		return err
	}
	defer c.Close()
	env, err := protocol.NewEnvelope(pb.MessageType_GROUP_NOTICE, 1, n, protocol.NewMsgID())
	if err != nil {
		return err
	}
	if err := c.Send(env); err != nil {
		return err
	}
	fmt.Printf("notice enviado: %s %s → %s\n", *grupo, *ip, *papel)
	return nil
}

func mustBlockPath() string {
	p, err := blocks.DefaultPath()
	if err != nil {
		return ""
	}
	return p
}

// cmdBlock gerencia a blocklist local de ip_fixo:
//
//	stahc block -ip fd00:57ac::X     → bloqueia
//	stahc block -ip fd00:57ac::X -off → desbloqueia
//	stahc block -list                → lista bloqueados
func cmdBlock(args []string) error {
	fs := flag.NewFlagSet("block", flag.ExitOnError)
	ip := fs.String("ip", "", "ip_fixo a bloquear/desbloquear")
	off := fs.Bool("off", false, "desbloqueia em vez de bloquear")
	list := fs.Bool("list", false, "lista bloqueados")
	if err := fs.Parse(args); err != nil {
		return err
	}
	bl, err := blocks.Open(mustBlockPath())
	if err != nil {
		return err
	}
	switch {
	case *list:
		for _, x := range bl.All() {
			fmt.Println(x)
		}
		return nil
	case *ip != "":
		if *off {
			return bl.Remove(*ip)
		}
		return bl.Add(*ip)
	default:
		return fmt.Errorf("uso: stahc block -ip <ip_fixo> [-off] | -list")
	}
}

// cmdHistory lista o histórico local de mensagens (history.jsonl).
//
//	stahc history [-with fd00:57ac::X] [-n 50]
func cmdHistory(args []string) error {
	fs := flag.NewFlagSet("history", flag.ExitOnError)
	with := fs.String("with", "", "filtra por ip_fixo da outra ponta")
	n := fs.Int("n", 50, "máximo de mensagens")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p := mustBlockPath()
	if p == "" {
		return fmt.Errorf("home indisponível")
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(p), "history.jsonl"))
	if err != nil {
		return fmt.Errorf("sem histórico: %w", err)
	}
	type msg struct {
		Dir, De, Para, Texto string
		Ts                   int64 `json:"ts"`
	}
	var key [32]byte
	hasKey := false
	if id, err := crypto.LoadOrCreate(); err == nil {
		key, hasKey = id.StoreKey(), true
	}
	var out []msg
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
		var m msg
		if json.Unmarshal([]byte(line), &m) != nil {
			continue
		}
		if *with != "" && m.De != *with && m.Para != *with {
			continue
		}
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Ts < out[j].Ts })
	if len(out) > *n {
		out = out[len(out)-*n:]
	}
	for _, m := range out {
		other := m.De
		if m.Dir == "out" {
			other = m.Para
		}
		fmt.Printf("%s %s %s: %s\n",
			time.UnixMilli(m.Ts).Format("2006-01-02 15:04:05"),
			map[string]string{"in": "<-", "out": "->"}[m.Dir], other, m.Texto)
	}
	return nil
}

// cmdFirewall aplica regras de firewall para o nó (primeiro boot do
// .stahcpkg). Sem -apply apenas diagnostica. Requer root p/ aplicar.
//
//	stahc firewall -wg 51820 -mesh 7777 [-apply]
func cmdFirewall(args []string) error {
	fs := flag.NewFlagSet("firewall", flag.ExitOnError)
	wgPort := fs.Int("wg", 51820, "porta UDP do WireGuard")
	meshPort := fs.Int("mesh", 7777, "porta TCP da malha (dentro do túnel)")
	redeemPort := fs.Int("redeem", 0, "porta TCP do resgate (0 = já sorteada, informe a efetiva)")
	apply := fs.Bool("apply", false, "aplica as regras (sem = só diagnostica)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	ufw, err := exec.LookPath("ufw")
	if err != nil {
		fmt.Println("ufw não instalado — provavelmente iptables/nftables direto ou sem firewall")
		return nil
	}
	out, _ := exec.Command(ufw, "status").Output()
	active := strings.Contains(string(out), "Status: active")
	fmt.Printf("ufw: %s\n", strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0]))
	if !active {
		fmt.Println("ufw inativo — se houver outro firewall, libere manualmente:")
	}
	type rule struct {
		port  int
		proto string
		what  string
	}
	rules := []rule{{*wgPort, "udp", "WireGuard (handshakes)"}}
	if *meshPort > 0 {
		rules = append(rules, rule{*meshPort, "tcp", "malha (chat/presença)"})
	}
	if *redeemPort > 0 {
		rules = append(rules, rule{*redeemPort, "tcp", "resgate de convites"})
	}
	for _, r := range rules {
		line := fmt.Sprintf("%d/%s  (%s)", r.port, r.proto, r.what)
		if !*apply {
			fmt.Printf("  precisaria liberar: %s\n", line)
			continue
		}
		cmd := exec.Command(ufw, "allow", fmt.Sprintf("%d/%s", r.port, r.proto))
		if o, err := cmd.CombinedOutput(); err != nil {
			fmt.Printf("  FALHOU %s: %v %s\n", line, err, strings.TrimSpace(string(o)))
		} else {
			fmt.Printf("  liberado: %s\n", line)
		}
	}
	if *apply {
		fmt.Println("pronto — tráfego P2P liberado; tráfego do túnel (fd00:57ac::/64) não passa pelo ufw")
	}
	return nil
}
