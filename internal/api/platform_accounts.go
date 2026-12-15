package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/platform"
	"github.com/nobretech/nobreai-cockpit/internal/secrets"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

// Contas de plataforma (GitHub e Trello). O token vive só em Deps.Secrets:
// nunca vai para a resposta, o stream, o log do daemon, o config_log, o banco
// nem as mensagens de erro. Só as mensagens do platform.Validate (fixas) são
// repassadas; as falhas do chaveiro viram textos fixos.

const (
	msgSecretsOff       = "área segura indisponível"
	msgPlatformNotFound = "conta de plataforma não encontrada"
	// Chaveiro bloqueado: textos fixos pedindo para desbloquear (o erro do
	// chaveiro nunca é repassado).
	msgKeyringPut    = "não consegui guardar o token: desbloqueie o chaveiro do sistema e tente de novo"
	msgKeyringGet    = "não consegui ler o token: desbloqueie o chaveiro do sistema e tente de novo"
	msgKeyringDelete = "não consegui apagar o token: desbloqueie o chaveiro do sistema e tente de novo"
	// platformTimeout é o limite de cada validação na API da plataforma.
	platformTimeout = 10 * time.Second
)

// PlatformHTTPClient é o cliente da validação dos tokens. Não segue
// redirecionamento: a chave e o token do Trello vão na query e iriam junto
// para o outro endereço. Um 3xx cai em "o <plataforma> respondeu <código>".
func PlatformHTTPClient() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (s *server) platformRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/platform-accounts", s.withSecrets(s.listPlatformAccounts))
	mux.HandleFunc("POST /api/platform-accounts", s.withSecrets(s.createPlatformAccount))
	mux.HandleFunc("PUT /api/platform-accounts/{id}/secret", s.withSecrets(s.putPlatformSecret))
	mux.HandleFunc("POST /api/platform-accounts/{id}/check", s.withSecrets(s.checkPlatformAccount))
	mux.HandleFunc("PUT /api/platform-accounts/{id}/links", s.withSecrets(s.putPlatformLinks))
	mux.HandleFunc("DELETE /api/platform-accounts/{id}", s.withSecrets(s.deletePlatformAccount))
}

// withSecrets responde 503 quando não há área segura (modo demo).
func (s *server) withSecrets(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.deps.Secrets == nil {
			writeError(w, http.StatusServiceUnavailable, msgSecretsOff)
			return
		}
		h(w, r)
	}
}

func platformKey(id int64) string { return fmt.Sprintf("platform:%d", id) }

// readPlatformJSON decodifica o corpo com mensagem de erro fixa: o corpo tem
// o token, e o erro do JSON pode citar um trecho dele.
func readPlatformJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "JSON inválido")
		return false
	}
	return true
}

// validatePlatform confere a credencial na plataforma, com tempo limite.
func (s *server) validatePlatform(r *http.Request, provider string, cred platform.Cred) (string, error) {
	ctx, cancel := context.WithTimeout(r.Context(), platformTimeout)
	defer cancel()
	return platform.Validate(ctx, s.deps.PlatformHTTP, s.deps.PlatformBases, provider, cred)
}

// putSecret guarda a credencial e devolve onde ela ficou.
func (s *server) putSecret(id int64, cred platform.Cred) (secrets.Kind, error) {
	raw, err := json.Marshal(cred)
	if err != nil {
		return "", errors.New("credencial inválida")
	}
	return s.deps.Secrets.Put(platformKey(id), string(raw))
}

// writeSecretStoreError responde a falha do Put com texto fixo: o erro do
// chaveiro não é repassado (não há garantia de que não cite o valor).
func writeSecretStoreError(w http.ResponseWriter) {
	writeError(w, http.StatusInternalServerError, msgKeyringPut)
}

func platformLogData(a domain.PlatformAccount) map[string]any {
	return map[string]any{"provider": a.Provider, "name": a.Name}
}

func (s *server) listPlatformAccounts(w http.ResponseWriter, r *http.Request) {
	accs, err := s.st.ListPlatformAccounts()
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, accs)
}

type platformCreateReq struct {
	Provider string `json:"provider"`
	Name     string `json:"name"`
	Token    string `json:"token"`
	Key      string `json:"key"`
}

