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
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/team/api"
	"github.com/nobretech/nobreai-cockpit/internal/team/auth"
	"github.com/nobretech/nobreai-cockpit/internal/team/store"
	"github.com/nobretech/nobreai-cockpit/web"
)

const (
	defaultAddr = "127.0.0.1:7430"
	usage       = "uso: nobre-team serve --public-url URL [--addr host:porta] [--db caminho]\n" +
		"     nobre-team invite --public-url URL --email x@y [--role admin|membro] [--db caminho]"
	// E-mail do membro interno que consta como autor dos convites criados pela
	// linha de comando quando o time ainda não tem ninguém. Ele nasce removido:
	// não entra na lista, não loga e não aparece na web.
	sistemaEmail = "sistema@nobre-team.invalid"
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
	default:
		return fmt.Errorf("subcomando desconhecido: %q\n%s", args[0], usage)
	}
}

func serve(ctx context.Context, args []string) error {
	fl := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := fl.String("addr", defaultAddr, "endereço de escuta (o HTTPS fica no proxy reverso)")
	dbPath := fl.String("db", defaultDBPath(), "caminho do banco SQLite")
	publicURL := fl.String("public-url", "", "URL pública do servidor, ex.: https://time.exemplo.com")
	if err := fl.Parse(args); err != nil {
		return err
	}
	pub, err := cleanPublicURL(*publicURL)
	if err != nil {
		return err
	}
	st, err := openDB(*dbPath)
	if err != nil {
		return err
	}
	defer st.Close()

	var static fs.FS
	if sub, err := fs.Sub(web.Dist, "dist"); err == nil {
		static = sub
	}
	a := auth.NewAuth(st, time.Now, strings.HasPrefix(pub, "https://"))
	handler := api.New(st, a, api.Deps{Now: time.Now, PublicURL: pub, Static: static})
	srv := &http.Server{Addr: *addr, Handler: handler, ReadHeaderTimeout: 10 * time.Second}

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
	if strings.TrimSpace(*email) == "" {
		return errors.New("informe --email")
	}
	st, err := openDB(*dbPath)
	if err != nil {
		return err
	}
	defer st.Close()
	by, err := inviterID(st)
	if err != nil {
		return err
	}
	tok, err := auth.NewAuth(st, time.Now, strings.HasPrefix(pub, "https://")).Invite(*email, *role, by)
	if err != nil {
		if errors.Is(err, auth.ErrInvalid) {
			return errors.New("convite inválido: confira o e-mail e o papel (admin ou membro); e-mail de quem já é membro não pode ser convidado")
		}
		return err
	}
	fmt.Fprintf(stdout, "%s/convite/%s\n", pub, tok)
	return nil
}

// inviterID escolhe quem consta como autor do convite: o primeiro admin ativo
// ou, num banco sem membros, o membro interno de sistema (já removido).
func inviterID(st *store.Store) (int64, error) {
	ms, err := st.ListMembers()
	if err != nil {
		return 0, err
	}
	for _, m := range ms {
		if m.Role == "admin" {
			return m.ID, nil
		}
	}
	if m, err := st.MemberByEmail(sistemaEmail); err == nil {
		return m.ID, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return 0, err
	}
	now := time.Now()
	// Hash que nunca confere com senha alguma.
	m, err := st.CreateMember(sistemaEmail, "Sistema", "membro", "!", now)
	if err != nil {
		return 0, err
	}
	return m.ID, st.RemoveMember(m.ID, now)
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

// openDB abre o banco, criando o diretório se preciso.
func openDB(path string) (*store.Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	return store.Open(path)
}
