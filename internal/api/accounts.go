package api

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/pty"
)

// Contas do Claude pela tela (NAC-101): o cadastro mora na tabela chave →
// valor; o contas.map é gerado dele a cada mudança. Sem cadastro, o mapa é
// do usuário e o Cockpit não toca nele.

func (s *server) accountRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/accounts", s.listAccounts)
	mux.HandleFunc("POST /api/accounts", s.createAccount)
	mux.HandleFunc("DELETE /api/accounts/{name}", s.deleteAccount)
	mux.HandleFunc("POST /api/accounts/{name}/login", s.accountLogin)
	mux.HandleFunc("GET /api/accounts/{name}/copyable", s.accountCopyable)
	mux.HandleFunc("PUT /api/projects/{id}/account", s.setProjectAccount)
	mux.HandleFunc("PUT /api/accounts/{name}/assignments", s.putClaudeAssignments)
	mux.HandleFunc("GET /api/shell-hook", s.getShellHook)
	mux.HandleFunc("POST /api/shell-hook", s.postShellHook)
	mux.HandleFunc("DELETE /api/shell-hook", s.deleteShellHook)
}

// accountsMu serializa ler-alterar-gravar do cadastro e do mapa.
var accountsMu sync.Mutex

func (s *server) home() string {
	if s.deps.Home != "" {
		return s.deps.Home
	}
	h, _ := os.UserHomeDir()
	return h
}

// defaultConfigDir é a pasta da conta padrão (~/.claude).
func (s *server) defaultConfigDir() string { return filepath.Join(s.home(), ".claude") }

func (s *server) loadRegistry() (accounts.Registry, error) {
	var r accounts.Registry
	_, err := s.st.GetKV(accounts.RegistryKey, &r)
	return r, err
}

// accountForEnv é o nome da conta do Claude com que um terminal do agente
// abre com o ambiente env: a conta cadastrada cuja pasta é o CLAUDE_CONFIG_DIR
// (a última ocorrência, como o exec, que fica com o último valor repetido);
// sem a variável ou com a pasta padrão, a conta padrão. Vazio para outros
// agentes, cadastro não gerenciado, erro ao ler o cadastro ou pasta fora dele.
func (s *server) accountForEnv(agent string, env []string) string {
	if agent != "claude" {
		return ""
	}
	reg, err := s.loadRegistry()
	if err != nil || !reg.Managed() {
		return ""
	}
	dir := ""
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, accounts.EnvVar+"="); ok {
			dir = v
		}
	}
	if acc, ok := reg.FindByDir(dir, s.defaultConfigDir()); ok {
		return acc.Name
	}
	return ""
}

// withAccount aplica a conta escolhida por fora do contas.map ao ambiente env:
// conta nomeada define CLAUDE_CONFIG_DIR; a padrão remove qualquer valor
// herdado; nome vazio, cadastro não gerenciado ou conta desconhecida devolvem env.
func withAccount(env []string, reg accounts.Registry, name string) []string {
	if name == "" || !reg.Managed() {
		return env
	}
	if name == reg.DefaultName {
		out := make([]string, 0, len(env))
		for _, kv := range env {
			if !envIs(kv, accounts.EnvVar) {
				out = append(out, kv)
			}
		}
		return out
	}
	if acc, ok := reg.Find(name); ok && acc.ConfigDir != "" {
		out := make([]string, 0, len(env)+1)
		for _, kv := range env {
			if !envIs(kv, accounts.EnvVar) {
				out = append(out, kv)
			}
		}
		return append(out, accounts.EnvVar+"="+acc.ConfigDir)
	}
	return env
}

func (s *server) applyAccountOverride(env []string, name string) []string {
	if name == "" {
		return env
	}
	reg, err := s.loadRegistry()
	if err != nil {
		return env
	}
	return withAccount(env, reg, name)
}

