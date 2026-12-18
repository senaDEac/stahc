//go:build unix

package ui

import (
	"fmt"
	"os"
	"syscall"
)

// fileOwnerUID devolve o uid dono do arquivo ("" se indisponível).
func fileOwnerUID(path string) string {
	fi, err := os.Stat(path)
	if err != nil {
		return ""
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	return fmt.Sprint(st.Uid)
}
