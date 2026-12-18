// Package hw coleta o fingerprint de hardware e detecta VMs
// (docs/protocolo.md §3). Os valores brutos nunca saem da máquina —
// só o hash e os nomes dos sinais são transmitidos.
package hw

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"

	pb "stahc/internal/protocol/pb"
)

// plataforma define a versão do esquema de coleta por OS.
const fpVersion = 1

// Collect retorna o HwFingerprint da máquina local.
func Collect() (*pb.HwFingerprint, error) {
	plat := platform()
	sinais := collectSignals(plat)
	if len(sinais) == 0 {
		// Sem sinais confiáveis: fingerprint vazio — bootstrap decide.
		return &pb.HwFingerprint{Plataforma: plat, FpVersion: fpVersion}, nil
	}

	names := make([]string, 0, len(sinais))
	for n := range sinais {
		names = append(names, n)
	}
	sort.Strings(names)

	var canonical strings.Builder
	for _, n := range names {
		canonical.WriteString(n)
		canonical.WriteByte('=')
		canonical.WriteString(sinais[n])
		canonical.WriteByte('\n')
	}
	sum := sha256.Sum256([]byte(canonical.String()))

	return &pb.HwFingerprint{
		Plataforma: plat,
		FpVersion:  fpVersion,
		Hash:       hex.EncodeToString(sum[:]),
		Sinais:     names,
		VmEvidence: vmEvidence(),
	}, nil
}

// platform é definido por arquivo de build (hw_*.go).

// collectSignals e vmEvidence também — ver hw_linux.go etc.
