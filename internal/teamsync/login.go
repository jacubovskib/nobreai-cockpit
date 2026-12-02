package teamsync

import (
	"context"
	"errors"
	"net/http"
	"os"
	"slices"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

// loginRun é um login por código em andamento; o worker consulta o servidor
// até o membro aprovar ou o código vencer.
type loginRun struct {
	url        string
	deviceCode string
	interval   time.Duration
	nextPoll   time.Time
	state      LoginState
}

// StartLogin abre o pedido no servidor e devolve o código para o membro
// aprovar no navegador. O nome do dispositivo é o hostname. A URL é gravada
// normalizada (ver syncproto.NormalizeServerURL).
func (s *Syncer) StartLogin(ctx context.Context, raw string) (LoginState, error) {
	// De propósito, a conexão usa a mesma URL normalizada da comparação do
	// dono (http://localhost vira 127.0.0.1; só em http, isto é, em testes
	// locais): o que é gravado e comparado é o que de fato foi usado.
	url, err := syncproto.NormalizeServerURL(raw)
	if err != nil {
		return LoginState{}, err
	}
	name, err := os.Hostname()
	if err != nil || name == "" {
		name = "nobred"
	}
	ds, err := (&Client{URL: url, HC: s.HC}).StartDevice(ctx, name)
	if err != nil {
		var he *HTTPError
		if errors.As(err, &he) {
			return LoginState{}, err
		}
		s.logf("time: iniciar o login: %v", err)
		return LoginState{}, errors.New(msgSemRede)
	}
	now := s.now()
	interval := time.Duration(ds.Interval) * time.Second
	if interval <= 0 {
		interval = 3 * time.Second
	}
	run := &loginRun{
		url: url, deviceCode: ds.DeviceCode, interval: interval, nextPoll: now.Add(interval),
		state: LoginState{
			UserCode: ds.UserCode, VerifyURL: ds.VerifyURL, State: "pendente",
			ExpiresAt: now.Add(time.Duration(ds.ExpiresIn) * time.Second),
		},
	}
	s.mu.Lock()
	s.login = run
	s.mu.Unlock()
	return run.state, nil
}

// pollLogin consulta o login pendente quando chega a hora.
func (s *Syncer) pollLogin(ctx context.Context) {
	s.mu.Lock()
	run := s.login
	if run == nil || run.state.State != "pendente" {
		s.mu.Unlock()
		return
	}
	now := s.now()
	if now.After(run.state.ExpiresAt) {
		run.state.State = "vencido"
		s.mu.Unlock()
		s.changed("team")
		return
	}
	if now.Before(run.nextPoll) {
		s.mu.Unlock()
		return
	}
	run.nextPoll = now.Add(run.interval)
	url, code := run.url, run.deviceCode
	s.mu.Unlock()

	tok, pending, err := (&Client{URL: url, HC: s.HC}).PollDevice(ctx, code)
	if pending {
		return
	}
	var he *HTTPError
	switch {
	case errors.As(err, &he) && he.Status == http.StatusGone:
		s.setLogin(run, "vencido")
	case errors.As(err, &he) && he.Final():
		s.setLogin(run, "erro")
	case err != nil:
		// Falha de rede: tenta de novo na próxima hora, até o código vencer.
		s.logf("time: consultar o login: %v", err)
	default:
		cfg := Config{URL: url, Token: tok.Token, DeviceID: tok.DeviceID, Member: tok.Member}
		s.mu.Lock()
		if s.login != run {
			// Logout (ou novo login) aconteceu durante a consulta: descarta.
			s.mu.Unlock()
			return
		}
		// O login novo preserva os logouts pendentes do arquivo. Um login
		// anterior sem logout vira logout pendente: o dispositivo antigo segue
		// ativo no servidor e recusaria os cards para o novo.
		if err := s.editConfigLocked(func(c *Config) {
			cfg.PendingLogouts = c.PendingLogouts
			if c.loggedIn() && c.Token != cfg.Token && !slices.ContainsFunc(cfg.PendingLogouts,
				func(q PendingLogout) bool { return q.Token == c.Token }) {
				cfg.PendingLogouts = append(cfg.PendingLogouts, PendingLogout{URL: c.URL, Token: c.Token})
			}
			*c = cfg
		}); err != nil {
			s.mu.Unlock()
			s.logf("time: gravar team.json: %v", err)
			s.setLogin(run, "erro")
			return
		}
		s.cfgLoaded = false // relê o arquivo novo na próxima consulta
		s.revokedToken, s.lastError = "", ""
		// O login acabou de falar com o servidor: os logouts pendentes dele
		// saem já nesta volta, sem esperar a espera de uma queda longa.
		key := syncproto.ServerKey(url)
		for _, p := range cfg.PendingLogouts {
			if syncproto.ServerKey(p.URL) == key {
				delete(s.logoutTries, p.Token)
			}
		}
		// Ainda travado: nenhuma rota usa o login novo com o estado do antigo.
		// Se falhar, o worker tenta de novo antes do próximo envio.
		changed, err := s.claimLocked(&cfg)
		s.mu.Unlock()
		if err != nil {
			s.logf("time: conferir o dono da sincronização: %v", err)
		}
		if changed {
			s.changed("cards")
		}
		s.setLogin(run, "ok")
	}
}

func (s *Syncer) setLogin(run *loginRun, state string) {
	s.mu.Lock()
	run.state.State = state
	s.mu.Unlock()
	s.changed("team")
}
