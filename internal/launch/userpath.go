package launch

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const pathMarker = "__NOBRE_PATH__"

// UserPATH descobre o PATH do usuário perguntando ao shell de login dele na
// hora de usar, em vez de confiar no PATH congelado na unidade do systemd
// (que guardaria o venv, o nvm ou o mise de quando o setup rodou).
//
// Só bash e zsh são consultados (-lic lê o perfil e o rc interativo). Uma
// consulta que falha (shell desconhecido, sem marcador, erro, timeout) fica
// guardada por FailTTL e devolve o último PATH bom, ou Fallback se nunca
// houve um. O diretório do nobre sempre entra. Chamadas simultâneas esperam
// uma única consulta, sem prender quem só quer o cache.
type UserPATH struct {
	Shell    string        // $SHELL do usuário
	Fallback string        // PATH do daemon (o da unidade)
	NobreDir string        // diretório do nobre; entra se faltar
	Timeout  time.Duration // limite do shell; 0 = 3 s
	FailTTL  time.Duration // quanto uma falha fica guardada; 0 = 30 s
	// OnChange recebe o PATH novo quando ele muda (o daemon atualiza o
	// próprio PATH, que o git, o terminal e o claude --version usam).
	OnChange func(path string)
	// Logf registra as falhas da consulta (nil = não registra).
	Logf func(format string, args ...any)

	mu       sync.Mutex
	good     string // último PATH bom
	goodAt   time.Time
	failedAt time.Time
	inflight chan struct{}
}

// Get devolve o PATH. maxAge=0 consulta o shell agora (salvo falha recente);
// senão aceita o resultado bom de até maxAge.
func (u *UserPATH) Get(maxAge time.Duration) string {
	for {
		u.mu.Lock()
		switch {
		case maxAge > 0 && u.good != "" && time.Since(u.goodAt) < maxAge:
			p := u.good
			u.mu.Unlock()
			return p
		case !u.failedAt.IsZero() && time.Since(u.failedAt) < u.failTTL():
			p := u.current()
			u.mu.Unlock()
			return p
		case u.inflight != nil:
			ch := u.inflight
			u.mu.Unlock()
			<-ch
			u.mu.Lock()
			p := u.current()
			u.mu.Unlock()
			return p
		}
		ch := make(chan struct{})
		u.inflight = ch
		u.mu.Unlock()

		login, ok, why := u.probe()

		u.mu.Lock()
		var changed string
		if ok {
			p := PathWithDir(mergePATH(login, u.Fallback), u.NobreDir)
			if p != u.good {
				changed = p
			}
			u.good, u.goodAt, u.failedAt = p, time.Now(), time.Time{}
		} else {
			if u.failedAt.IsZero() && u.Logf != nil && why != "" {
				u.Logf("PATH do shell de login (%s): %s; usando o PATH de reserva", u.Shell, why)
			}
			u.failedAt = time.Now()
		}
		p := u.current()
		u.inflight = nil
		u.mu.Unlock()
		close(ch)
		if changed != "" && u.OnChange != nil {
			u.OnChange(changed)
		}
		return p
	}
}

// current: o último PATH bom, ou o de reserva. Chamado com mu preso.
func (u *UserPATH) current() string {
	if u.good != "" {
		return u.good
	}
	return PathWithDir(u.Fallback, u.NobreDir)
}

func (u *UserPATH) failTTL() time.Duration {
	if u.FailTTL > 0 {
		return u.FailTTL
	}
	return 30 * time.Second
}

// mergePATH põe os diretórios de first e depois os de second que ainda não
// apareceram; entradas vazias e relativas saem.
func mergePATH(first, second string) string {
	return mergePATHOn(runtime.GOOS, first, second)
}

func mergePATHOn(goos, first, second string) string {
	sep := ":"
	if goos == "windows" {
		sep = ";"
	}
	seen := map[string]bool{}
	var out []string
	for _, p := range []string{first, second} {
		for _, d := range strings.Split(p, sep) {
			d = strings.TrimSpace(d)
			if !isAbsOn(goos, d) {
				continue
			}
			key := d
			if goos == "windows" {
				key = strings.ToLower(strings.TrimRight(d, `\/`))
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, d)
		}
	}
	return strings.Join(out, sep)
}

func isAbsOn(goos, p string) bool {
	if p == "" {
		return false
	}
	if goos == "windows" {
		if len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') {
			return (p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z')
		}
		return strings.HasPrefix(p, `\\`)
	}
	return strings.HasPrefix(p, "/")
}

func lookPathInWindows(name, path, pathext string) string {
	if name == "" {
		return ""
	}
	exts := parsePathExt(pathext)
	hasExt := filepath.Ext(name) != ""
	for _, d := range strings.Split(path, ";") {
		d = strings.TrimSpace(d)
		if d == "" || (!isAbsOn("windows", d) && !filepath.IsAbs(d)) {
			continue
		}
		if hasExt {
			p := filepath.Join(d, name)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
			continue
		}
		for _, ext := range exts {
			p := filepath.Join(d, name+ext)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
		}
	}
	return ""
}

func parsePathExt(pathext string) []string {
	if strings.TrimSpace(pathext) == "" {
		return []string{".exe", ".cmd", ".bat", ".com"}
	}
	var out []string
	for _, e := range strings.Split(pathext, ";") {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if e[0] != '.' {
			e = "." + e
		}
		out = append(out, strings.ToLower(e))
	}
	if len(out) == 0 {
		return []string{".exe", ".cmd", ".bat", ".com"}
	}
	return out
}

func withoutPATH(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if k, _, ok := strings.Cut(kv, "="); ok && strings.EqualFold(k, "PATH") {
			continue
		}
		out = append(out, kv)
	}
	return out
}
