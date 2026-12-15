// Comando nobre-team: servidor do time do NobreAI Cockpit (API HTTP + web).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // o fuso do time funciona sem zoneinfo no sistema

	"github.com/nobretech/nobreai-cockpit/internal/team/api"
	"github.com/nobretech/nobreai-cockpit/internal/team/auth"
	"github.com/nobretech/nobreai-cockpit/internal/team/store"
	"github.com/nobretech/nobreai-cockpit/web"
)

const (
	defaultAddr = "127.0.0.1:7430"
	usage       = "uso: nobre-team serve --public-url URL [--addr host:porta] [--db caminho] [--trusted-proxy IP,CIDR]\n" +
		"     nobre-team invite --public-url URL --email x@y [--role admin|membro] [--db caminho]\n" +
		"     nobre-team reset-password --public-url URL --email x@y [--db caminho]"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Stdout)
	stop()
	if err != nil {
		log.Fatalf("nobre-team: %v", err)
	}
}

// defaultDBPath: $XDG_DATA_HOME/nobre-team/team.db (padrão ~/.local/share).
func defaultDBPath() string {
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = "."
		}
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, "nobre-team", "team.db")
}

// run executa um subcomando; o contexto cancelado desliga o servidor.
func run(ctx context.Context, args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "serve":
		return serve(ctx, args[1:])
	case "invite":
		return invite(args[1:], stdout)
	case "reset-password":
		return resetPassword(args[1:], stdout)
	default:
		return fmt.Errorf("subcomando desconhecido: %q\n%s", args[0], usage)
	}
}

