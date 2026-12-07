//go:build unix

package api

import (
	"fmt"
	"os"
	"os/user"
	"strconv"
	"syscall"
)

func unwritableDirErr(dir string) error {
	dono := ""
	if fi, serr := os.Stat(dir); serr == nil {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			if u, uerr := user.LookupId(strconv.Itoa(int(st.Uid))); uerr == nil {
				dono = " (dono: " + u.Username + ")"
			}
		}
	}
	eu := "$USER"
	if u, uerr := user.Current(); uerr == nil {
		eu = u.Username
	}
	return fmt.Errorf("sem permissão de escrita em %s%s; rode sudo chown -R %s: %s ou deixe a pasta em branco para usar ~/.nobre/contas",
		dir, dono, eu, dir)
}
