// Package version centraliza a versão do binário stahc.
// Override em build: -ldflags "-X stahc/internal/version.Version=x.y.z"
package version

import (
	"strconv"
	"strings"
)

// Version é a versão corrente (semver simples x.y.z).
var Version = "0.1.1"

// Newer reporta se a > b comparando componentes numéricos.
// Componentes não-numéricos e sufixos são ignorados na comparação.
func Newer(a, b string) bool {
	pa, pb := parts(a), parts(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return false
}

func parts(v string) [3]int {
	var out [3]int
	fields := strings.SplitN(strings.TrimPrefix(v, "v"), ".", 4)
	for i := 0; i < 3 && i < len(fields); i++ {
		n, _ := strconv.Atoi(fields[i])
		out[i] = n
	}
	return out
}