func serve(ctx context.Context, args []string) error {
	fl := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := fl.String("addr", defaultAddr, "endereço de escuta (o HTTPS fica no proxy reverso)")
	dbPath := fl.String("db", defaultDBPath(), "caminho do banco SQLite")
	publicURL := fl.String("public-url", "", "URL pública do servidor, ex.: https://time.exemplo.com")
	trustedProxy := fl.String("trusted-proxy", "", "IPs ou CIDRs (separados por vírgula) dos proxies reversos cujo X-Forwarded-For vale como IP do cliente")
	staleAfter := fl.Duration("stale-after", 10*time.Minute, "tempo sem notícia do dispositivo para o card sincronizado aparecer como parado")
	if err := fl.Parse(args); err != nil {
		return err
	}
	if *staleAfter <= 0 {
		return errors.New("--stale-after precisa ser maior que zero")
	}
	pub, err := cleanPublicURL(*publicURL)
	if err != nil {
		return err
	}
	if err := checkServePublicURL(pub); err != nil {
		return err
	}
	trusted, err := api.ParseTrustedProxies(*trustedProxy)
	if err != nil {
		return err
	}
	if aviso := avisoHTTPExposto(*addr, pub); aviso != "" {
		log.Print(aviso)
	}
	if aviso := avisoSemTrustedProxy(*addr, pub, trusted); aviso != "" {
		log.Print(aviso)
	}
	st, err := openDB(*dbPath)
	if err != nil {
		return err
	}
	defer st.Close()

	// A API não tem stream (SSE/WebSocket), então todos os timeouts valem.
	srv := &http.Server{
		Addr: *addr, Handler: buildHandler(st, pub, *addr, *staleAfter, trusted...),
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second,
	}

	// A porta é ocupada antes de anunciar qualquer coisa.
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	errc := make(chan error, 1)
	go func() {
		log.Printf("nobre-team ouvindo em http://%s (banco: %s)", ln.Addr(), *dbPath)
		errc <- srv.Serve(ln)
	}()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Print("nobre-team encerrando…")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// buildHandler monta a API e a web embutida; o cookie é Secure com URL https.
// Sem admin ativo, gera o token de boot do /setup e o imprime no log (única
// saída dele; addr só serve para montar a URL quando pub é vazia).
func buildHandler(st *store.Store, pub, addr string, staleAfter time.Duration, trusted ...netip.Prefix) http.Handler {
	var static fs.FS
	if sub, err := fs.Sub(web.Dist, "dist"); err == nil {
		static = sub
	}
	a := auth.NewAuth(st, time.Now, strings.HasPrefix(pub, "https://"))
	logSetupToken(a, pub, addr)
	return api.New(st, a, api.Deps{Now: time.Now, PublicURL: pub, Static: static, TrustedProxies: trusted, StaleAfter: staleAfter})
}

// logSetupToken imprime o token de boot do primeiro admin, se o setup está
// aberto. O token só existe na memória e neste log.
func logSetupToken(a *auth.Auth, pub, addr string) {
	tok, err := a.StartSetup()
	if err != nil {
		log.Printf("aviso: não foi possível preparar o setup do primeiro admin: %v", err)
		return
	}
	if tok == "" {
		return
	}
	base := strings.TrimRight(pub, "/")
	if base == "" {
		base = urlDeEscuta(addr)
	}
	log.Printf("Primeiro acesso: abra %s/setup com o token %s (vale 30 min)", base, tok)
}

// urlDeEscuta monta a URL http do endereço de escuta. Host vazio ou o endereço
// zero em qualquer grafia (escuta em todas as interfaces) vira localhost, que é o que se abre no
// navegador; addr sem porta ou inválido cai no texto cru.
func urlDeEscuta(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://" + addr
	}
	if ip, err := netip.ParseAddr(host); host == "" || (err == nil && ip.Unmap().IsUnspecified()) {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// checkServePublicURL recusa --public-url sem https fora do loopback: o cookie
// de sessão sairia sem Secure pela internet. http://localhost (ou 127.0.0.1,
// [::1]) continua valendo para testes locais. Vale para serve, invite e
// reset-password (os links impressos usam a mesma URL).
func checkServePublicURL(pub string) error {
	if strings.HasPrefix(pub, "https://") {
		return nil
	}
	u, err := url.Parse(pub)
	if err != nil || !isLoopbackHost(u.Hostname()) {
		return errors.New("--public-url precisa ser https (ou localhost para testes)")
	}
	return nil
}

// avisoHTTPExposto devolve um aviso quando o serve escuta fora do loopback
// com --public-url http: o login trafega em HTTP aberto e o cookie sai sem
// Secure. Só avisa; quem decide é quem roda.
func avisoHTTPExposto(addr, pub string) string {
	if strings.HasPrefix(pub, "https://") {
		return ""
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	if host != "" && isLoopbackHost(host) {
		return ""
	}
	return fmt.Sprintf("aviso: escutando em %s (fora do loopback) com --public-url sem https: o login passa em HTTP aberto e o cookie sai sem Secure", addr)
}

// avisoSemTrustedProxy devolve um aviso quando a URL pública é https e o serve
// escuta só no loopback (portanto atrás de um proxy reverso na mesma máquina)
// sem --trusted-proxy que cubra o endereço da escuta: o proxy conecta por esse
// endereço, o IP do cliente nos limites vira o do proxy e todos os clientes
// dividem o mesmo balde de login. O exemplo usa o endereço da própria escuta
// (localhost conta como 127.0.0.1, que é onde o Go escuta). Só avisa.
func avisoSemTrustedProxy(addr, pub string, trusted []netip.Prefix) string {
	if !strings.HasPrefix(pub, "https://") {
		return ""
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	if host == "" || !isLoopbackHost(host) {
		return ""
	}
	ip := netip.MustParseAddr("127.0.0.1")
	if !strings.EqualFold(host, "localhost") {
		a, err := netip.ParseAddr(host)
		if err != nil {
			return ""
		}
		ip = a.Unmap().WithZone("")
	}
	for _, p := range trusted {
		if p.Contains(ip) {
			return ""
		}
	}
	falta := "sem --trusted-proxy"
	if len(trusted) > 0 {
		falta = fmt.Sprintf("com --trusted-proxy que não cobre %s", ip)
	}
	return fmt.Sprintf("aviso: escutando em %s (loopback) com --public-url https e %s: atrás de um proxy reverso, "+
		"todos os clientes dividem o limite de login do IP do proxy; informe o endereço por onde ele conecta "+
		"(ex.: --trusted-proxy %s)", addr, falta, ip)
}

// isLoopbackHost diz se o host é local (localhost, 127.0.0.0/8 ou ::1).
func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// invite cria um convite direto no banco e imprime o link. É assim que nasce
// o primeiro admin.
func invite(args []string, stdout io.Writer) error {
	fl := flag.NewFlagSet("invite", flag.ContinueOnError)
	dbPath := fl.String("db", defaultDBPath(), "caminho do banco SQLite")
	publicURL := fl.String("public-url", "", "URL pública do servidor, ex.: https://time.exemplo.com")
	email := fl.String("email", "", "e-mail do convidado")
	role := fl.String("role", "membro", "papel: admin ou membro")
	if err := fl.Parse(args); err != nil {
		return err
	}
	pub, err := cleanPublicURL(*publicURL)
	if err != nil {
		return err
	}
	if err := checkServePublicURL(pub); err != nil {
		return err
	}
	if strings.TrimSpace(*email) == "" {
		return errors.New("informe --email")
	}
	st, err := openDB(*dbPath)
	if err != nil {
		return err
	}
	defer st.Close()
	tok, err := auth.NewAuth(st, time.Now, strings.HasPrefix(pub, "https://")).Invite(*email, *role, 0) // sem autor: created_by NULL
	if err != nil {
		if errors.Is(err, auth.ErrInvalid) {
			return errors.New("convite inválido: confira o e-mail e o papel (admin ou membro); e-mail de membro ativo não pode ser convidado")
		}
		return err
	}
	fmt.Fprintf(stdout, "%s/convite/%s\n", pub, tok)
	return nil
}

// resetPassword cria um link de redefinição de senha (24 h, uso único) para um
// membro ativo e imprime o link. É a recuperação de conta: o admin roda no
// servidor e manda o link para a pessoa.
func resetPassword(args []string, stdout io.Writer) error {
	fl := flag.NewFlagSet("reset-password", flag.ContinueOnError)
	dbPath := fl.String("db", defaultDBPath(), "caminho do banco SQLite")
	publicURL := fl.String("public-url", "", "URL pública do servidor, ex.: https://time.exemplo.com")
	email := fl.String("email", "", "e-mail do membro")
	if err := fl.Parse(args); err != nil {
		return err
	}
	pub, err := cleanPublicURL(*publicURL)
	if err != nil {
		return err
	}
	if err := checkServePublicURL(pub); err != nil {
		return err
	}
	if strings.TrimSpace(*email) == "" {
		return errors.New("informe --email")
	}
	st, err := openDB(*dbPath)
	if err != nil {
		return err
	}
	defer st.Close()
	tok, err := auth.NewAuth(st, time.Now, strings.HasPrefix(pub, "https://")).CreatePasswordReset(*email)
	if err != nil {
		if errors.Is(err, auth.ErrInvalid) {
			return errors.New("não há membro ativo com esse e-mail")
		}
		return err
	}
	fmt.Fprintf(stdout, "%s/redefinir/%s\n", pub, tok)
	return nil
}

func cleanPublicURL(u string) (string, error) {
	u = strings.TrimRight(strings.TrimSpace(u), "/")
	if u == "" {
		return "", errors.New("informe --public-url (ex.: https://time.exemplo.com)")
	}
	if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
		return "", fmt.Errorf("--public-url inválida: %q (use http:// ou https://)", u)
	}
	return u, nil
}

// openDB abre o banco. O diretório fica 0700 e o arquivo 0600, criado antes do
// Open para nascer fechado. Diretório, banco e os -wal/-shm que já existiam
// são apertados para esses modos quando são do processo.
func openDB(path string) (*store.Store, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := tighten(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	f.Close()
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if err := tighten(p, 0o600); err != nil {
			return nil, err
		}
	}
	return store.Open(path)
}

// tighten aplica mode ao arquivo se ele existe, é do processo e está diferente.
func tighten(p string, mode os.FileMode) error {
	fi, err := os.Stat(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if fi.Mode().Perm() == mode || !ownedByMe(fi) {
		return nil
	}
	return os.Chmod(p, mode)
}
