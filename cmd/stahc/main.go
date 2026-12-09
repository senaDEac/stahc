// stahc — chat P2P estilo MSN (Fase 0/1: identidade, convite, envelope).
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"stahc/internal/crypto"
	"stahc/internal/invite"
	"stahc/internal/ui"
)

const usage = `uso: stahc <comando> [flags]

comandos:
  id        mostra identidade Ed25519 e fingerprint de hardware
  invite    gera um convite de uso único
  inspect   valida e exibe um convite serializado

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
