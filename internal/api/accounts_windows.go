//go:build windows

package api

import "fmt"

func unwritableDirErr(dir string) error {
	return fmt.Errorf("sem permissão de escrita em %s; verifique as permissões da pasta ou deixe o campo em branco para usar a pasta padrão de contas", dir)
}
