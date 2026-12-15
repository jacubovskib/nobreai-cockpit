package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/platform"
	"github.com/nobretech/nobreai-cockpit/internal/secrets"
	"github.com/nobretech/nobreai-cockpit/internal/store"
	"github.com/nobretech/nobreai-cockpit/internal/trello"
)

// Rotas do Trello (fatia 1: ligar o quadro a um projeto, mapear e importar).
// A credencial vem só de Deps.Secrets (chave platform:<id>) e nunca aparece em
// resposta, log ou config_log. Os erros do cliente do Trello são textos fixos
// (o erro cru do net/http citaria a URL com key= e token=); os do chaveiro
// viram msgKeyringGet.

const (
	msgNotTrello          = "essa conta não é do Trello"
	msgAccountNotAssigned = "a conta do Trello não está atribuída a este projeto"
	msgNoLink             = "este projeto não está ligado a um quadro do Trello"
	msgBoardEmpty         = "o quadro não tem listas"
	msgProjectNotFound    = "projeto não encontrado"
	msgTokenMissing       = "token não encontrado na área segura; troque o token da conta"
	msgTokenBroken        = "token guardado inválido; troque o token da conta"
	msgBoardTaken         = "esse quadro já está ligado a outro projeto"
)

// Tipos de linha do config_log (sem credenciais: só ids e contagens).
const (
	logTrelloConnected    = "trello_connected"
	logTrelloMapped       = "trello_mapped"
	logTrelloImported     = "trello_imported"
	logTrelloDisconnected = "trello_disconnected"
)

func (s *server) trelloRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/platform-accounts/{id}/trello/boards", s.withSecrets(s.trelloBoards))
	mux.HandleFunc("GET /api/projects/{id}/trello", s.withSecrets(s.trelloGet))
	mux.HandleFunc("PUT /api/projects/{id}/trello", s.withSecrets(s.trelloConnect))
	mux.HandleFunc("PUT /api/projects/{id}/trello/map", s.withSecrets(s.trelloSaveMap))
	mux.HandleFunc("POST /api/projects/{id}/trello/preview", s.withSecrets(s.trelloPreview))
	mux.HandleFunc("POST /api/projects/{id}/trello/import", s.withSecrets(s.trelloImport))
	mux.HandleFunc("DELETE /api/projects/{id}/trello", s.withSecrets(s.trelloDisconnect))
}

