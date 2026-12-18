package adapter

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/nobretech/nobreai-cockpit/internal/launch"
)

// ExeName devolve name com ".exe" no Windows (quando ainda não tem extensão
// executável comum), ou name intacto nos demais sistemas.
func ExeName(name string) string {
	return exeNameOn(runtime.GOOS, name)
}

func exeNameOn(goos, name string) string {
	if goos != "windows" || name == "" {
		return name
	}
	ext := strings.ToLower(filepath.Ext(name))
	if ext == ".exe" || ext == ".cmd" || ext == ".bat" || ext == ".com" {
		return name
	}
	return name + ".exe"
}

// IsExecutableFile informa se p existe e é um arquivo executável (no Windows
// basta existir e não ser diretório, pois não há bit 0o111).
func IsExecutableFile(p string) bool {
	st, err := os.Stat(p)
	if err != nil || st.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return st.Mode().Perm()&0o111 != 0
}

// BinaryExists diz se o comando de um hook existe: caminho com separador ou
// absoluto é conferido no disco; nome solto, no PATH.
func BinaryExists(b string) bool {
	b = UnquoteCommandBin(b)
	if !strings.ContainsAny(b, `/\`) && !filepath.IsAbs(b) {
		_, err := exec.LookPath(b)
		return err == nil
	}
	st, err := os.Stat(b)
	return err == nil && !st.IsDir()
}

// QuoteCommandBin protege o caminho do binário para ir dentro de um comando
// de hook/status line:
//   - no Unix (e caminhos sem "\" nem espaços): sem aspas se seguro, ou '...'
//   - no Windows (ou caminhos com "\"): entre aspas duplas "..." se contiver
//     espaços, "\" ou caracteres especiais, compatível com cmd.exe, PowerShell e Git Bash.
func QuoteCommandBin(b string) string {
	return quoteCommandBinOn(runtime.GOOS, b)
}

func quoteCommandBinOn(goos, b string) string {
	if b == "" {
		return ""
	}
	if goos == "windows" || strings.Contains(b, `\`) {
		if strings.Trim(b, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_/.+-:@,%=~") == "" {
			return b
		}
		return `"` + strings.ReplaceAll(b, `"`, `\"`) + `"`
	}
	if strings.Trim(b, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_/.+-:@,%=~") == "" {
		return b
	}
	return "'" + strings.ReplaceAll(b, "'", `'\''`) + "'"
}

// UnquoteCommandBin desfaz QuoteCommandBin (tanto '...' quanto "...").
func UnquoteCommandBin(s string) string {
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], `'\''`, "'")
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return strings.ReplaceAll(s[1:len(s)-1], `\"`, `"`)
	}
	return s
}

// FindCLI acha o CLI name de um agente no PATH (searchPATH nil = o PATH do
// processo) e, por fim, em ~/.local/bin. Devolve o caminho absoluto sem
// resolver symlinks (o nome do processo tem de continuar sendo o do CLI).
// "" = não encontrado.
func FindCLI(name string, searchPATH func() string) string {
	path := os.Getenv("PATH")
	if searchPATH != nil {
		path = searchPATH()
	}
	if lp := launch.LookPathIn(name, path); lp != "" {
		if abs, err := filepath.Abs(lp); err == nil {
			return abs
		}
	}
	home, _ := os.UserHomeDir()
	if home == "" {
		return ""
	}
	lb := filepath.Join(home, ".local", "bin", ExeName(name))
	if IsExecutableFile(lb) {
		return lb
	}
	return ""
}

// FindNobre acha o nobre ao lado do executável atual e, depois, no PATH
// (searchPATH nil = o do processo), com os symlinks resolvidos. "" = não achou.
func FindNobre(searchPATH func() string) string {
	if exe, err := os.Executable(); err == nil {
		if real, err := filepath.EvalSymlinks(exe); err == nil {
			exe = real
		}
		sib := filepath.Join(filepath.Dir(exe), ExeName("nobre"))
		if st, err := os.Stat(sib); err == nil && !st.IsDir() {
			return resolveLinks(sib)
		}
	}
	path := os.Getenv("PATH")
	if searchPATH != nil {
		path = searchPATH()
	}
	if lp := launch.LookPathIn("nobre", path); lp != "" {
		if abs, err := filepath.Abs(lp); err == nil {
			return resolveLinks(abs)
		}
	}
	return ""
}

func resolveLinks(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// IsNobreBinary diz se prefix (com ou sem aspas/caminho) refere-se ao binário
// nobre ou nobre.exe.
func IsNobreBinary(prefix string) bool {
	p := strings.TrimRight(UnquoteCommandBin(strings.TrimSpace(prefix)), `/\`)
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		p = p[i+1:]
	}
	return strings.EqualFold(p, "nobre") || strings.EqualFold(p, "nobre.exe")
}
