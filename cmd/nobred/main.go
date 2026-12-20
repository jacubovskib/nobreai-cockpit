// Comando nobred: daemon local do NobreAI Cockpit (API HTTP + stream).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/activity"
	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/adapter/agy"
	"github.com/nobretech/nobreai-cockpit/internal/adapter/claude"
	"github.com/nobretech/nobreai-cockpit/internal/adapter/codex"
	"github.com/nobretech/nobreai-cockpit/internal/adapter/kiro"
	"github.com/nobretech/nobreai-cockpit/internal/agents"
	"github.com/nobretech/nobreai-cockpit/internal/api"
	"github.com/nobretech/nobreai-cockpit/internal/board"
	"github.com/nobretech/nobreai-cockpit/internal/demo"
	"github.com/nobretech/nobreai-cockpit/internal/gitinfo"
	"github.com/nobretech/nobreai-cockpit/internal/integration"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/confluence"
	"github.com/nobretech/nobreai-cockpit/internal/launch"
	cockpitpaths "github.com/nobretech/nobreai-cockpit/internal/paths"
	"github.com/nobretech/nobreai-cockpit/internal/platform"
	"github.com/nobretech/nobreai-cockpit/internal/proc"
	"github.com/nobretech/nobreai-cockpit/internal/pty"
	"github.com/nobretech/nobreai-cockpit/internal/resources"
	"github.com/nobretech/nobreai-cockpit/internal/rtk"
	"github.com/nobretech/nobreai-cockpit/internal/secrets"
	"github.com/nobretech/nobreai-cockpit/internal/store"
	"github.com/nobretech/nobreai-cockpit/internal/teamsync"
)

const defaultAddr = "127.0.0.1:7420"

func main() {
	dbPath := flag.String("db", "", "caminho do banco SQLite (padrão: "+store.DefaultPath()+")")
	seedDemo := flag.Bool("seed-demo", false, "carrega os dados de demonstração (sem --db usa "+store.DefaultDemoPath()+", nunca o banco real)")
	logFile := flag.String("log-file", "", "grava os logs do daemon neste arquivo (padrão: stderr)")
	background := flag.Bool("background", false, "oculta a janela de console no Windows ao rodar em segundo plano")
	flag.Parse()
	if *background {
		hideConsoleWindow()
	}
	if *logFile != "" {
		f, err := openLogFile(*logFile)
		if err != nil {
			log.Fatalf("nobred: abrir log %s: %v", *logFile, err)
		}
		defer f.Close()
		log.SetOutput(f)
	}
	path, err := resolveDBPath(*dbPath, *seedDemo)
	if err != nil {
		log.Fatalf("nobred: %v", err)
	}
	if err := run(path, *seedDemo); err != nil {
		log.Fatalf("nobred: %v", err)
	}
}

const maxLogBytes = 10 << 20 // 10 MiB

func openLogFile(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if st, err := os.Stat(path); err == nil && st.Size() > maxLogBytes {
		flags = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	}
	return os.OpenFile(path, flags, 0o600)
}

// resolveDBPath decide o banco a abrir. Com --seed-demo o banco real nunca é
// usado: sem --db vale o banco de demonstração, e --db igual ao caminho do
// banco real é recusado.
func resolveDBPath(dbFlag string, seedDemo bool) (string, error) {
	if dbFlag == "" {
		if seedDemo {
			return store.DefaultDemoPath(), nil
		}
		return store.DefaultPath(), nil
	}
	if seedDemo && sameFile(dbFlag, store.DefaultPath()) {
		return "", errors.New("--seed-demo não pode usar o banco real; omita --db ou use outro arquivo")
	}
	return dbFlag, nil
}

func sameFile(a, b string) bool {
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	return errA == nil && errB == nil && aa == bb
}

// checkAddr recusa endereço de escuta que não seja loopback: o daemon nunca
// fica exposto na rede.
func checkAddr(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" {
		return fmt.Errorf("NOBRE_ADDR inválido: %q (use host:porta, ex.: %s)", addr, defaultAddr)
	}
	if host == "localhost" {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.To4() != nil && ip.IsLoopback() {
		return nil
	}
	return fmt.Errorf("NOBRE_ADDR precisa ser um endereço local (127.0.0.0/8 ou localhost), recebido %q", addr)
}