// saveRegistry grava o cadastro, regera o mapa e avisa a tela.
func (s *server) saveRegistry(r accounts.Registry) error {
	if err := s.st.PutKV(accounts.RegistryKey, r); err != nil {
		return err
	}
	s.rewriteAccountMap(r)
	s.publish("accounts")
	return nil
}

// rewriteAccountMap regera o contas.map do cadastro; sem cadastro ou sem
// caminho do mapa não faz nada. Falha só é logada.
func (s *server) rewriteAccountMap(r accounts.Registry) {
	if s.deps.AccountMap == "" || !r.Managed() {
		return
	}
	ps, err := s.st.ListProjects()
	if err != nil {
		log.Printf("contas: listar projetos: %v", err)
		return
	}
	s.writeMap(r, ps)
}

// projectAccountRefs monta as referências dos projetos com as empresas lidas
// agora; com erro ao ler as empresas, nenhum projeto tem conta de empresa.
func (s *server) projectAccountRefs(ps []domain.Project) []accounts.ProjectRef {
	cs, err := s.st.ListCompanies()
	if err != nil {
		cs = nil
	}
	return s.projectAccountRefsWith(ps, cs)
}

// projectAccountRefsWith monta as referências dos projetos a partir das
// empresas dadas (uma única leitura, passada adiante por quem já leu).
func (s *server) projectAccountRefsWith(ps []domain.Project, cs []domain.Company) []accounts.ProjectRef {
	active := s.activeAccountsOf(cs)
	lists := map[int64][]string{}
	for _, c := range cs {
		// Empresa que não permite o Claude não passa a lista adiante.
		if len(c.ClaudeAccounts) > 0 && c.AllowsProvider("claude") {
			lists[c.ID] = c.ClaudeAccounts
		}
	}
	refs := make([]accounts.ProjectRef, 0, len(ps))
	for _, p := range ps {
		ref := accounts.ProjectRef{ID: p.ID, ParentID: p.ParentID, Path: p.Path}
		if p.CompanyID != nil {
			ref.CompanyAccount = active[*p.CompanyID]
			ref.CompanyAccounts = lists[*p.CompanyID]
		}
		refs = append(refs, ref)
	}
	return refs
}

func (s *server) writeMap(r accounts.Registry, ps []domain.Project) {
	refs := s.projectAccountRefs(ps)
	if err := accounts.WriteMap(s.deps.AccountMap, r.Entries(refs)); err != nil {
		log.Printf("contas: gravar %s: %v", s.deps.AccountMap, err)
	}
}

// RefreshAccountMap desliga do cadastro os projetos apagados e regera o mapa
// (início do daemon e mudança de projetos).
func (s *server) RefreshAccountMap() {
	accountsMu.Lock()
	defer accountsMu.Unlock()
	r, err := s.loadRegistry()
	if err != nil || !r.Managed() {
		return
	}
	ps, err := s.st.ListProjects()
	if err != nil {
		log.Printf("contas: listar projetos: %v", err)
		return
	}
	existing := make(map[int64]bool, len(ps))
	for _, p := range ps {
		existing[p.ID] = true
	}
	if r.Prune(existing) {
		if err := s.st.PutKV(accounts.RegistryKey, r); err != nil {
			log.Printf("contas: gravar cadastro: %v", err)
		}
		s.hub.Publish("accounts")
	}
	if s.deps.AccountMap != "" {
		s.writeMap(r, ps)
	}
}

// accountStatus é o que a tela mostra do login, tirado do
// `claude auth status --json` (nenhum outro campo sai do daemon).
type accountStatus struct {
	LoggedIn         bool   `json:"logged_in"`
	Email            string `json:"email"`
	OrgName          string `json:"org_name"`
	SubscriptionType string `json:"subscription_type"`
}

type statusEntry struct {
	at time.Time
	st *accountStatus
}

var (
	statusMu    sync.Mutex
	statusCache = map[string]statusEntry{}
)

const statusTTL = 15 * time.Second

