//go:build !linux || android

package ui

// startShell só existe no Linux desktop (GTK3/WebKit2 via python3).
// Nos demais alvos retorna false e o chamador usa o fallback.
func startShell(string) bool { return false }
