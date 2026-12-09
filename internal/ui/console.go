// Package ui contém a interface de console mínima (fase 1).
// A UI definitiva estilo MSN está pendente de decisão (Fyne vs Wails).
package ui

import (
	"fmt"

	"stahc/internal/crypto"
	"stahc/internal/hw"
)

// ShowIdentity imprime a identidade local e o fingerprint.
func ShowIdentity() error {
	id, err := crypto.LoadOrCreate()
	if err != nil {
		return err
	}
	fp, err := hw.Collect()
	if err != nil {
		return err
	}

	fmt.Printf("identidade (Ed25519):\n")
	fmt.Printf("  pubkey: %s\n", id.PublicKeyB64())
	fmt.Printf("  data dir: %s\n", mustDir())
	fmt.Printf("fingerprint:\n")
	fmt.Printf("  plataforma: %s  fp_version: %d\n", fp.Plataforma, fp.FpVersion)
	fmt.Printf("  hash: %s\n", fp.Hash)
	fmt.Printf("  sinais: %v\n", fp.Sinais)
	if len(fp.VmEvidence) > 0 {
		fmt.Printf("  VM detectada: %s\n", fp.VmEvidence)
	}
	return nil
}

func mustDir() string {
	d, _ := crypto.Dir()
	return d
}