// claudeStatus roda `claude auth status --json` com a pasta da conta (vazia =
// padrão); nil quando não dá para saber. fresh ignora o cache.
func (s *server) claudeStatus(configDir string, fresh bool) *accountStatus {
	statusMu.Lock()
	if e, ok := statusCache[configDir]; ok && !fresh && time.Since(e.at) < statusTTL {
		statusMu.Unlock()
		return e.st
	}
	statusMu.Unlock()
	ad, ok := s.deps.Agents.Get("claude")
	if !ok || ad.Binary() == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ad.Binary(), "auth", "status", "--json")
	env := s.terminalEnv(s.sessionPATH(time.Hour))
	env = withoutVar(env, accounts.EnvVar)
	if configDir != "" {
		env = append(env, accounts.EnvVar+"="+configDir)
	}
	cmd.Env = env
	out, _ := cmd.Output() // não logado sai com código != 0 e JSON válido
	var raw struct {
		LoggedIn         bool   `json:"loggedIn"`
		Email            string `json:"email"`
		OrgName          string `json:"orgName"`
		SubscriptionType string `json:"subscriptionType"`
	}
	var st *accountStatus
	if json.Unmarshal(out, &raw) == nil {
		st = &accountStatus{LoggedIn: raw.LoggedIn, Email: raw.Email, OrgName: raw.OrgName, SubscriptionType: raw.SubscriptionType}
	}
	statusMu.Lock()
	statusCache[configDir] = statusEntry{at: time.Now(), st: st}
	statusMu.Unlock()
	return st
}

func withoutVar(env []string, k string) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !envIs(kv, k) {
			out = append(out, kv)
		}
	}
	return out
}

type accountView struct {
	Name      string         `json:"name"`
	ConfigDir string         `json:"config_dir"`
	Default   bool           `json:"default"`
	Projects  int            `json:"projects"`
	Status    *accountStatus `json:"status"`
}

func (s *server) listAccounts(w http.ResponseWriter, r *http.Request) {
	accountsMu.Lock()
	reg, err := s.loadRegistry()
	accountsMu.Unlock()
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, s.accountsResp(reg, r.URL.Query().Get("fresh") == "1"))
}

// accountsResp monta a resposta de GET /api/accounts a partir do cadastro.
func (s *server) accountsResp(reg accounts.Registry, fresh bool) map[string]any {
	count := map[string]int{}
	for _, n := range reg.Projects {
		count[n]++
	}
	var out []accountView
	name := reg.DefaultName
	out = append(out, accountView{Name: name, ConfigDir: s.defaultConfigDir(), Default: true, Projects: count[name], Status: s.claudeStatus("", fresh)})
	for _, a := range reg.Accounts {
		out = append(out, accountView{Name: a.Name, ConfigDir: a.ConfigDir, Projects: count[a.Name], Status: s.claudeStatus(a.ConfigDir, fresh)})
	}
	return map[string]any{"accounts": out, "projects": reg.Projects, "managed": reg.Managed(),
		"active_by_company": s.activeCompanyAccounts()}
}

// expandDir resolve ~ e exige caminho absoluto.
func (s *server) expandDir(p string) (string, bool) {
	p = strings.TrimSpace(p)
	if p == "~" || strings.HasPrefix(p, "~/") {
		p = s.home() + p[1:]
	}
	if !filepath.IsAbs(p) {
		return "", false
	}
	return filepath.Clean(p), true
}

