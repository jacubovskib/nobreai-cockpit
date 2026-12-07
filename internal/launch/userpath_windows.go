//go:build windows

package launch

import (
	"os"

	"golang.org/x/sys/windows/registry"
)

// probe no Windows lê o Path do usuário (HKCU\Environment) e o da máquina
// (HKLM\SYSTEM\CurrentControlSet\Control\Session Manager\Environment),
// expandindo variáveis (%USERPROFILE%, %LOCALAPPDATA%, etc.).
func (u *UserPATH) probe() (path string, ok bool, why string) {
	userP := readRegPath(registry.CURRENT_USER, `Environment`)
	sysP := readRegPath(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`)
	merged := mergePATH(userP, sysP)
	if merged == "" {
		return "", false, ""
	}
	return merged, true, ""
}

func readRegPath(root registry.Key, subkey string) string {
	k, err := registry.OpenKey(root, subkey, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	val, _, err := k.GetStringValue("Path")
	if err != nil || val == "" {
		return ""
	}
	if expanded, err := registry.ExpandString(val); err == nil {
		return expanded
	}
	return val
}

// LookPathIn acha name nos diretórios absolutos de path (separados por ";"),
// considerando PATHEXT (.EXE, .CMD, .BAT, .COM) no Windows.
func LookPathIn(name, path string) string {
	return lookPathInWindows(name, path, os.Getenv("PATHEXT"))
}

// LoginShell não se aplica no Windows (o PATH vem do Registro).
func LoginShell() string { return "" }
