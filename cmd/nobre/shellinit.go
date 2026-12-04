package main

import (
	"errors"
	"io"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
)

// shellInit implementa `nobre shell-init zsh`: imprime o gancho que troca
// CLAUDE_CONFIG_DIR pela pasta do projeto, segundo o contas.map.
func (c *cli) shellInit(args []string) error {
	if len(args) != 1 || args[0] != "zsh" {
		return errors.New("uso: nobre shell-init zsh (só zsh por enquanto)")
	}
	_, err := io.WriteString(c.out, accounts.ZshInit(accounts.DefaultMapPath()))
	return err
}
