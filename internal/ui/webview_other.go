//go:build !linux || android

package ui

// openWebView só existe no Linux desktop (GTK3/WebKit2 via python).
// Nos demais alvos retorna false e o chamador usa o fallback.
func openWebView(string) bool { return false }
