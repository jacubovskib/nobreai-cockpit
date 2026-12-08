//go:build !linux

package secrets

// semSessao: fora do Linux o chaveiro do sistema sempre existe (Keychain no
// macOS, Credential Manager no Windows); outros erros são erros de verdade.
func semSessao(error) bool { return false }