func run(dbPath string, seedDemo bool) error {
	addr := os.Getenv("NOBRE_ADDR")
	if addr == "" {
		addr = defaultAddr
	}
	if err := checkAddr(addr); err != nil {
		return err
	}
	st, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer st.Close()
	if seedDemo {
		if err := loadDemo(st); err != nil {
			return err
		}
	}

	// A pasta do conhecimento fica ao lado do banco em uso; os hooks vindos
	// dela (as perguntas ao agente) não viram sessão.
	kdir, err := knowledge.EnsureDir(knowledge.Dir(dbPath))
	if err != nil {
		return fmt.Errorf("pasta do conhecimento: %w", err)
	}

	hub := api.NewHub()
	git := gitinfo.Exec{}
	switchBook := accounts.NewSwitchBook()
	// Estado dos terminais por PID do agente: só o Claude tem hooks que o
	// alimentam (kiro e agy ficam sem estado).
	tracker := activity.New()
	claudeAdapter := claude.New(st, adapter.Deps{Now: time.Now, Git: git, Publish: hub.Publish, IgnoreDir: kdir, AccountSwitch: switchBook, Activity: tracker})
	paths := claude.DefaultPaths()
	// PATH das sessões e da busca do claude: o do shell de login do usuário,
	// consultado na hora (a unidade do systemd só tem o mínimo, de reserva),
	// sempre com o diretório do nobre (a sessão nova chama nobre pela skill).
	// Quando o PATH muda, o próprio daemon passa a usá-lo: o git, o terminal
	// do "Continuar" e o claude --version são procurados por ele.
	userPATH := &launch.UserPATH{Shell: launch.LoginShell(), Fallback: os.Getenv("PATH"), Logf: log.Printf,
		OnChange: func(p string) { os.Setenv("PATH", p) }}
	if paths.NobreBin != "" {
		userPATH.NobreDir = filepath.Dir(paths.NobreBin)
	}
	paths.SearchPATH = func() string { return userPATH.Get(time.Minute) }
	go userPATH.Get(0) // já na partida, sem atrasar o servidor
	claudeAdapter.SetPaths(paths)
	// O Claude vem primeiro: é o agente padrão quando o pedido não escolhe.
	kiroAdapter := kiro.New(st, adapter.Deps{Now: time.Now, Git: git, Publish: hub.Publish, IgnoreDir: kdir, AccountSwitch: switchBook})
	defer kiroAdapter.Wait()
	agyAdapter := agy.New(st, adapter.Deps{Now: time.Now, Git: git, Publish: hub.Publish, IgnoreDir: kdir, AccountSwitch: switchBook})
	agyPaths := agy.DefaultPaths()
	agyPaths.SearchPATH = paths.SearchPATH
	agyAdapter.SetPaths(agyPaths)
	defer agyAdapter.Wait()
	// O Codex usa $CODEX_HOME (ou ~/.codex) do ambiente do daemon, lido aqui
	// na partida; o codex é procurado no PATH das sessões.
	codexAdapter := codex.New(st, adapter.Deps{Now: time.Now, Git: git, Publish: hub.Publish, IgnoreDir: kdir, AccountSwitch: switchBook})
	codexPaths := codex.DefaultPaths()
	codexPaths.SearchPATH = paths.SearchPATH
	codexAdapter.SetPaths(codexPaths)
	defer codexAdapter.Wait()
	registry := agents.New(claudeAdapter, kiroAdapter, agyAdapter, codexAdapter)
	// RTK: comprime a saída dos comandos do Claude Code; o hook mora no mesmo
	// settings.json. Sem demo o Tool existe, mas o monitor não roda.
	home, _ := os.UserHomeDir()
	rtkTool := &rtk.Tool{SettingsPath: paths.SettingsPath, Home: home,
		SearchPATH: func() string { return userPATH.Get(time.Minute) }, Store: st, Now: time.Now}
	// As leituras de transcript em segundo plano terminam antes de st.Close
	// (defers rodam em ordem inversa).
	defer claudeAdapter.Wait()
	// Recursos dos worktrees: processos a cada 5 s (só em memória) e disco
	// medido em segundo plano, com cache de 10 min.
	monitor := resources.Monitor{Sampler: resources.NewSampler(proc.Root, time.Now), Meter: resources.NewDiskMeter(10*time.Minute, time.Now)}
	// Ordem no desligamento: o servidor HTTP para primeiro (Shutdown, no corpo
	// de run), depois os terminais morrem (Close), depois o Wait do adaptador
	// e por fim o banco.
	terms := pty.NewManager(pty.Options{})
	defer terms.Close()
	// Monitor da integração com o Claude Code; o daemon de demonstração não o roda.
	var integ api.IntegrationSource
	var mon *integration.Monitor
	if !seedDemo {
		mon = &integration.Monitor{
			Health: func() []adapter.Check {
				checks := claudeAdapter.Health()
				if checks == nil { // sem settings.json do Claude: nada a vigiar
					return nil
				}
				return append(checks, rtkTool.Check())
			},
			Files:       claudeAdapter.WatchedFiles,
			NobreBin:    claudeAdapter.NobreBinary,
			Store:       st,
			DaemonStart: time.Now(),
			Publish:     hub.Publish,
			Logf:        log.Printf,
		}
		integ = mon
	}
	// A demonstração nunca mexe no settings.json real: sem RTK, as rotas dão 503.
	apiRTK := rtkTool
	if seedDemo {
		apiRTK = nil
	}
	// Sincronização com o servidor do time: o modo demo não sincroniza
	// (Deps.Team nil: as rotas /api/team* respondem 503).
	var syncer *teamsync.Syncer
	var apiTeam api.TeamSync
	if !seedDemo {
		syncer = &teamsync.Syncer{St: st, ConfigPath: teamsync.DefaultConfigPath(), Now: time.Now, Logf: log.Printf,
			OnChange: func(kinds ...string) {
				for _, k := range kinds {
					hub.Publish(k)
				}
			}}
		apiTeam = syncer
	}
	// Agendador da curadoria do Confluence, as perguntas e o Service do
	// Second Brain: o modo demo não varre, não pergunta nem faz login
	// (Deps.Knowledge nil: as rotas que precisam dele respondem 503). Um
	// cliente só para o daemon (SharedSource), trocado no login e no logout e
	// dividido por todos.
	var sweeper *knowledge.Sweeper
	var kservice *knowledge.Service
	if !seedDemo {
		loopbackHTTP := os.Getenv("NOBRE_CONFLUENCE_INSECURE_LOOPBACK") == "1"
		shared := &knowledge.SharedSource{CredsPath: knowledge.DefaultCredsPath(),
			NewSource: func(c knowledge.Creds) knowledge.Source {
				cl := confluence.New(c)
				cl.AllowLoopbackHTTP = loopbackHTTP
				return cl
			}}
		sweeper = &knowledge.Sweeper{St: st, Source: shared.Get, IfCurrent: shared.IfCurrent, Now: time.Now,
			Publish: hub.Publish, Logf: log.Printf}
		// A pergunta roda o agente na pasta do conhecimento (os hooks dela são
		// ignorados), com o PATH das sessões.
		asker := &knowledge.Asker{St: st, Run: knowledge.ExecRunner{}, Dir: kdir,
			Env:       func() []string { return knowledge.AgentEnv(os.Environ(), userPATH.Get(time.Minute)) },
			Bins:      func() (string, string) { return claudeAdapter.Binary(), kiroAdapter.Binary() },
			Source:    shared.Get,
			IfCurrent: shared.IfCurrent,
			Now:       time.Now,
			Publish:   hub.Publish,
			Logf:      log.Printf}
		// A pergunta em andamento para (e o agente morre) antes do st.Close.
		defer asker.Close()
		kservice = &knowledge.Service{St: st, Shared: shared, Sweeper: sweeper, Asker: asker, Now: time.Now, Logf: log.Printf,
			AllowLoopbackHTTP: loopbackHTTP}
	}
	// Área segura das contas de plataforma (GitHub e Trello): chaveiro do
	// sistema, ou arquivo 0600 na pasta secrets da configuração. O modo demo
	// fica sem ela (rotas 503): as chaves platform:<id> são as mesmas do
	// daemon real e o banco de demonstração sobrescreveria os tokens dele.
	var secretStore secrets.Store
	if !seedDemo {
		secretStore = secrets.New(cockpitpaths.ConfigDir("secrets"))
	}
	var refreshPlan func(context.Context) error
	if !seedDemo {
		refreshPlan = func(ctx context.Context) error {
			_, err := agyAdapter.FetchQuota(ctx)
			return err
		}
	}
	var dataDir string
	if !seedDemo {
		dataDir = filepath.Dir(dbPath)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	deps := api.Deps{FlowContext: ctx,
		DataDir:      dataDir,
		Team:         apiTeam,
		Integration:  integ,
		Now:          time.Now,
		ProcRoot:     proc.Root,
		Git:          git,
		Launcher:     launch.Exec{},
		Hub:          hub,
		Activity:     tracker,
		AccountMap:   accounts.DefaultMapPath(),
		Switches:     switchBook,
		RotationTick: time.Minute,
		RefreshPlan:  refreshPlan,
		NobreBinary:  claudeAdapter.NobreBinary,
		InstallAccount: func(dir string) error {
			bin := claudeAdapter.NobreBinary()
			if bin == "" {
				return errors.New("binário nobre não encontrado")
			}
			if _, slErr, err := claude.InstallSettings(filepath.Join(dir, "settings.json"), bin, true, false); err != nil {
				return err
			} else if slErr != nil {
				log.Printf("contas: status line em %s: %v", dir, slErr)
			}
			return claude.InstallSkill(filepath.Join(dir, "skills"))
		},
		Agents:    registry,
		UserPATH:  userPATH,
		Resources: monitor,
		Terminals: terms,
		RTK:       apiRTK,
		Knowledge: kservice,
		Secrets:   secretStore,
		// O cliente não segue redirecionamento (a chave do Trello vai na query).
		PlatformBases: platform.DefaultBases(),
		PlatformHTTP:  api.PlatformHTTPClient(),
	}
	handler := api.New(st, deps)
	srv := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	// Streams SSE abertos impediriam o Shutdown de terminar.
	srv.RegisterOnShutdown(hub.Close)

	// A porta é ocupada antes de qualquer trabalho em segundo plano: um segundo
	// nobred (com o daemon real no ar) falha aqui, sem iniciar o backfill nem
	// disputar os cursores do daemon real.
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	if err := st.RecoverFlows(); err != nil {
		ln.Close()
		return err
	}
	stopWatcher := startStopListener(addr, stop)
	defer stopWatcher()
	// Com a porta nossa, nenhum outro nobred usa este banco: a varredura ou
	// a pergunta que o daemon anterior deixou no meio fecha com erro, antes
	// de qualquer laço (inclusive no modo demo).
	if err := st.FailRunningSweeps(time.Now()); err != nil {
		return err
	}
	if err := st.FailRunningAsks(time.Now()); err != nil {
		return err
	}

	// Reabre terminais da plataforma salvos no desligamento recente (make update / restart).
	restorePath := api.RestoreFilePath(dbPath)
	if !seedDemo {
		restoreDone := make(chan struct{})
		go func() {
			defer close(restoreDone)
			if n := api.RestoreTerminalsSnapshot(st, deps, restorePath, api.DefaultRestoreMaxAge, log.Printf); n > 0 {
				log.Printf("nobred: %d terminal(is) reaberto(s) após reinício", n)
			}
		}()
		defer func() { <-restoreDone }()
	}

	// Histórico: mede o contexto dos transcripts já existentes (para entre
	// sessões quando o ctx termina; o Wait do adaptador espera).
	claudeAdapter.StartBackfill(ctx)

	// Reconciliação a cada 30 s: encerra sessões de processos que morreram (ou
	// cujo PID passou para outro programa). A demonstração usa o PID do próprio
	// nobred nas sessões vivas: lá basta o PID existir.
	live := board.Liveness{ProcRoot: proc.Root}
	if !seedDemo {
		live.Names = registry.ProcessNames()
	}
	recDone := make(chan struct{})
	go func() {
		defer close(recDone)
		board.RunReconciler(ctx, st, live, 30*time.Second, time.Now,
			func() { hub.Publish("cards"); hub.Publish("sessions") }, log.Printf)
	}()
	// Em qualquer retorno (inclusive falha precoce do servidor) o reconciliador
	// para e termina antes de st.Close (defers rodam em ordem inversa).
	defer func() { stop(); <-recDone }()
	// Integração a cada 2 min: nota branches de cards que entraram na base.
	intDone := make(chan struct{})
	go func() {
		defer close(intDone)
		board.RunIntegrations(ctx, st, git, 2*time.Minute, time.Now,
			func() { hub.Publish("cards"); hub.Publish("memories") }, log.Printf)
	}()
	defer func() { stop(); <-intDone }()
	if mon != nil {
		monDone := make(chan struct{})
		go func() {
			defer close(monDone)
			mon.Run(ctx, 30*time.Second, 5*time.Minute)
		}()
		defer func() { stop(); <-monDone }()
	}
	if syncer != nil {
		teamDone := make(chan struct{})
		go func() {
			defer close(teamDone)
			syncer.Run(ctx)
		}()
		defer func() { stop(); <-teamDone }()
	}
	if sweeper != nil {
		sweepDone := make(chan struct{})
		go func() {
			defer close(sweepDone)
			sweeper.Run(ctx)
		}()
		defer func() { stop(); <-sweepDone }()
	}
	if !seedDemo {
		repoSyncDone := make(chan struct{})
		go func() {
			defer close(repoSyncDone)
			knowledge.RunRepoFolderSyncLoop(ctx, st, hub.Publish, 5*time.Minute)
		}()
		defer func() { stop(); <-repoSyncDone }()
	}
	if !seedDemo {
		agyQuotaDone := make(chan struct{})
		go func() {
			defer close(agyQuotaDone)
			agyAdapter.RunQuotaPoller(ctx, 5*time.Minute)
		}()
		defer func() { stop(); <-agyQuotaDone }()
	}
	go monitor.Sampler.Run(ctx, 5*time.Second)
	go monitor.Meter.Run(ctx)

	errc := make(chan error, 1)
	go func() {
		log.Printf("nobred ouvindo em http://%s (banco: %s)", addr, dbPath)
		errc <- srv.Serve(ln)
	}()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Print("nobred encerrando…")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	shutdownErr := srv.Shutdown(shutdownCtx)
	if !seedDemo {
		if err := api.SaveTerminalsSnapshot(st, terms, restorePath, time.Now()); err != nil {
			log.Printf("nobred: salvar terminais para reinício: %v", err)
		}
	}
	if shutdownErr != nil {
		return shutdownErr
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// loadDemo carrega os dados de demonstração; num banco que já tem cards só
// registra o fato (e, se for o banco de demonstração, aponta as sessões vivas
// para este processo, para a reconciliação não as encerrar).
func loadDemo(st *store.Store) error {
	err := demo.Seed(st, time.Now(), os.Getpid())
	if !errors.Is(err, demo.ErrNotEmpty) {
		return err
	}
	set, err := st.GetSettings()
	if err != nil {
		return err
	}
	if !set.Demo {
		log.Print("nobred: o banco já tem cards e não é de demonstração; dados de demonstração não carregados")
		return nil
	}
	log.Print("nobred: banco de demonstração já carregado; mantendo os dados")
	return demo.RefreshLivePID(st, os.Getpid())
}

// *accounts.SwitchBook satisfaz o AccountSwitcher do núcleo dos ganchos.
var _ adapter.AccountSwitcher = (*accounts.SwitchBook)(nil)
