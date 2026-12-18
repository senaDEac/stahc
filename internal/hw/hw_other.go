//go:build !linux

package hw

// Stubs para outras plataformas — implementar quando houver build
// targets (docs/protocolo.md §3.2 tem a tabela de sinais por OS).

func collectSignals(plat string) map[string]string { return nil }

func vmEvidence() []byte { return nil }