// lockTrello trava o projeto; quem chama faz defer do unlock devolvido.
func (s *server) lockTrello(projectID int64) func() {
	m, _ := s.trelloMu.LoadOrStore(projectID, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// trelloClient lê a credencial da conta no chaveiro e monta o cliente. Em caso
// de falha já responde (texto fixo) e devolve false.
func (s *server) trelloClient(w http.ResponseWriter, acc domain.PlatformAccount) (*trello.Client, bool) {
	raw, err := s.deps.Secrets.Get(platformKey(acc.ID), secrets.Kind(acc.Storage))
	if errors.Is(err, secrets.ErrNotFound) {
		writeError(w, http.StatusBadGateway, msgTokenMissing)
		return nil, false
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, msgKeyringGet)
		return nil, false
	}
	var cred platform.Cred
	if err := json.Unmarshal([]byte(raw), &cred); err != nil {
		writeError(w, http.StatusBadGateway, msgTokenBroken)
		return nil, false
	}
	return trello.NewClient(s.deps.PlatformHTTP, s.deps.TrelloBase, cred), true
}

// writeTrelloError responde 502 com o texto do próprio erro do cliente. Todos
// os erros do pacote trello são fixos (ErrUnauthorized, "o Trello respondeu
// 500", "não consegui falar com o Trello"): sem URL, chave nem token.
func writeTrelloError(w http.ResponseWriter, err error) {
	writeError(w, http.StatusBadGateway, err.Error())
}

// trelloAccount carrega a conta e confere que é do Trello.
func (s *server) trelloAccount(w http.ResponseWriter, id int64) (domain.PlatformAccount, bool) {
	acc, err := s.st.GetPlatformAccount(id)
	if err != nil {
		writeStoreError(w, err, msgPlatformNotFound)
		return acc, false
	}
	if acc.Provider != platform.Trello {
		writeError(w, http.StatusBadRequest, msgNotTrello)
		return acc, false
	}
	return acc, true
}

// trelloAllowedAccount é trelloAccount mais a atribuição ao projeto.
func (s *server) trelloAllowedAccount(w http.ResponseWriter, accountID, projectID int64) (domain.PlatformAccount, bool) {
	acc, ok := s.trelloAccount(w, accountID)
	if !ok {
		return acc, false
	}
	allowed, err := s.st.PlatformAccountAllowed(accountID, projectID)
	if err != nil {
		writeStoreError(w, err, "")
		return acc, false
	}
	if !allowed {
		writeError(w, http.StatusBadRequest, msgAccountNotAssigned)
		return acc, false
	}
	return acc, true
}

func (s *server) trelloBoards(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	acc, ok := s.trelloAccount(w, id)
	if !ok {
		return
	}
	cl, ok := s.trelloClient(w, acc)
	if !ok {
		return
	}
	boards, err := cl.Boards(r.Context())
	if err != nil {
		writeTrelloError(w, err)
		return
	}
	out := make([]map[string]string, 0, len(boards))
	for _, b := range boards {
		out = append(out, map[string]string{"id": b.ID, "name": b.Name})
	}
	writeJSON(w, http.StatusOK, out)
}

// trelloState monta o estado do projeto (connected:false sem vínculo).
func (s *server) trelloState(projectID int64) (map[string]any, error) {
	b, err := s.st.GetTrelloBoard(projectID)
	if errors.Is(err, store.ErrNotFound) {
		return map[string]any{"connected": false, "board": nil, "lists": []domain.TrelloList{}, "members": []domain.TrelloMember{}, "linked": 0}, nil
	}
	if err != nil {
		return nil, err
	}
	lists, err := s.st.ListTrelloLists(projectID)
	if err != nil {
		return nil, err
	}
	members, err := s.st.ListTrelloMembers(projectID)
	if err != nil {
		return nil, err
	}
	linked, err := s.st.TrelloLinkedCards(projectID)
	if err != nil {
		return nil, err
	}
	if lists == nil {
		lists = []domain.TrelloList{}
	}
	if members == nil {
		members = []domain.TrelloMember{}
	}
	return map[string]any{"connected": true, "board": b, "lists": lists, "members": members, "linked": len(linked)}, nil
}

func (s *server) writeTrelloState(w http.ResponseWriter, projectID int64) {
	st, err := s.trelloState(projectID)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// trelloProject confere que o projeto existe.
func (s *server) trelloProject(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, ok := pathID(w, r)
	if !ok {
		return 0, false
	}
	p, err := s.projectByID(id)
	if err != nil {
		writeStoreError(w, err, "")
		return 0, false
	}
	if p == nil {
		writeError(w, http.StatusNotFound, msgProjectNotFound)
		return 0, false
	}
	return id, true
}

// msgMapaDesatualizado responde a um mapa que não traz todas as listas ou
// membros que o servidor conhece: o quadro mudou depois que a tela carregou.
const msgMapaDesatualizado = "o quadro mudou no Trello desde que o mapa foi carregado; recarregue o mapa e salve de novo"

// trelloProjectParaCards confere o projeto e recusa grupo sem pasta, que não
// recebe cards comuns (mesma regra de createCard).
func (s *server) trelloProjectParaCards(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, ok := pathID(w, r)
	if !ok {
		return 0, false
	}
	p, err := s.projectByID(id)
	if err != nil {
		writeStoreError(w, err, "")
		return 0, false
	}
	if p == nil {
		writeError(w, http.StatusNotFound, msgProjectNotFound)
		return 0, false
	}
	if p.IsGroup() && p.Path == "" {
		writeError(w, http.StatusBadRequest, msgGroupNoCards)
		return 0, false
	}
	return id, true
}

func (s *server) trelloGet(w http.ResponseWriter, r *http.Request) {
	id, ok := s.trelloProject(w, r)
	if !ok {
		return
	}
	s.writeTrelloState(w, id)
}

// trelloLists e trelloMembers convertem o que veio do Trello para o domínio.
func trelloLists(projectID int64, in []trello.List) []domain.TrelloList {
	out := make([]domain.TrelloList, 0, len(in))
	for _, l := range in {
		out = append(out, domain.TrelloList{ProjectID: projectID, ListID: l.ID, Name: l.Name, Closed: l.Closed})
	}
	return out
}

func trelloMembers(projectID int64, in []trello.Member) []domain.TrelloMember {
	out := make([]domain.TrelloMember, 0, len(in))
	for _, m := range in {
		out = append(out, domain.TrelloMember{ProjectID: projectID, MemberID: m.ID, Username: m.Username, FullName: m.FullName})
	}
	return out
}

type trelloConnectReq struct {
	AccountID int64  `json:"account_id"`
	BoardID   string `json:"board_id"`
}

// trelloConnect liga o projeto ao quadro e devolve o estado, com o mapa de
// listas e de membros já proposto.
func (s *server) trelloConnect(w http.ResponseWriter, r *http.Request) {
	projectID, ok := s.trelloProjectParaCards(w, r)
	if !ok {
		return
	}
	var req trelloConnectReq
	if !readJSON(w, r, &req) {
		return
	}
	boardID := strings.TrimSpace(req.BoardID)
	if boardID == "" {
		writeError(w, http.StatusBadRequest, "informe o quadro")
		return
	}
	acc, ok := s.trelloAllowedAccount(w, req.AccountID, projectID)
	if !ok {
		return
	}
	defer s.lockTrello(projectID)()

	// Mesma conta e mesmo quadro: devolve o estado atual. Religar apagaria as
	// ligações dos cartões e uma nova importação duplicaria os cards.
	if cur, err := s.st.GetTrelloBoard(projectID); err == nil && cur.AccountID == acc.ID && cur.BoardID == boardID {
		s.writeTrelloState(w, projectID)
		return
	} else if err != nil && !errors.Is(err, store.ErrNotFound) {
		writeStoreError(w, err, "")
		return
	}

	cl, ok := s.trelloClient(w, acc)
	if !ok {
		return
	}
	ctx := r.Context()
	boards, err := cl.Boards(ctx)
	if err != nil {
		writeTrelloError(w, err)
		return
	}
	name, found := "", false
	for _, b := range boards {
		if b.ID == boardID {
			name, found = b.Name, true
			break
		}
	}
	if !found {
		writeTrelloError(w, trello.ErrNotFound)
		return
	}
	tl, err := cl.Lists(ctx, boardID)
	if err != nil {
		writeTrelloError(w, err)
		return
	}
	if len(tl) == 0 {
		writeError(w, http.StatusBadRequest, msgBoardEmpty)
		return
	}
	tm, err := cl.Members(ctx, boardID)
	if err != nil {
		writeTrelloError(w, err)
		return
	}
	assignees, err := s.projectAssignees(projectID)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	lists := trello.ProposeLists(trelloLists(projectID, tl))
	members := trello.ProposeMembers(trelloMembers(projectID, tm), assignees)
	err = s.st.ConnectTrelloBoard(domain.TrelloBoard{ProjectID: projectID, AccountID: acc.ID, BoardID: boardID, BoardName: name}, lists, members)
	if err != nil {
		if strings.Contains(err.Error(), msgBoardTaken) {
			writeError(w, http.StatusConflict, msgBoardTaken)
			return
		}
		writeStoreError(w, err, "")
		return
	}
	s.publish("trello")
	s.logConfig(logTrelloConnected, map[string]any{"project_id": projectID, "account_id": acc.ID, "board_id": boardID,
		"lists": len(lists), "members": len(members)})
	s.writeTrelloState(w, projectID)
}

// projectAssignees lista os responsáveis distintos já usados nos cards do projeto.
func (s *server) projectAssignees(projectID int64) ([]string, error) {
	cards, err := s.st.ListCards(store.CardFilter{ProjectID: projectID})
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, c := range cards {
		if a := strings.TrimSpace(c.Assignee); a != "" && !seen[a] {
			seen[a] = true
			out = append(out, a)
		}
	}
	return out, nil
}

type trelloMapReq struct {
	Lists []struct {
		ListID  string  `json:"list_id"`
		Column  *string `json:"column"`
		Primary bool    `json:"primary"`
	} `json:"lists"`
	Members []struct {
		MemberID string `json:"member_id"`
		Assignee string `json:"assignee"`
	} `json:"members"`
	Conflict struct {
		Default string `json:"default"`
		Column  string `json:"column"`
		Text    string `json:"text"`
		People  string `json:"people"`
	} `json:"conflict"`
}

// trelloSaveMap recebe o mapa completo; só aceita listas e membros do quadro
// do projeto (o store valida apenas o que recebe).
func (s *server) trelloSaveMap(w http.ResponseWriter, r *http.Request) {
	projectID, ok := s.trelloProject(w, r)
	if !ok {
		return
	}
	var req trelloMapReq
	if !readJSON(w, r, &req) {
		return
	}
	defer s.lockTrello(projectID)()

	if _, err := s.st.GetTrelloBoard(projectID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusBadRequest, msgNoLink)
			return
		}
		writeStoreError(w, err, "")
		return
	}
	known, err := s.st.ListTrelloLists(projectID)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	knownL := map[string]bool{}
	for _, l := range known {
		knownL[l.ListID] = true
	}
	knownM := map[string]bool{}
	ms, err := s.st.ListTrelloMembers(projectID)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	for _, m := range ms {
		knownM[m.MemberID] = true
	}
	// O mapa vem completo: o store só valida o que recebe, e uma principal
	// por coluna depende de ver todas as listas.
	sentL := map[string]bool{}
	for _, l := range req.Lists {
		sentL[l.ListID] = true
	}
	for id := range knownL {
		if !sentL[id] {
			writeError(w, http.StatusBadRequest, msgMapaDesatualizado)
			return
		}
	}
	sentM := map[string]bool{}
	for _, m := range req.Members {
		sentM[m.MemberID] = true
	}
	for id := range knownM {
		if !sentM[id] {
			writeError(w, http.StatusBadRequest, msgMapaDesatualizado)
			return
		}
	}
	lists := make([]domain.TrelloList, 0, len(req.Lists))
	for _, l := range req.Lists {
		if !knownL[l.ListID] {
			writeError(w, http.StatusBadRequest, "lista que não é do quadro deste projeto")
			return
		}
		tl := domain.TrelloList{ProjectID: projectID, ListID: l.ListID, Primary: l.Primary}
		if l.Column != nil && strings.TrimSpace(*l.Column) != "" {
			c := domain.Column(strings.TrimSpace(*l.Column))
			tl.Column = &c
		}
		lists = append(lists, tl)
	}
	members := make([]domain.TrelloMember, 0, len(req.Members))
	for _, m := range req.Members {
		if !knownM[m.MemberID] {
			writeError(w, http.StatusBadRequest, "membro que não é do quadro deste projeto")
			return
		}
		members = append(members, domain.TrelloMember{ProjectID: projectID, MemberID: m.MemberID, Assignee: strings.TrimSpace(m.Assignee)})
	}
	rule := func(v string) domain.ConflictRule { return domain.ConflictRule(strings.TrimSpace(v)) }
	rules := domain.TrelloBoard{Conflict: rule(req.Conflict.Default), ConflictColumn: rule(req.Conflict.Column),
		ConflictText: rule(req.Conflict.Text), ConflictPeople: rule(req.Conflict.People)}
	if err := s.st.SaveTrelloMaps(projectID, lists, members, rules); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, msgNoLink)
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.publish("trello")
	s.logConfig(logTrelloMapped, map[string]any{"project_id": projectID, "lists": len(lists), "members": len(members)})
	s.writeTrelloState(w, projectID)
}

