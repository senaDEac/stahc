// stahc — chat P2P estilo MSN (Fase 0/1: identidade, convite, envelope).
package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"stahc/internal/crypto"
	"stahc/internal/invite"
	"stahc/internal/transport/wg"
	"stahc/internal/ui"
)

const usage = `uso: stahc <comando> [flags]

comandos:
  id        mostra identidade Ed25519 e fingerprint de hardware
  invite    gera um convite de uso único
  inspect   valida e exibe um convite serializado
  wgkey     gera par de chaves WireGuard (Curve25519)
  wg        sobe nó WireGuard (PoC — requer /dev/net/tun)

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
	case "inspect":
		err = cmdInspect(os.Args[2:])
	case "wgkey":
		err = cmdWGKey(os.Args[2:])
	case "wg":
		err = cmdWG(os.Args[2:])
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

	var eps []string
	for _, e := range strings.Split(*endpoints, ",") {
		if e = strings.TrimSpace(e); e != "" {
			eps = append(eps, e)
		}
	}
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
// Ex.: stahc wg -name stahc0 -priv <b64> -listen 51820 -addr fd00:57ac::1/128 \
//       -peer "PUB,100.78.128.59:51820,fd00:57ac::2/128"
func cmdWG(args []string) error {
	fs := flag.NewFlagSet("wg", flag.ExitOnError)
	name := fs.String("name", "stahc0", "nome da interface TUN")
	priv := fs.String("priv", "", "chave privada WG (base64)")
	listen := fs.Int("listen", 51820, "porta UDP de escuta")
	addr := fs.String("addr", "", "endereço IPv6 do túnel (ex.: fd00:57ac::1/128)")
	peers := fs.String("peer", "", "peers: pub,endpoint,cidr separados por ';' para vários")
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

	node.Wait()
	return nil
}
