package teamsync

import (
	"context"
	"errors"
	"net/http"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/store"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

const (
	tickEvery     = 3 * time.Second  // a cada volta o worker envia a fila
	heartbeatGap  = 2 * time.Minute  // sinal de vida mesmo sem mudança
	minGap        = 10 * time.Second // cada card sobe no máximo a cada 10 s
	backoffBase   = 5 * time.Second
	backoffMax    = 10 * time.Minute
	batchSize     = 50
	logoutTimeout = 5 * time.Second

	msgSemLogin = "sem login no servidor do time"
	msgRevogado = "dispositivo revogado; entre de novo com `nobre team login`"
	msgSemRede  = "sem conexão com o servidor do time"
)

// Status é o estado da sincronização para a UI e para o `nobre team status`.
type Status struct {
	Connected   bool       `json:"connected"`
	Revoked     bool       `json:"revoked"`
	URL         string     `json:"url"`
	Member      *Member    `json:"member"`
	LastContact *time.Time `json:"last_contact"`
	LastError   string     `json:"last_error"`
	Pending     int        `json:"pending"`
	Failing     int        `json:"failing"`
	// Rejected: cards que o servidor do time recusou de vez (fora da fila);
	// RejectedReason é o motivo de um deles.
	Rejected       int         `json:"rejected"`
	RejectedReason string      `json:"rejected_reason"`
	Login          *LoginState `json:"login"`
	// PendingLogout: algum logout ainda não chegou ao servidor do time.
	PendingLogout bool `json:"pending_logout"`
}

// LoginState é o login por código em andamento.
type LoginState struct {
	UserCode  string    `json:"user_code"`
	VerifyURL string    `json:"verify_url"`
	State     string    `json:"state"` // pendente | ok | vencido | erro
	ExpiresAt time.Time `json:"expires_at"`
}

// Syncer sobe a fila de cards ligados para o servidor do time. Só o worker
// (Run) e as rotas /api/team* falam com o servidor; hooks e comandos nobre não.
type Syncer struct {
	St         *store.Store
	ConfigPath string
	Now        func() time.Time
	Logf       func(string, ...any)
	OnChange   func(kinds ...string)
	HC         *http.Client
	Summarizer Summarizer
	// decider aplica uma decisão de gate vinda do time e devolve applied, stale
	// ou "" (tentar de novo depois). Sem ele, as decisões não são buscadas.
	decider func(context.Context, syncproto.GateDecision) string

	mu           sync.Mutex
	cfg          *Config     // cache de team.json
	cfgInfo      os.FileInfo // do arquivo lido (nil = não existe)
	cfgLoaded    bool
	revokedToken string // token que o servidor recusou com 401
	owner        owner  // dono já conferido do estado local (ClaimTeamSync)
	lastContact  time.Time
	lastError    string
	login        *loginRun
	// Espera de cada logout pendente, pelo token; só em memória (ao reiniciar,
	// o nobred tenta logo).
	logoutTries map[string]retry

	kickOnce sync.Once
	kickCh   chan struct{}
}

// retry é a espera crescente de um reenvio.
type retry struct {
	attempts int
	next     time.Time
}

func (s *Syncer) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Syncer) logf(f string, a ...any) {
	if s.Logf != nil {
		s.Logf(f, a...)
	}
}

func (s *Syncer) changed(kinds ...string) {
	if s.OnChange != nil {
		s.OnChange(kinds...)
	}
}

func (s *Syncer) kicks() chan struct{} {
	s.kickOnce.Do(func() { s.kickCh = make(chan struct{}, 1) })
	return s.kickCh
}

// Kick acorda o worker (uma escrita nova na fila); nunca bloqueia.
func (s *Syncer) Kick() {
	select {
	case s.kicks() <- struct{}{}:
	default:
	}
}