// trelloPlan relê o quadro no Trello, sincroniza listas e membros e monta o
// plano. Quem chama já segura o lock do projeto. Em caso de falha já responde.
func (s *server) trelloPlan(w http.ResponseWriter, ctx context.Context, projectID int64) (trello.Plan, bool) {
	var plan trello.Plan
	b, err := s.st.GetTrelloBoard(projectID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusBadRequest, msgNoLink)
		return plan, false
	}
	if err != nil {
		writeStoreError(w, err, "")
		return plan, false
	}
	acc, ok := s.trelloAllowedAccount(w, b.AccountID, projectID)
	if !ok {
		return plan, false
	}
	cl, ok := s.trelloClient(w, acc)
	if !ok {
		return plan, false
	}
	tl, err := cl.Lists(ctx, b.BoardID)
	if err != nil {
		writeTrelloError(w, err)
		return plan, false
	}
	tm, err := cl.Members(ctx, b.BoardID)
	if err != nil {
		writeTrelloError(w, err)
		return plan, false
	}
	cards, err := cl.Cards(ctx, b.BoardID)
	if err != nil {
		writeTrelloError(w, err)
		return plan, false
	}
	if err := s.st.SyncTrelloLists(projectID, trelloLists(projectID, tl), trelloMembers(projectID, tm)); err != nil {
		writeStoreError(w, err, "")
		return plan, false
	}
	lists, err := s.st.ListTrelloLists(projectID)
	if err != nil {
		writeStoreError(w, err, "")
		return plan, false
	}
	members, err := s.st.ListTrelloMembers(projectID)
	if err != nil {
		writeStoreError(w, err, "")
		return plan, false
	}
	linked, err := s.st.TrelloLinkedCards(projectID)
	if err != nil {
		writeStoreError(w, err, "")
		return plan, false
	}
	return trello.BuildPlan(trello.PlanInput{Cards: cards, Lists: lists, Members: members, Linked: linked}), true
}

