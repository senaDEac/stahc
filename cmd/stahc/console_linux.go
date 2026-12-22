//go:build linux

package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"stahc/internal/mesh"
	"stahc/internal/protocol"
	pb "stahc/internal/protocol/pb"
)

// consoleLoop é o chat interativo mínimo: stdin em raw mode, cada
// linha vira MSG_1TO1 para consoleTo; atividade de teclas envia
// TYPING com throttle de 3s. Enter envia, Ctrl+C sai.
// Requer TTY — sem TTY retorna sem fazer nada.
// Só existe no Linux (termios via ioctl).
func consoleLoop(myIP, to string, port int, srv *mesh.Server) {
	fd := int(os.Stdin.Fd())
	old, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return // stdin não é TTY
	}
	newT := *old
	newT.Lflag &^= unix.ECHO | unix.ICANON | unix.ISIG
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, &newT); err != nil {
		return
	}
	defer unix.IoctlSetTermios(fd, unix.TCSETS, old)

	fmt.Fprintf(os.Stderr, "\nconsole ativo — mensagens vão para %s (Enter envia, Ctrl+C sai)\n> ", to)
	var line []rune
	var lastTyping time.Time
	sendTyping := func() {
		if time.Since(lastTyping) < 3*time.Second {
			return
		}
		lastTyping = time.Now()
		go func() {
			c, err := protocol.Dial(mesh.Addr(to, port))
			if err != nil {
				return
			}
			defer c.Close()
			env, err := protocol.NewEnvelope(pb.MessageType_TYPING, 1,
				&pb.Typing{De: myIP, Para: to, Ts: time.Now().UnixMilli()}, "")
			if err == nil {
				c.Send(env)
			}
		}()
	}

	buf := make([]byte, 256)
	for {
		n, err := os.Stdin.Read(buf)
		if err != nil || n == 0 {
			return
		}
		for _, ch := range buf[:n] {
			switch {
			case ch == 3: // Ctrl+C
				fmt.Fprintln(os.Stderr, "\nconsole encerrado")
				return
			case ch == '\r' || ch == '\n':
				if len(line) == 0 {
					continue
				}
				texto := string(line)
				line = line[:0]
				fmt.Fprintf(os.Stderr, "\n> ")
				go func() {
					if strings.HasPrefix(texto, "/g ") {
						rest := strings.TrimPrefix(texto, "/g ")
						grupo, msg, _ := strings.Cut(rest, " ")
						if grupo != "" && msg != "" {
							if err := srv.SendGroupTo(grupo, msg); err != nil {
								fmt.Fprintf(os.Stderr, "console: %v\n", err)
							}
						}
						return
					}
					if err := srv.SendChatTo(to, texto); err != nil {
						fmt.Fprintf(os.Stderr, "console: %v\n", err)
					}
				}()
			case ch == 127 || ch == 8: // backspace
				if len(line) > 0 {
					line = line[:len(line)-1]
					fmt.Fprint(os.Stderr, "\b \b")
				}
			case ch >= 32 && ch < 127:
				line = append(line, rune(ch))
				fmt.Fprintf(os.Stderr, "%c", ch)
				sendTyping()
			}
		}
	}
}