// Run roda o worker até o contexto acabar: a cada 3 s envia a fila e, a cada
// 2 min, manda o sinal de vida.
func (s *Syncer) Run(ctx context.Context) {
	t := time.NewTicker(tickEvery)
	defer t.Stop()
	for {
		s.tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.kicks():
		}
	}
}

// config devolve o team.json, relido só quando o arquivo mudou.
func (s *Syncer) config() *Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	info, err := os.Stat(s.ConfigPath)
	if err != nil {
		s.cfg, s.cfgInfo, s.cfgLoaded = nil, nil, true
		return nil
	}
	same := s.cfgInfo != nil && os.SameFile(s.cfgInfo, info) &&
		s.cfgInfo.ModTime().Equal(info.ModTime()) && s.cfgInfo.Size() == info.Size()
	if s.cfgLoaded && same {
		return copyCfg(s.cfg)
	}
	c, err := LoadConfig(s.ConfigPath)
	if err != nil {
		s.logf("team.json: %v", err)
		c = nil
	}
	s.cfg, s.cfgInfo, s.cfgLoaded = c, info, true
	return copyCfg(c)
}

func copyCfg(c *Config) *Config {
	if c == nil {
		return nil
	}
	v := *c
	v.PendingLogouts = slices.Clone(c.PendingLogouts)
	return &v
}

// editConfigLocked relê o team.json, aplica f e grava; sem login e sem logout
// pendente, apaga o arquivo. Chamar com s.mu travado: toda escrita do arquivo
// passa por aqui, sempre a partir do conteúdo atual.
func (s *Syncer) editConfigLocked(f func(*Config)) error {
	c, err := LoadConfig(s.ConfigPath)
	if err != nil {
		s.logf("team.json: %v", err)
	}
	if c == nil {
		c = &Config{}
	}
	f(c)
	s.cfgLoaded = false // relê o arquivo novo na próxima consulta
	if !c.loggedIn() && len(c.PendingLogouts) == 0 {
		return RemoveConfig(s.ConfigPath)
	}
	return SaveConfig(s.ConfigPath, *c)
}