// createPlatformAccount: valida a entrada e o nome (409 antes de gravar o
// segredo), confere o token na plataforma, cria a linha com storage
// provisório, guarda o segredo e grava onde ele ficou. Se guardar falhar, a
// linha sai.
func (s *server) createPlatformAccount(w http.ResponseWriter, r *http.Request) {
	var req platformCreateReq
	if !readPlatformJSON(w, r, &req) {
		return
	}
	provider := strings.TrimSpace(req.Provider)
	name := strings.TrimSpace(req.Name)
	cred := platform.Cred{Token: strings.TrimSpace(req.Token), Key: strings.TrimSpace(req.Key)}
	if !platform.ValidProvider(provider) {
		writeError(w, http.StatusBadRequest, "plataforma desconhecida")
		return
	}
	if name == "" {
		writeError(w, http.StatusBadRequest, "informe o nome da conta")
		return
	}
	if cred.Token == "" {
		writeError(w, http.StatusBadRequest, "informe o token")
		return
	}
	existing, err := s.st.ListPlatformAccounts()
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	for _, a := range existing {
		if a.Provider == provider && a.Name == name {
			writeError(w, http.StatusConflict, store.ErrDuplicate.Error())
			return
		}
	}

	login, err := s.validatePlatform(r, provider, cred)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	hint := platform.Hint(cred.Token)

	// O CHECK da coluna só aceita keychain|file: a linha nasce com keychain
	// e recebe o tipo real depois do Put.
	acc, err := s.st.CreatePlatformAccount(domain.PlatformAccount{Provider: provider, Name: name, Login: login,
		Hint: hint, Storage: string(secrets.KindKeychain)})
	if errors.Is(err, store.ErrDuplicate) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	kind, err := s.putSecret(acc.ID, cred)
	if err != nil {
		s.undoPlatformCreate(acc.ID, "")
		writeSecretStoreError(w)
		return
	}
	now := s.now()
	if err := s.st.UpdatePlatformCheck(acc.ID, login, hint, string(kind), &now, ""); err != nil {
		s.undoPlatformCreate(acc.ID, kind)
		writeStoreError(w, err, msgPlatformNotFound)
		return
	}
	acc, err = s.st.GetPlatformAccount(acc.ID)
	if err != nil {
		writeStoreError(w, err, msgPlatformNotFound)
		return
	}
	s.publish("accounts")
	s.logConfig(domain.LogPlatformCreated, platformLogData(acc))
	writeJSON(w, http.StatusCreated, acc)
}

// undoPlatformCreate apaga a linha provisória e, se kind não for vazio, o
// segredo já guardado. As falhas só vão para o log, sem valor nenhum.
func (s *server) undoPlatformCreate(id int64, kind secrets.Kind) {
	if kind != "" {
		if err := s.deps.Secrets.Delete(platformKey(id), kind); err != nil && !errors.Is(err, secrets.ErrNotFound) {
			log.Printf("plataforma: desfazer o segredo da conta %d falhou", id)
		}
	}
	if err := s.st.DeletePlatformAccount(id); err != nil && !errors.Is(err, store.ErrNotFound) {
		log.Printf("plataforma: desfazer a conta %d: %v", id, err)
	}
}

type platformSecretReq struct {
	Token string `json:"token"`
	Key   string `json:"key"`
}

// putPlatformSecret confere o token novo e troca o segredo. Se o segredo
// mudou de lugar (arquivo → chaveiro ou o contrário), a cópia antiga sai. Se
// a conta foi apagada no meio, a cópia recém-gravada sai também e dá 404.
func (s *server) putPlatformSecret(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var req platformSecretReq
	if !readPlatformJSON(w, r, &req) {
		return
	}
	acc, err := s.st.GetPlatformAccount(id)
	if err != nil {
		writeStoreError(w, err, msgPlatformNotFound)
		return
	}
	cred := platform.Cred{Token: strings.TrimSpace(req.Token), Key: strings.TrimSpace(req.Key)}
	if cred.Token == "" {
		writeError(w, http.StatusBadRequest, "informe o token")
		return
	}
	login, err := s.validatePlatform(r, acc.Provider, cred)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	kind, err := s.putSecret(id, cred)
	if err != nil {
		writeSecretStoreError(w)
		return
	}
	if old := secrets.Kind(acc.Storage); old != kind {
		if err := s.deps.Secrets.Delete(platformKey(id), old); err != nil && !errors.Is(err, secrets.ErrNotFound) {
			log.Printf("plataforma: apagar a cópia antiga do segredo da conta %d falhou", id)
		}
	}
	now := s.now()
	if err := s.st.UpdatePlatformCheck(id, login, platform.Hint(cred.Token), string(kind), &now, ""); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			if err := s.deps.Secrets.Delete(platformKey(id), kind); err != nil && !errors.Is(err, secrets.ErrNotFound) {
				log.Printf("plataforma: apagar o segredo da conta %d, apagada durante a troca, falhou", id)
			}
		}
		writeStoreError(w, err, msgPlatformNotFound)
		return
	}
	acc, err = s.st.GetPlatformAccount(id)
	if err != nil {
		writeStoreError(w, err, msgPlatformNotFound)
		return
	}
	s.publish("accounts")
	s.logConfig(domain.LogPlatformSecret, platformLogData(acc))
	writeJSON(w, http.StatusOK, acc)
}

