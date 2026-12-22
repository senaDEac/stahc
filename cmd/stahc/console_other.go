//go:build !linux

package main

import "stahc/internal/mesh"

// consoleLoop só existe no Linux (termios via ioctl) — nos demais
// alvos é no-op.
func consoleLoop(myIP, to string, port int, srv *mesh.Server) {}