func (s *server) createAccount(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name        string              `json:"name"`
		ConfigDir   string              `json:"config_dir"`
		DefaultName string              `json:"default_name"`
		CopyFrom    string              `json:"copy_from"`
		Selection   *accounts.Selection `json:"selection"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	accountsMu.Lock()
	defer accountsMu.Unlock()
	reg, err := s.loadRegistry()
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	if !reg.Managed() {
		if err := reg.SetDefault(strings.TrimSpace(in.DefaultName)); err != nil {
			writeError(w, http.StatusBadRequest, "nome da conta atual do ~/.claude: "+err.Error())
			return
		}
	}
	in.Name = strings.TrimSpace(in.Name)
	dir := in.ConfigDir
	if strings.TrimSpace(dir) == "" {
		dir = filepath.Join(s.home(), ".nobre", "contas", in.Name)
	}
	dir, ok := s.expandDir(dir)
	if !ok {
		writeError(w, http.StatusBadRequest, "a pasta precisa ser um caminho absoluto (ou começar com ~/)")
		return
	}
	if filepath.Dir(dir) == dir || filepath.Clean(dir) == filepath.Clean(s.home()) {
		writeError(w, http.StatusBadRequest, "escolha uma pasta só para a conta, não a home nem a raiz")
		return
	}
	acc := accounts.Account{Name: strings.TrimSpace(in.Name), ConfigDir: dir, CreatedAt: s.now()}
	if err := reg.Add(acc, s.defaultConfigDir()); err != nil {
		writeError(w, accountErrCode(err), err.Error())
		return
	}
	var src string
	if in.CopyFrom != "" && in.Selection != nil {
		from, ok := reg.Find(in.CopyFrom)
		if !ok {
			writeError(w, http.StatusBadRequest, "conta de origem não encontrada: "+in.CopyFrom)
			return
		}
		src = from.ConfigDir
		if src == "" {
			src = s.defaultConfigDir()
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		writeError(w, http.StatusInternalServerError, "não consegui criar a pasta: "+err.Error())
		return
	}
	if err := checkWritable(dir); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var copied accounts.CopyReport
	if src != "" {
		if copied, err = accounts.Copy(src, dir, *in.Selection, accounts.StripSecrets); err != nil {
			writeError(w, http.StatusInternalServerError, "não consegui copiar da conta "+in.CopyFrom+": "+err.Error())
			return
		}
	}
	var installMsg string
	if s.deps.InstallAccount != nil {
		if err := s.deps.InstallAccount(dir); err != nil {
			installMsg = "O Cockpit não foi integrado na conta: " + err.Error()
		}
	}
	if err := s.saveRegistry(reg); err != nil {
		writeStoreError(w, err, "")
		return
	}
	resp := map[string]any{"account": acc, "copied": copied, "install_error": installMsg, "login_terminal_id": ""}
	if id, err := s.startLogin(acc); err != nil {
		resp["login_error"] = err.Error()
	} else {
		resp["login_terminal_id"] = id
	}
	writeJSON(w, http.StatusCreated, resp)
}

func accountErrCode(err error) int {
	switch {
	case errors.Is(err, accounts.ErrExists), errors.Is(err, accounts.ErrInUse), errors.Is(err, accounts.ErrDefaultDir):
		return http.StatusConflict
	case errors.Is(err, accounts.ErrNotFound):
		return http.StatusNotFound
	}
	return http.StatusBadRequest
}

// startLogin abre um terminal do Cockpit com `claude auth login --claudeai`
// na pasta da conta e devolve o id dele.
func (s *server) startLogin(acc accounts.Account) (string, error) {
	ad, ok := s.deps.Agents.Get("claude")
	if !ok || ad.Binary() == "" {
		return "", errors.New("o CLI do Claude Code não foi encontrado")
	}
	env := withoutVar(s.terminalEnv(s.sessionPATH(0)), accounts.EnvVar)
	if acc.ConfigDir != "" {
		env = append(env, accounts.EnvVar+"="+acc.ConfigDir)
	}
	tm, err := s.startTerminal(pty.StartSpec{
		Argv: []string{ad.Binary(), "auth", "login", "--claudeai"}, Dir: s.home(), Env: env,
		Origin: termOriginPlatform, Title: "Login: " + acc.Name,
	})
	if err != nil {
		return "", err
	}
	statusMu.Lock()
	delete(statusCache, acc.ConfigDir)
	statusMu.Unlock()
	return tm.Info().ID, nil
}

func (s *server) accountLogin(w http.ResponseWriter, r *http.Request) {
	accountsMu.Lock()
	reg, err := s.loadRegistry()
	accountsMu.Unlock()
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	acc, ok := reg.Find(r.PathValue("name"))
	if !ok {
		writeError(w, http.StatusNotFound, accounts.ErrNotFound.Error())
		return
	}
	id, err := s.startLogin(acc)
	if err != nil {
		writeError(w, http.StatusConflict, "não consegui abrir o login: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"terminal_id": id})
}

func (s *server) deleteAccount(w http.ResponseWriter, r *http.Request) {
	accountsMu.Lock()
	defer accountsMu.Unlock()
	name := r.PathValue("name")
	if cs, err := s.st.ListCompanies(); err == nil {
		for _, c := range cs {
			if c.ClaudeAccount == name || slices.Contains(c.ClaudeAccounts, name) {
				writeError(w, http.StatusConflict, "a conta está ligada à empresa "+c.Name+"; troque a conta dela antes de remover")
				return
			}
		}
	}
	reg, err := s.loadRegistry()
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	acc, err := reg.Remove(name)
	if err != nil {
		writeError(w, accountErrCode(err), err.Error())
		return
	}
	if err := s.saveRegistry(reg); err != nil {
		writeStoreError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"kept_dir": acc.ConfigDir})
}

// accountCopyable lista o que dá para copiar da conta (para a tela marcar).
func (s *server) accountCopyable(w http.ResponseWriter, r *http.Request) {
	accountsMu.Lock()
	reg, err := s.loadRegistry()
	accountsMu.Unlock()
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	// Sem cadastro, qualquer nome é a conta atual do ~/.claude.
	dir := s.defaultConfigDir()
	if reg.Managed() {
		acc, ok := reg.Find(r.PathValue("name"))
		if !ok {
			writeError(w, http.StatusNotFound, accounts.ErrNotFound.Error())
			return
		}
		if acc.ConfigDir != "" {
			dir = acc.ConfigDir
		}
	}
	c, err := accounts.ListCopyable(dir)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *server) setProjectAccount(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "projeto inválido")
		return
	}
	var in struct {
		Account string `json:"account"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if p, err := s.projectByID(id); err != nil || p == nil {
		writeError(w, http.StatusNotFound, "projeto não encontrado")
		return
	}
	accountsMu.Lock()
	defer accountsMu.Unlock()
	reg, err := s.loadRegistry()
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	if err := reg.Link(id, in.Account); err != nil {
		writeError(w, accountErrCode(err), err.Error())
		return
	}
	if err := s.saveRegistry(reg); err != nil {
		writeStoreError(w, err, "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) zshrcPath() string { return filepath.Join(s.home(), ".zshrc") }

func (s *server) getShellHook(w http.ResponseWriter, r *http.Request) {
	ok, err := accounts.ZshrcStatus(s.zshrcPath())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"installed": ok, "zshrc": s.zshrcPath()})
}

func (s *server) postShellHook(w http.ResponseWriter, r *http.Request) {
	bin := ""
	if s.deps.NobreBinary != nil {
		bin = s.deps.NobreBinary()
	}
	if bin == "" {
		writeError(w, http.StatusConflict, "não achei o binário nobre para pôr no ~/.zshrc")
		return
	}
	if err := accounts.InstallZshrc(s.zshrcPath(), bin, s.now()); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.publish("accounts")
	s.getShellHook(w, r)
}

func (s *server) deleteShellHook(w http.ResponseWriter, r *http.Request) {
	if err := accounts.RemoveZshrc(s.zshrcPath(), s.now()); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.publish("accounts")
	s.getShellHook(w, r)
}

// checkWritable confere que o daemon grava na pasta da conta. Uma pasta que
// já existe e é de outro usuário (criada com sudo, por exemplo) passa no
// MkdirAll e só falharia no meio da cópia ou no login.
func checkWritable(dir string) error {
	f, err := os.CreateTemp(dir, ".nobre-escrita-*")
	if err == nil {
		name := f.Name()
		f.Close()
		os.Remove(name)
		return nil
	}
	return unwritableDirErr(dir)
}
