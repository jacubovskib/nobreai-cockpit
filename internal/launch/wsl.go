package launch

import (
	"os"
	"runtime"
	"strings"
)

// IsWSL informa se o processo roda sob WSL2 (Linux dentro do Windows).
func IsWSL() bool {
	return isWSLOn(runtime.GOOS, os.Getenv, readProcVersion)
}

// WSLDistro devolve o nome da distribuição WSL atual (WSL_DISTRO_NAME), ou "".
func WSLDistro() string {
	return strings.TrimSpace(os.Getenv("WSL_DISTRO_NAME"))
}

func isWSLOn(goos string, getenv func(string) string, procVersion func() string) bool {
	if goos != "linux" {
		return false
	}
	if getenv != nil && (getenv("WSL_DISTRO_NAME") != "" || getenv("WSL_INTEROP") != "") {
		return true
	}
	if procVersion != nil && strings.Contains(strings.ToLower(procVersion()), "microsoft") {
		return true
	}
	return false
}

func readProcVersion() string {
	b, err := os.ReadFile("/proc/version")
	if err != nil {
		return ""
	}
	return string(b)
}