// usable devolve a configuração quando há login e o dispositivo não foi revogado.
func (s *Syncer) usable() *Config {
	c := s.config()
	if !c.loggedIn() {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.revokedToken != "" && s.revokedToken == c.Token {
		return nil
	}
	return c
}

func (s *Syncer) client(c *Config) *Client { return &Client{URL: c.URL, Token: c.Token, HC: s.HC} }

// owner é o par (servidor, dispositivo) a quem pertence o estado local da sincronização.
type owner struct {
	url      string
	deviceID int64
}

// claimLocked registra o login atual como dono do estado local (ver
// store.ClaimTeamSync). Chamar com s.mu travado; devolve se algo mudou.
func (s *Syncer) claimLocked(cfg *Config) (bool, error) {
	o := owner{syncproto.ServerKey(cfg.URL), cfg.DeviceID}
	if s.owner == o {
		return false, nil
	}
	claim, err := s.St.ClaimTeamSync(o.url, o.deviceID)
	if err != nil {
		return false, err
	}
	s.owner = o
	if claim == store.ClaimDispositivo || claim == store.ClaimServidor {
		s.logf("time: login novo (%s): estado local da sincronização refeito", claim)
		return true, nil
	}
	return false, nil
}

// ensureOwner confere o dono do estado local antes de qualquer envio: um
// team.json de outro dispositivo ou servidor não pode usar o estado do antigo.
func (s *Syncer) ensureOwner(cfg *Config) bool {
	s.mu.Lock()
	changed, err := s.claimLocked(cfg)
	s.mu.Unlock()
	if err != nil {
		s.logf("time: conferir o dono da sincronização: %v", err)
		return false
	}
	if changed {
		s.changed("team", "cards")
	}
	return true
}

// tick é uma volta do worker. Os logouts pendentes vão antes de tudo, mesmo
// sem login atual: confirmar um deles pode liberar cards recusados.
func (s *Syncer) tick(ctx context.Context) {
	s.pollLogin(ctx)
	s.sendPendingLogouts(ctx)
	cfg := s.usable()
	if cfg == nil || !s.ensureOwner(cfg) {
		return
	}
	cl := s.client(cfg)
	if !s.sendPendingUnlinks(ctx, cl, cfg) || !s.pushOutbox(ctx, cl, cfg) {
		return
	}
	s.pullCards(ctx, cl, cfg)
	s.pullTriages(ctx, cl, cfg)
	s.pullDecisions(ctx, cl, cfg)
	s.pullInbox(ctx, cl, cfg)
	s.pushInboxReads(ctx, cl)
	s.mu.Lock()
	due := s.lastContact.IsZero() || s.now().Sub(s.lastContact) >= heartbeatGap
	s.mu.Unlock()
	if due {
		if err := cl.Heartbeat(ctx); err != nil {
			s.fail(cfg, err)
			return
		}
		s.ok()
	}
}

// ok registra um contato bem-sucedido com o servidor.
func (s *Syncer) ok() {
	s.mu.Lock()
	s.lastContact, s.lastError = s.now(), ""
	s.mu.Unlock()
}

// fail guarda o erro para o status e, num 401, marca o dispositivo revogado.
func (s *Syncer) fail(cfg *Config, err error) {
	msg := errText(err)
	var he *HTTPError
	revoked := errors.As(err, &he) && he.Status == http.StatusUnauthorized
	s.mu.Lock()
	if revoked {
		s.revokedToken = cfg.Token
		msg = msgRevogado
	}
	s.lastError = msg
	s.mu.Unlock()
	s.logf("time: %s: %v", msg, err) // a causa real (TLS, DNS, tempo esgotado) vai só para o log
	if revoked {
		s.changed("team")
	}
}

func errText(err error) string {
	var he *HTTPError
	if errors.As(err, &he) {
		if he.Message != "" {
			return he.Message
		}
		return he.Error()
	}
	return msgSemRede
}

// backoff é a espera depois da falha de número attempts: 5 s · 2^(n-1), até 10 min.
func backoff(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	if attempts > 8 {
		return backoffMax
	}
	return min(backoffBase<<(attempts-1), backoffMax)
}

// sendPendingLogouts reenvia os logouts que não chegaram ao servidor, cada um
// com o próprio token e a própria espera. 2xx ou 401 (já revogado) confirmam:
// a entrada sai e os cards recusados voltam para a fila, porque a recusa
// "pertence a outro dispositivo" pode ter deixado de valer. Outro 4xx tira a
// entrada; rede fora, 5xx, 408 e 429 esperam a próxima vez.
func (s *Syncer) sendPendingLogouts(ctx context.Context) {
	cfg := s.config()
	if cfg == nil || len(cfg.PendingLogouts) == 0 {
		return
	}
	now := s.now()
	for _, p := range cfg.PendingLogouts {
		if ctx.Err() != nil {
			return
		}
		s.mu.Lock()
		r := s.logoutTries[p.Token]
		s.mu.Unlock()
		if now.Before(r.next) {
			continue
		}
		lctx, cancel := context.WithTimeout(ctx, logoutTimeout)
		err := (&Client{URL: p.URL, Token: p.Token, HC: s.HC}).Logout(lctx)
		cancel()
		if err != nil && retryable(err) {
			r.attempts++
			r.next = now.Add(backoff(r.attempts))
			s.mu.Lock()
			s.setLogoutTry(p.Token, r)
			s.mu.Unlock()
			s.logf("time: avisar o logout pendente: %v", err) // nunca o token
			continue
		}
		var he *HTTPError
		confirmed := err == nil || (errors.As(err, &he) && he.Status == http.StatusUnauthorized)
		if !confirmed {
			s.logf("time: logout pendente recusado: %s", errText(err))
		}
		s.mu.Lock()
		delete(s.logoutTries, p.Token)
		e := s.editConfigLocked(func(c *Config) {
			c.PendingLogouts = slices.DeleteFunc(c.PendingLogouts, func(q PendingLogout) bool { return q.Token == p.Token })
		})
		s.mu.Unlock()
		if e != nil {
			s.logf("time: tirar o logout pendente: %v", e)
			continue
		}
		s.changed("team")
		if !confirmed {
			continue
		}
		if n, e := s.St.RequeueTeamRejected(); e != nil {
			s.logf("time: devolver os cards recusados à fila: %v", e)
		} else if n > 0 {
			s.logf("time: logout confirmado; %d cards recusados voltam para a fila", n)
			s.changed("cards")
		}
	}
}

// setLogoutTry guarda a espera do logout pendente. Chamar com s.mu travado.
func (s *Syncer) setLogoutTry(token string, r retry) {
	if s.logoutTries == nil {
		s.logoutTries = map[string]retry{}
	}
	s.logoutTries[token] = r
}

// sendPendingUnlinks reenvia os avisos de desligamento que não chegaram ao
// servidor, pulando os que ainda esperam. Confirmado (2xx) ou recusado de vez
// (4xx), sai da lista. Rede fora, 5xx, 408 e 429 aumentam as tentativas e a
// espera, sem travar a fila de cards. Devolve false só quando a volta deve
// parar (401 ou erro local).
func (s *Syncer) sendPendingUnlinks(ctx context.Context, cl *Client, cfg *Config) bool {
	ps, err := s.St.PendingUnlinks()
	if err != nil {
		s.logf("time: ler os desligamentos pendentes: %v", err)
		return false
	}
	now := s.now()
	for _, p := range ps {
		if ctx.Err() != nil {
			return false
		}
		if p.NextTryMs > now.UnixMilli() {
			continue
		}
		err := cl.Unlink(ctx, p.TeamProjectID)
		var he *HTTPError
		switch {
		case err == nil:
			s.ok()
		case errors.As(err, &he) && he.Status == http.StatusUnauthorized:
			s.fail(cfg, err)
			return false
		case retryable(err):
			s.fail(cfg, err)
			attempts := p.Attempts + 1
			if e := s.St.DelayPendingUnlink(p.TeamProjectID, attempts, now.Add(backoff(attempts))); e != nil {
				s.logf("time: gravar a falha do desligamento pendente: %v", e)
			}
			continue
		default:
			s.logf("time: aviso de desligamento do projeto %d recusado: %s", p.TeamProjectID, errText(err))
		}
		if err := s.St.RemovePendingUnlink(p.TeamProjectID); err != nil {
			s.logf("time: tirar o desligamento pendente: %v", err)
			return false
		}
	}
	return true
}

// pushOutbox envia os cards prontos da fila. Devolve false quando a volta deve
// parar (erro que não é do card: rede fora, 401, 5xx, erro local).
func (s *Syncer) pushOutbox(ctx context.Context, cl *Client, cfg *Config) bool {
	now := s.now()
	items, err := s.St.DueOutbox(now, minGap, batchSize)
	if err != nil {
		s.logf("time: ler a fila: %v", err)
		return false
	}
	share := ShareCost(s.St)
	for _, it := range items {
		if ctx.Err() != nil {
			return false
		}
		card, err := s.St.GetCardByID(it.CardID)
		if errors.Is(err, store.ErrNotFound) {
			s.drop(it.CardID, "card não existe mais")
			continue
		}
		if err != nil {
			s.cardFailed(it, now, "não foi possível ler o card", err)
			continue
		}
		link, err := s.St.TeamLinkFor(card.ProjectID)
		if err != nil {
			s.cardFailed(it, now, "não foi possível ler a ligação do projeto", err)
			continue
		}
		if link == nil {
			// Defesa em profundidade: os gatilhos locais já evitam isso.
			s.drop(it.CardID, "projeto não está ligado ao time")
			continue
		}
		snap, state, err := BuildSnapshot(s.St, it.CardID, *link, share)
		if err != nil {
			s.cardFailed(it, now, "não foi possível montar o retrato do card", err)
			continue
		}
		key, err := cl.PushCard(ctx, it.CardID, snap)
		if err == nil {
			state.TeamKey = key
			if err := s.St.MarkPushed(it.CardID, it.Rev, key, state, now); err != nil {
				s.cardFailed(it, now, "não foi possível gravar o envio", err)
				continue
			}
			s.ok()
			s.changed("cards")
			continue
		}
		var he *HTTPError
		if errors.As(err, &he) && he.Final() {
			s.drop(it.CardID, errText(err))
			s.mu.Lock()
			s.lastError = errText(err)
			s.mu.Unlock()
			continue
		}
		s.fail(cfg, err)
		attempts := it.Attempts + 1
		if e := s.St.MarkPushFailed(it.CardID, attempts, now.Add(backoff(attempts)), errText(err)); e != nil {
			s.logf("time: gravar a falha: %v", e)
		}
		return false
	}
	return true
}

// cardFailed registra uma falha local, própria do card, com a espera normal:
// o card sai do início da fila e os outros continuam subindo.
func (s *Syncer) cardFailed(it store.OutboxItem, now time.Time, msg string, err error) {
	s.logf("time: card %d: %s: %v", it.CardID, msg, err)
	attempts := it.Attempts + 1
	if e := s.St.MarkPushFailed(it.CardID, attempts, now.Add(backoff(attempts)), msg); e != nil {
		s.logf("time: gravar a falha: %v", e)
	}
	s.mu.Lock()
	s.lastError = msg
	s.mu.Unlock()
}

// drop tira o card da fila por recusa definitiva.
func (s *Syncer) drop(cardID int64, msg string) {
	if err := s.St.DropFromOutbox(cardID, msg); err != nil {
		s.logf("time: tirar o card %d da fila: %v", cardID, err)
		return
	}
	s.logf("time: card %d fora da fila: %s", cardID, msg)
	s.changed("cards")
}

// Status resume a sincronização.
func (s *Syncer) Status() Status {
	cfg := s.config()
	var st Status
	s.mu.Lock()
	st.PendingLogout = cfg != nil && len(cfg.PendingLogouts) > 0
	if cfg.loggedIn() {
		st.URL = cfg.URL
		m := cfg.Member
		st.Member = &m
		st.Revoked = s.revokedToken != "" && s.revokedToken == cfg.Token
		st.Connected = !st.Revoked
	}
	if !s.lastContact.IsZero() {
		t := s.lastContact
		st.LastContact = &t
	}
	st.LastError = s.lastError
	if s.login != nil {
		l := s.login.state
		st.Login = &l
	}
	s.mu.Unlock()
	var err error
	if st.Pending, st.Failing, err = s.St.OutboxStats(); err != nil {
		s.logf("time: contar a fila: %v", err)
	}
	if st.Rejected, st.RejectedReason, err = s.St.TeamRejected(); err != nil {
		s.logf("time: contar as recusas: %v", err)
	}
	return st
}

// Logout avisa o servidor e tira o login do team.json. Se o aviso não chega
// (rede fora, 5xx, 408, 429), o token fica em pending_logouts e o worker
// reenvia; sem nada pendente, o arquivo é apagado. Sem login ativo, descarta
// os logouts pendentes: é a saída quando o servidor antigo sumiu de vez.
func (s *Syncer) Logout(ctx context.Context) error {
	s.mu.Lock()
	s.login = nil // um login por código em andamento não grava mais nada
	s.mu.Unlock()
	var pend *PendingLogout
	cfg := s.config()
	discard := !cfg.loggedIn()
	if !discard {
		lctx, cancel := context.WithTimeout(ctx, logoutTimeout)
		err := s.client(cfg).Logout(lctx)
		cancel()
		if err != nil {
			s.logf("time: avisar o logout: %v", err) // nunca o token
			if retryable(err) {
				pend = &PendingLogout{URL: cfg.URL, Token: cfg.Token}
			}
		}
	}
	s.mu.Lock()
	err := s.editConfigLocked(func(c *Config) {
		c.URL, c.Token, c.DeviceID, c.Member = "", "", 0, Member{}
		if discard {
			c.PendingLogouts = nil
		}
		if pend != nil && !slices.ContainsFunc(c.PendingLogouts, func(q PendingLogout) bool { return q.Token == pend.Token }) {
			c.PendingLogouts = append(c.PendingLogouts, *pend)
		}
	})
	if err == nil {
		if discard {
			s.logoutTries = nil
		}
		if pend != nil {
			// A tentativa de agora conta como a primeira falha.
			s.setLogoutTry(pend.Token, retry{attempts: 1, next: s.now().Add(backoff(1))})
		}
		s.cfg, s.cfgInfo, s.cfgLoaded = nil, nil, false
		s.revokedToken, s.lastError, s.lastContact = "", "", time.Time{}
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.changed("team")
	return nil
}

// withClient roda f com o cliente do login atual; 401 marca revogado.
func (s *Syncer) withClient(f func(*Client) error) error {
	cfg := s.usable()
	if cfg == nil {
		return errors.New(msgSemLogin)
	}
	err := f(s.client(cfg))
	var he *HTTPError
	if errors.As(err, &he) && he.Status == http.StatusUnauthorized {
		s.fail(cfg, err)
	}
	return err
}

// Projects lista os projetos do servidor do time.
func (s *Syncer) Projects(ctx context.Context) (out []syncproto.TeamProject, err error) {
	err = s.withClient(func(c *Client) (e error) { out, e = c.Projects(ctx); return })
	return out, err
}

// Unlink avisa o servidor que o projeto deixou de sincronizar. Se o aviso
// não chega (rede fora, 5xx), fica pendente e o worker reenvia. Sem login ou
// com o dispositivo revogado não há o que avisar: o servidor já parou os
// cards do dispositivo.
func (s *Syncer) Unlink(ctx context.Context, teamProjectID int64) error {
	if s.usable() == nil {
		return errors.New(msgSemLogin)
	}
	err := s.withClient(func(c *Client) error { return c.Unlink(ctx, teamProjectID) })
	if err == nil || !retryable(err) {
		return err
	}
	if e := s.St.AddPendingUnlink(teamProjectID); e != nil {
		s.logf("time: guardar o desligamento pendente: %v", e)
		return err
	}
	s.Kick()
	return err
}

// SetGateDecider liga quem aplica, na execução local, as decisões tomadas no time.
func (s *Syncer) SetGateDecider(fn func(context.Context, syncproto.GateDecision) string) {
	s.mu.Lock()
	s.decider = fn
	s.mu.Unlock()
}

// pullDecisions busca as decisões de gate e confirma cada uma depois de
// aplicada ou descartada. Sem confirmação, o servidor entrega de novo.
func (s *Syncer) pullDecisions(ctx context.Context, cl *Client, cfg *Config) {
	s.mu.Lock()
	decide := s.decider
	s.mu.Unlock()
	if decide == nil {
		return
	}
	items, err := cl.PullDecisions(ctx)
	if err != nil {
		var he *HTTPError
		if errors.As(err, &he) && he.Status == http.StatusNotFound {
			return // servidor antigo, sem decisões de gate
		}
		s.fail(cfg, err)
		return
	}
	for _, d := range items {
		if ctx.Err() != nil {
			return
		}
		outcome := decide(ctx, d)
		if outcome == "" {
			continue
		}
		if err := cl.AckDecision(ctx, d.ID, outcome); err != nil {
			s.fail(cfg, err)
			return
		}
	}
}