func (s *server) trelloPreview(w http.ResponseWriter, r *http.Request) {
	projectID, ok := s.trelloProjectParaCards(w, r)
	if !ok {
		return
	}
	defer s.lockTrello(projectID)()
	plan, ok := s.trelloPlan(w, r.Context(), projectID)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *server) trelloImport(w http.ResponseWriter, r *http.Request) {
	projectID, ok := s.trelloProjectParaCards(w, r)
	if !ok {
		return
	}
	defer s.lockTrello(projectID)()
	plan, ok := s.trelloPlan(w, r.Context(), projectID)
	if !ok {
		return
	}
	items := make([]store.TrelloImportItem, 0, len(plan.Cards))
	for _, pc := range plan.Cards {
		// Mesmos padrões da criação de card; importar nunca cria épico.
		typ, prio := pc.Type, pc.Priority
		if typ == "" || typ == domain.TypeEpico {
			typ = domain.TypeTarefa
		}
		if prio == "" {
			prio = domain.PrioMedia
		}
		snap, err := json.Marshal(pc)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "não consegui preparar a importação")
			return
		}
		items = append(items, store.TrelloImportItem{
			Card: domain.Card{ProjectID: projectID, Title: pc.Title, Goal: pc.Goal, DoneWhen: pc.DoneWhen,
				Column: pc.Column, Type: typ, Priority: prio, Assignee: pc.Assignee, DueAt: pc.DueAt, Labels: pc.Labels},
			TrelloCardID: pc.TrelloCardID, ListID: pc.ListID, ShortLink: pc.ShortLink, Snapshot: string(snap),
		})
	}
	created, err := s.st.ImportTrelloCards(projectID, items)
	if err != nil {
		writeStoreError(w, err, msgNoLink)
		return
	}
	s.publish("cards", "trello")
	s.logConfig(logTrelloImported, map[string]any{"project_id": projectID, "created": created, "skipped": len(plan.Skipped)})
	writeJSON(w, http.StatusOK, map[string]int{"created": created, "skipped": len(plan.Skipped)})
}

func (s *server) trelloDisconnect(w http.ResponseWriter, r *http.Request) {
	projectID, ok := s.trelloProject(w, r)
	if !ok {
		return
	}
	defer s.lockTrello(projectID)()
	if err := s.st.DisconnectTrelloBoard(projectID); err != nil {
		writeStoreError(w, err, "")
		return
	}
	s.publish("trello")
	s.logConfig(logTrelloDisconnected, map[string]any{"project_id": projectID})
	w.WriteHeader(http.StatusNoContent)
}
