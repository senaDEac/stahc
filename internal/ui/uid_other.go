//go:build !unix

package ui

// fileOwnerUID devolve o uid dono do arquivo ("" se indisponível).
// Sem suporte fora de unix — sessionBuses simplesmente achará pouco.
func fileOwnerUID(path string) string { return "" }
