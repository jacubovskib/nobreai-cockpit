package teamsync

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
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

	mu           sync.Mutex
	cfg          *Config     // cache de team.json
	cfgInfo      os.FileInfo // do arquivo lido (nil = não existe)
	cfgLoaded    bool
	revokedToken string // token que o servidor recusou com 401
	owner        owner  // dono já conferido do estado local (ClaimTeamSync)
	lastContact  time.Time
	lastError    string
	login        *loginRun

	kickOnce sync.Once
	kickCh   chan struct{}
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
	return &v
}

// usable devolve a configuração quando o dispositivo não foi revogado.
func (s *Syncer) usable() *Config {
	c := s.config()
	if c == nil {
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
	o := owner{strings.TrimRight(cfg.URL, "/"), cfg.DeviceID}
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

// tick é uma volta do worker.
func (s *Syncer) tick(ctx context.Context) {
	s.pollLogin(ctx)
	cfg := s.usable()
	if cfg == nil || !s.ensureOwner(cfg) {
		return
	}
	cl := s.client(cfg)
	if !s.sendPendingUnlinks(ctx, cl, cfg) || !s.pushOutbox(ctx, cl, cfg) {
		return
	}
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

// sendPendingUnlinks reenvia os avisos de desligamento que não chegaram ao
// servidor. Confirmado (2xx) ou recusado de vez (4xx), sai da lista. Devolve
// false quando a volta deve parar (rede fora, 401, 5xx).
func (s *Syncer) sendPendingUnlinks(ctx context.Context, cl *Client, cfg *Config) bool {
	ids, err := s.St.PendingUnlinks()
	if err != nil {
		s.logf("time: ler os desligamentos pendentes: %v", err)
		return false
	}
	for _, id := range ids {
		err := cl.Unlink(ctx, id)
		var he *HTTPError
		if err != nil && !(errors.As(err, &he) && he.Final()) {
			s.fail(cfg, err)
			return false
		}
		if err != nil {
			s.logf("time: aviso de desligamento do projeto %d recusado: %s", id, errText(err))
		} else {
			s.ok()
		}
		if err := s.St.RemovePendingUnlink(id); err != nil {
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
	if cfg != nil {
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

// Logout avisa o servidor (falha de rede não impede) e apaga o team.json.
func (s *Syncer) Logout(ctx context.Context) error {
	if cfg := s.config(); cfg != nil {
		lctx, cancel := context.WithTimeout(ctx, logoutTimeout)
		if err := s.client(cfg).Logout(lctx); err != nil {
			s.logf("time: avisar o logout: %s", errText(err))
		}
		cancel()
	}
	if err := RemoveConfig(s.ConfigPath); err != nil {
		return err
	}
	s.mu.Lock()
	s.cfg, s.cfgInfo, s.cfgLoaded = nil, nil, false
	s.revokedToken, s.lastError, s.lastContact, s.login = "", "", time.Time{}, nil
	s.mu.Unlock()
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
	var he *HTTPError
	if err == nil || (errors.As(err, &he) && (he.Final() || he.Status == http.StatusUnauthorized)) {
		return err
	}
	if e := s.St.AddPendingUnlink(teamProjectID); e != nil {
		s.logf("time: guardar o desligamento pendente: %v", e)
		return err
	}
	s.Kick()
	return err
}