// checkPlatformAccount lê o segredo e confere de novo. Sucesso grava login e
// checked_at; falha grava check_error (e mantém login e o último
// checked_at). As duas respondem 200 com a conta atualizada. A dica e o lugar
// do segredo não são regravados: uma troca de token no meio prevalece.
func (s *server) checkPlatformAccount(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	acc, err := s.st.GetPlatformAccount(id)
	if err != nil {
		writeStoreError(w, err, msgPlatformNotFound)
		return
	}
	login, checkErr := s.recheck(r, acc)
	var checkedAt *time.Time
	if checkErr == "" {
		now := s.now()
		checkedAt = &now
	}
	if err := s.st.RecordPlatformCheck(id, login, checkedAt, checkErr); err != nil {
		writeStoreError(w, err, msgPlatformNotFound)
		return
	}
	acc, err = s.st.GetPlatformAccount(id)
	if err != nil {
		writeStoreError(w, err, msgPlatformNotFound)
		return
	}
	s.publish("accounts")
	writeJSON(w, http.StatusOK, acc)
}

// recheck devolve o login ou a mensagem de falha, sempre com texto fixo.
func (s *server) recheck(r *http.Request, acc domain.PlatformAccount) (string, string) {
	raw, err := s.deps.Secrets.Get(platformKey(acc.ID), secrets.Kind(acc.Storage))
	if errors.Is(err, secrets.ErrNotFound) {
		return "", "token não encontrado na área segura; troque o token"
	}
	if err != nil {
		return "", msgKeyringGet
	}
	var cred platform.Cred
	if err := json.Unmarshal([]byte(raw), &cred); err != nil {
		return "", "token guardado inválido; troque o token"
	}
	login, err := s.validatePlatform(r, acc.Provider, cred)
	if err != nil {
		return "", err.Error()
	}
	return login, ""
}

type platformLinksReq struct {
	Companies []int64 `json:"companies"`
	Projects  []int64 `json:"projects"`
}

// putPlatformLinks substitui as empresas e os projetos atribuídos à conta.
// Empresa ou projeto inexistente dá 400 antes de mexer em qualquer coisa.
func (s *server) putPlatformLinks(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var req platformLinksReq
	if !readJSON(w, r, &req) {
		return
	}
	if _, err := s.st.GetPlatformAccount(id); err != nil {
		writeStoreError(w, err, msgPlatformNotFound)
		return
	}
	for _, c := range req.Companies {
		if _, err := s.st.GetCompany(c); errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("empresa não encontrada: %d", c))
			return
		} else if err != nil {
			writeStoreError(w, err, "")
			return
		}
	}
	if len(req.Projects) > 0 {
		ps, err := s.st.ListProjects()
		if err != nil {
			writeStoreError(w, err, "")
			return
		}
		known := make(map[int64]bool, len(ps))
		for _, p := range ps {
			known[p.ID] = true
		}
		for _, p := range req.Projects {
			if !known[p] {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("projeto não encontrado: %d", p))
				return
			}
		}
	}
	if err := s.st.SetPlatformLinks(id, req.Companies, req.Projects); err != nil {
		// Empresa ou projeto apagado entre a conferência e a gravação.
		if isConstraint(err, "FOREIGN KEY") {
			writeError(w, http.StatusBadRequest, "empresa ou projeto não encontrado")
			return
		}
		writeStoreError(w, err, msgPlatformNotFound)
		return
	}
	acc, err := s.st.GetPlatformAccount(id)
	if err != nil {
		writeStoreError(w, err, msgPlatformNotFound)
		return
	}
	s.publish("accounts")
	data := platformLogData(acc)
	data["companies"] = acc.Companies
	data["projects"] = acc.Projects
	s.logConfig(domain.LogPlatformLinks, data)
	writeJSON(w, http.StatusOK, acc)
}

// deletePlatformAccount apaga o segredo e depois a linha. Segredo que já não
// existe não impede; outra falha do chaveiro dá 500 e a conta fica.
func (s *server) deletePlatformAccount(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	acc, err := s.st.GetPlatformAccount(id)
	if err != nil {
		writeStoreError(w, err, msgPlatformNotFound)
		return
	}
	// Conta usada por um quadro do Trello não sai: nada é apagado antes.
	if used, err := s.st.TrelloBoardsByAccount(id); err != nil {
		writeStoreError(w, err, "")
		return
	} else if len(used) > 0 {
		name := fmt.Sprintf("#%d", used[0])
		if p, _ := s.projectByID(used[0]); p != nil {
			name = p.Name
		}
		writeError(w, http.StatusConflict, fmt.Sprintf("a conta está em uso pelo quadro do Trello do projeto %s; desconecte o quadro antes de apagar a conta", name))
		return
	}
	if err := s.deps.Secrets.Delete(platformKey(id), secrets.Kind(acc.Storage)); err != nil && !errors.Is(err, secrets.ErrNotFound) {
		writeError(w, http.StatusInternalServerError, msgKeyringDelete)
		return
	}
	if err := s.st.DeletePlatformAccount(id); err != nil {
		writeStoreError(w, err, msgPlatformNotFound)
		return
	}
	s.publish("accounts")
	s.logConfig(domain.LogPlatformDeleted, platformLogData(acc))
	w.WriteHeader(http.StatusNoContent)
}
