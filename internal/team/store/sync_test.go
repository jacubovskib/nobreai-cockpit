package store

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

// dispositivo cria um dispositivo aprovado para o membro.
func dispositivo(t *testing.T, s *Store, m Member, n string) Device {
	t.Helper()
	// o user_code deriva do último caractere do token: um por dispositivo
	d := aprovado(t, s, m, "tk-"+n)
	return d
}

func campo(v string, at time.Time) *syncproto.ProductField {
	return &syncproto.ProductField{Value: v, At: at}
}

func retrato(p Project, col domain.Column) syncproto.Snapshot {
	return syncproto.Snapshot{
		ProjectID: p.ID, LocalKey: "NAC-1", Column: col,
		Title: campo("Login", t0), Goal: campo("Entrar", t0), DoneWhen: campo("Entra", t0),
	}
}

func TestApplySnapshot_CriaComChaveDoTime(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	at := t0.Add(time.Hour)
	snap := retrato(p, domain.EmAndamento)
	snap.Live = true
	c, err := s.ApplySnapshot(d, m, 7, snap, at)
	if err != nil {
		t.Fatal(err)
	}
	if c.Key != "PRD-1" || c.CreatedOrigin != "sync" || c.CreatedBy != m.ID || c.Column != domain.EmAndamento {
		t.Fatalf("card = %+v", c)
	}
	for _, f := range []Field{c.Title, c.Goal, c.DoneWhen} {
		if f.UpdatedBy != m.ID || f.Origin != "sync" {
			t.Fatalf("campo = %+v", f)
		}
	}
	if c.Title.Value != "Login" || !c.Title.UpdatedAt.Equal(t0) || !c.Synced || !c.Live || c.SyncStoppedAt != nil {
		t.Fatalf("card = %+v", c)
	}
	if c.ProjectID == nil || *c.ProjectID != p.ID {
		t.Fatal("projeto")
	}
	// projeto inexistente
	snap.ProjectID = 999
	if _, err := s.ApplySnapshot(d, m, 8, snap, at); !errors.Is(err, ErrNotFound) {
		t.Fatalf("projeto inexistente = %v", err)
	}
}

func TestApplySnapshot_Idempotente(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	c1, err := s.ApplySnapshot(d, m, 7, retrato(p, domain.Backlog), t0)
	if err != nil {
		t.Fatal(err)
	}
	c2, err := s.ApplySnapshot(d, m, 7, retrato(p, domain.Backlog), t0.Add(time.Minute))
	if err != nil || c2.Key != c1.Key || c2.ID != c1.ID {
		t.Fatalf("c2 = %+v %v", c2, err)
	}
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM cards`).Scan(&n)
	if n != 1 {
		t.Fatalf("cards = %d", n)
	}
	chs, _ := s.Changes(c1.ID)
	if len(chs) != 0 {
		t.Fatalf("mudanças = %+v", chs)
	}
}

func TestApplySnapshot_SemTituloNoPrimeiroEnvio(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	snap := retrato(p, domain.Backlog)
	snap.Title = nil
	if _, err := s.ApplySnapshot(d, m, 7, snap, t0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
	snap.Title = campo("  ", t0)
	if _, err := s.ApplySnapshot(d, m, 7, snap, t0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("título em branco = %v", err)
	}
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM cards`).Scan(&n)
	if n != 0 {
		t.Fatal("criou card")
	}
	s.DB.QueryRow(`SELECT n FROM key_counter`).Scan(&n)
	if n != 0 {
		t.Fatalf("contador consumido: %d", n)
	}
}

func TestApplySnapshot_CampoDeProdutoMaisRecenteVence(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	t1, t2, t3 := t0.Add(time.Hour), t0.Add(2*time.Hour), t0.Add(3*time.Hour)
	c, _ := s.ApplySnapshot(d, m, 7, retrato(p, domain.Backlog), t0)
	web, _ := s.CreateMember("bia@x.com", "Bia", "membro", "h", t0)
	if _, _, err := s.PatchCard(c.Key, CardPatch{Title: ptr("Do PM")}, web.ID, "web", t2); err != nil {
		t.Fatal(err)
	}
	snap := retrato(p, domain.Backlog)
	snap.Goal, snap.DoneWhen = nil, nil
	snap.Title = campo("Local velho", t1)
	got, err := s.ApplySnapshot(d, m, 7, snap, t3)
	if err != nil || got.Title.Value != "Do PM" || got.Title.UpdatedBy != web.ID {
		t.Fatalf("velho venceu: %+v %v", got.Title, err)
	}
	snap.Title = campo("Local novo", t3)
	got, err = s.ApplySnapshot(d, m, 7, snap, t3)
	if err != nil || got.Title.Value != "Local novo" || got.Title.Origin != "sync" || got.Title.UpdatedBy != m.ID || !got.Title.UpdatedAt.Equal(t3) {
		t.Fatalf("novo não venceu: %+v %v", got.Title, err)
	}
	chs, _ := s.Changes(c.ID)
	last := chs[len(chs)-1]
	if last.Field != "title" || last.Old != "Do PM" || last.New != "Local novo" || last.Origin != "sync" || last.MemberID != m.ID {
		t.Fatalf("mudança = %+v", last)
	}
	if got.Goal.Value != "Entrar" {
		t.Fatalf("goal mudou: %q", got.Goal.Value)
	}
}

func TestApplySnapshot_ColunaDepoisDeAprovar(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	c, _ := s.ApplySnapshot(d, m, 7, retrato(p, domain.Revisao), t0)
	if _, err := s.Approve(c.Key, m.ID, "web", t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	snap := retrato(p, domain.Revisao)
	snap.Title, snap.Goal, snap.DoneWhen = nil, nil, nil
	got, err := s.ApplySnapshot(d, m, 7, snap, t0.Add(2*time.Minute))
	if err != nil || got.Column != domain.Concluido {
		t.Fatalf("coluna = %s %v", got.Column, err)
	}
	if mv := moveFrom(t, s, c.ID); mv != "revisao" {
		t.Fatalf("server_move_from = %q", mv)
	}
	snap.Column = domain.EmAndamento
	got, err = s.ApplySnapshot(d, m, 7, snap, t0.Add(3*time.Minute))
	if err != nil || got.Column != domain.EmAndamento {
		t.Fatalf("coluna = %s %v", got.Column, err)
	}
	if mv := moveFrom(t, s, c.ID); mv != "" {
		t.Fatalf("server_move_from = %q", mv)
	}
	// Devolver também marca.
	snap.Column = domain.Revisao
	s.ApplySnapshot(d, m, 7, snap, t0.Add(4*time.Minute))
	if _, _, err := s.Return(c.Key, "por quê?", m.ID, "web", t0.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if mv := moveFrom(t, s, c.ID); mv != "revisao" {
		t.Fatalf("após devolver = %q", mv)
	}
	got, _ = s.ApplySnapshot(d, m, 7, snap, t0.Add(6*time.Minute))
	if got.Column != domain.Pausado {
		t.Fatalf("coluna = %s", got.Column)
	}
	snap.Column = "inexistente"
	if _, err := s.ApplySnapshot(d, m, 7, snap, t0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("coluna inválida = %v", err)
	}
}

func moveFrom(t *testing.T, s *Store, id int64) string {
	t.Helper()
	var mv string
	if err := s.DB.QueryRow(`SELECT server_move_from FROM cards WHERE id = ?`, id).Scan(&mv); err != nil {
		t.Fatal(err)
	}
	return mv
}

func TestApplySnapshot_PerguntasDoDev(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	snap := retrato(p, domain.Pausado)
	snap.Questions = []syncproto.Question{{LocalID: 3, Text: "Qual regra?"}}
	c, err := s.ApplySnapshot(d, m, 7, snap, t0)
	if err != nil {
		t.Fatal(err)
	}
	qs, _ := s.Questions(c.ID)
	if len(qs) != 1 {
		t.Fatalf("perguntas = %+v", qs)
	}
	q := qs[0]
	if q.AskedBySide != "dev" || q.AddressedTo != "dev" || q.Origin != "agent" || !q.FromDevice || q.AuthorID != m.ID || q.Answer != "" {
		t.Fatalf("pergunta = %+v", q)
	}
	// Reenvio com resposta local: preenche; reenvio igual não duplica.
	snap.Questions[0].Answer = "Regra A"
	s.ApplySnapshot(d, m, 7, snap, t0.Add(time.Minute))
	s.ApplySnapshot(d, m, 7, snap, t0.Add(2*time.Minute))
	qs, _ = s.Questions(c.ID)
	if len(qs) != 1 || qs[0].Answer != "Regra A" || qs[0].AnsweredAt == nil {
		t.Fatalf("perguntas = %+v", qs)
	}
	// Resposta já existente (da web) não é sobrescrita.
	snap.Questions = append(snap.Questions, syncproto.Question{LocalID: 4, Text: "Outra?"})
	s.ApplySnapshot(d, m, 7, snap, t0.Add(3*time.Minute))
	qs, _ = s.Questions(c.ID)
	if _, err := s.AnswerQuestion(qs[1].ID, m.ID, "Da web", "web", t0.Add(4*time.Minute)); err != nil {
		t.Fatal(err)
	}
	snap.Questions[1].Answer = "Do local"
	s.ApplySnapshot(d, m, 7, snap, t0.Add(5*time.Minute))
	qs, _ = s.Questions(c.ID)
	if len(qs) != 2 || qs[1].Answer != "Da web" {
		t.Fatalf("perguntas = %+v", qs)
	}
	// Pergunta de produto criada na web não é de dispositivo.
	wq, _ := s.AddQuestion(c.ID, m.ID, "da web", "web", "product", "dev", t0)
	if wq.FromDevice {
		t.Fatal("from_device na pergunta da web")
	}
}

func TestApplySnapshot_Limites(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	r := func(n int) string { return strings.Repeat("é", n) }
	casos := map[string]func(*syncproto.Snapshot){
		"título":      func(x *syncproto.Snapshot) { x.Title = campo(r(201), t0) },
		"objetivo":    func(x *syncproto.Snapshot) { x.Goal = campo(r(4001), t0) },
		"critério":    func(x *syncproto.Snapshot) { x.DoneWhen = campo(r(4001), t0) },
		"onde parei":  func(x *syncproto.Snapshot) { x.Dev.WhereStopped = r(4001) },
		"como testar": func(x *syncproto.Snapshot) { x.Dev.HowToTest = r(4001) },
		"branch":      func(x *syncproto.Snapshot) { x.Dev.Branch = r(201) },
		"decisão":     func(x *syncproto.Snapshot) { x.Dev.Decisions = []syncproto.Decision{{What: r(4001)}} },
		"pergunta":    func(x *syncproto.Snapshot) { x.Questions = []syncproto.Question{{LocalID: 1, Text: r(2001)}} },
		"resposta": func(x *syncproto.Snapshot) {
			x.Questions = []syncproto.Question{{LocalID: 1, Text: "a", Answer: r(2001)}}
		},
		"200 decisões":   func(x *syncproto.Snapshot) { x.Dev.Decisions = make([]syncproto.Decision, 201) },
		"200 arquivos":   func(x *syncproto.Snapshot) { x.Dev.Files = make([]syncproto.File, 201) },
		"200 pendências": func(x *syncproto.Snapshot) { x.Dev.Todos = make([]syncproto.Todo, 201) },
		"200 sessões":    func(x *syncproto.Snapshot) { x.Dev.Sessions = make([]syncproto.Session, 201) },
		"200 perguntas": func(x *syncproto.Snapshot) {
			x.Questions = make([]syncproto.Question, 201)
			for i := range x.Questions {
				x.Questions[i] = syncproto.Question{LocalID: int64(i + 1), Text: "q"}
			}
		},
	}
	for nome, muda := range casos {
		snap := retrato(p, domain.Backlog)
		muda(&snap)
		if _, err := s.ApplySnapshot(d, m, 7, snap, t0); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v", nome, err)
		}
	}
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM cards`).Scan(&n)
	if n != 0 {
		t.Fatalf("criou %d cards", n)
	}
	// No limite passa.
	snap := retrato(p, domain.Backlog)
	snap.Title = campo(r(200), t0)
	snap.Dev.Decisions = make([]syncproto.Decision, 200)
	if _, err := s.ApplySnapshot(d, m, 7, snap, t0); err != nil {
		t.Fatalf("no limite: %v", err)
	}
}

func TestStopSync_MarcaECardVoltaAoReenviar(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	c, _ := s.ApplySnapshot(d, m, 7, retrato(p, domain.Backlog), t0)
	at := t0.Add(time.Hour)
	if err := s.StopSync(d.ID, p.ID, at); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Card(c.Key)
	if got.Synced || got.SyncStoppedAt == nil || !got.SyncStoppedAt.Equal(at) {
		t.Fatalf("card = %+v", got)
	}
	got, err := s.ApplySnapshot(d, m, 7, retrato(p, domain.Backlog), at.Add(time.Minute))
	if err != nil || !got.Synced || got.SyncStoppedAt != nil || got.ID != c.ID {
		t.Fatalf("card = %+v %v", got, err)
	}
	// Só atinge o dispositivo e o projeto pedidos.
	p2, _ := s.CreateProject("Outro", "github.com/org/outro", t0)
	snap := retrato(p2, domain.Backlog)
	c2, _ := s.ApplySnapshot(d, m, 8, snap, t0)
	s.StopSync(d.ID, p.ID, at)
	got2, _ := s.Card(c2.Key)
	if !got2.Synced {
		t.Fatal("parou o projeto errado")
	}
}

func TestCard_LastSeenDoDispositivoDono(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	c, _ := s.ApplySnapshot(d, m, 7, retrato(p, domain.Backlog), t0)
	if c.Dev.LastSeen != nil {
		t.Fatalf("last_seen sem notícia = %v", c.Dev.LastSeen)
	}
	at := t0.Add(9 * time.Minute)
	s.DeviceByToken("tk-a", at)
	got, _ := s.Card(c.Key)
	if got.Dev.LastSeen == nil || !got.Dev.LastSeen.Equal(at) {
		t.Fatalf("last_seen = %v", got.Dev.LastSeen)
	}
	lista, _ := s.ListCards(CardFilter{})
	if lista[0].Dev.LastSeen == nil {
		t.Fatal("ListCards sem last_seen")
	}
	// Card criado na web não tem dono.
	w, _ := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "W"}, m.ID, "web", t0)
	if w.Synced || w.Dev.LastSeen != nil {
		t.Fatalf("card web = %+v", w)
	}
}

func TestApplySnapshot_DevGravado(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	custo := 1.5
	snap := retrato(p, domain.Pausado)
	snap.Dev = syncproto.Dev{
		WhereStopped: "no handler", HowToTest: "go test", Branch: "feat/x", PauseReason: "limite de custo",
		HandoffIncomplete: true, CostUSD: &custo,
		Decisions: []syncproto.Decision{{What: "a", Why: "b", At: t0}},
		Files:     []syncproto.File{{Path: "a.go", Lines: "1-2", Why: "x"}},
		Todos:     []syncproto.Todo{{Text: "t", Done: true}},
	}
	c, err := s.ApplySnapshot(d, m, 7, snap, t0)
	if err != nil {
		t.Fatal(err)
	}
	if c.Dev.WhereStopped != "no handler" || c.Dev.Branch != "feat/x" || !c.Dev.HandoffIncomplete || *c.Dev.CostUSD != 1.5 ||
		len(c.Dev.Decisions) != 1 || c.Dev.Decisions[0].What != "a" || len(c.Dev.Files) != 1 || !c.Dev.Todos[0].Done || c.Dev.Sessions == nil {
		t.Fatalf("dev = %+v", c.Dev)
	}
}

func contaCards(t *testing.T, s *Store) int {
	t.Helper()
	var n int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM cards`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Login de novo (dispositivo novo do mesmo membro, o antigo revogado): o
// retrato traz a chave conhecida e o dispositivo novo assume o card.
func TestApplySnapshot_DispositivoNovoAssumeCard(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d1 := dispositivo(t, s, m, "a")
	snap := retrato(p, domain.Backlog)
	snap.Questions = []syncproto.Question{{LocalID: 1, Text: "Qual tela?"}}
	c, err := s.ApplySnapshot(d1, m, 7, snap, t0)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeDevice(d1.ID, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	d2 := dispositivo(t, s, m, "b")
	at := t0.Add(time.Hour)
	snap2 := retrato(p, domain.EmAndamento)
	snap2.Title, snap2.Goal, snap2.DoneWhen = campo("Login", t0), nil, nil
	snap2.TeamKey = c.Key
	snap2.Questions = []syncproto.Question{{LocalID: 1, Text: "Qual tela?", Answer: "A de login"}}
	got, err := s.ApplySnapshot(d2, m, 7, snap2, at)
	if err != nil {
		t.Fatal(err)
	}
	if got.Key != c.Key || got.ID != c.ID || !got.Synced || got.Column != domain.EmAndamento || contaCards(t, s) != 1 {
		t.Fatalf("card = %+v (cards=%d)", got, contaCards(t, s))
	}
	var owner, local int64
	s.DB.QueryRow(`SELECT owner_device_id, local_card_id FROM cards WHERE id = ?`, c.ID).Scan(&owner, &local)
	if owner != d2.ID || local != 7 {
		t.Fatalf("dono = %d/%d", owner, local)
	}
	var nq int
	var ans string
	s.DB.QueryRow(`SELECT COUNT(*), MAX(answer) FROM questions WHERE card_id = ?`, c.ID).Scan(&nq, &ans)
	if nq != 1 || ans != "A de login" {
		t.Fatalf("perguntas = %d %q", nq, ans)
	}
	// os envios seguintes acham o card pelo par novo
	snap2.TeamKey = ""
	snap2.Title = campo("Login 2", at)
	if got, err = s.ApplySnapshot(d2, m, 7, snap2, at); err != nil || got.Title.Value != "Login 2" || contaCards(t, s) != 1 {
		t.Fatalf("depois = %+v %v", got.Title, err)
	}
}

func TestApplySnapshot_ChaveDeOutroDispositivoRecusada(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d1 := dispositivo(t, s, m, "a")
	c, err := s.ApplySnapshot(d1, m, 7, retrato(p, domain.Backlog), t0)
	if err != nil {
		t.Fatal(err)
	}
	outro, _ := s.CreateMember("bia@x.com", "Bia", "membro", "h", t0)
	dOutro := dispositivo(t, s, outro, "c")
	cOutro, err := s.ApplySnapshot(dOutro, outro, 7, retrato(p, domain.Backlog), t0)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeDevice(dOutro.ID, t0); err != nil {
		t.Fatal(err)
	}
	d2 := dispositivo(t, s, m, "b")
	for nome, key := range map[string]string{
		"dono ainda ativo": c.Key, "outro membro": cOutro.Key, "chave desconhecida": "PRD-99",
	} {
		snap := retrato(p, domain.Backlog)
		snap.TeamKey = key
		_, err := s.ApplySnapshot(d2, m, 7, snap, t0.Add(time.Hour))
		if !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), key) {
			t.Errorf("%s: err = %v", nome, err)
		}
	}
	if n := contaCards(t, s); n != 2 {
		t.Fatalf("cards = %d (duplicou)", n)
	}
	var n int
	s.DB.QueryRow(`SELECT n FROM key_counter`).Scan(&n)
	if n != 2 {
		t.Fatalf("contador = %d", n)
	}
}

// Relógio adiantado no dispositivo não ganha sempre: a data vale no máximo agora.
func TestApplySnapshot_DataDoFuturoViraAgora(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	snap := retrato(p, domain.Backlog)
	snap.Title = campo("Login", t0.Add(24*time.Hour))
	c, err := s.ApplySnapshot(d, m, 7, snap, t0)
	if err != nil || !c.Title.UpdatedAt.Equal(t0) {
		t.Fatalf("data do título = %v %v", c.Title.UpdatedAt, err)
	}
	web, _ := s.CreateMember("bia@x.com", "Bia", "membro", "h", t0)
	if _, _, err := s.PatchCard(c.Key, CardPatch{Title: ptr("Do PM")}, web.ID, "web", t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	snap.Title = campo("Do futuro", t0.Add(48*time.Hour))
	got, err := s.ApplySnapshot(d, m, 7, snap, t0.Add(30*time.Minute))
	if err != nil || got.Title.Value != "Do PM" {
		t.Fatalf("futuro venceu: %+v %v", got.Title, err)
	}
}

// Card criado pelo dev já nasce com ele de responsável: o PM pode reatribuir.
func TestApplySnapshot_CardDoDevNasceComResponsavel(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	at := t0.Add(time.Hour)
	c, err := s.ApplySnapshot(d, m, 7, retrato(p, domain.Backlog), at)
	if err != nil {
		t.Fatal(err)
	}
	if c.AssigneeID == nil || *c.AssigneeID != m.ID || c.AssignedBy == nil || *c.AssignedBy != m.ID || c.AssignedAt == nil || !c.AssignedAt.Equal(at) {
		t.Fatalf("responsável = %v %v %v", c.AssigneeID, c.AssignedBy, c.AssignedAt)
	}
}

// Revogar, remover o membro ou o próprio logout param a sincronização dos
// cards do dispositivo: deixam de aparecer sincronizados e ao vivo.
func TestFimDoDispositivo_ParaSincronizacao(t *testing.T) {
	for _, caso := range []string{"revogar", "remover membro"} {
		t.Run(caso, func(t *testing.T) {
			s := novo(t)
			admin, p := base(t, s)
			m, _ := s.CreateMember("bia@x.com", "Bia", "membro", "h", t0)
			d := dispositivo(t, s, m, "a")
			snap := retrato(p, domain.EmAndamento)
			snap.Live = true
			c, err := s.ApplySnapshot(d, m, 7, snap, t0)
			if err != nil || !c.Live {
				t.Fatalf("card = %+v %v", c, err)
			}
			at := t0.Add(time.Hour)
			if caso == "revogar" {
				err = s.RevokeDevice(d.ID, at)
			} else {
				err = s.RemoveMember(m.ID, admin.ID, "web", at)
			}
			if err != nil {
				t.Fatal(err)
			}
			got, _ := s.Card(c.Key)
			if got.Synced || got.Live || got.SyncStoppedAt == nil || !got.SyncStoppedAt.Equal(at) {
				t.Fatalf("card = synced %v live %v parado %v", got.Synced, got.Live, got.SyncStoppedAt)
			}
			// revogar de novo não mexe na data
			if err := s.RevokeDevice(d.ID, at.Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
			if got, _ = s.Card(c.Key); !got.SyncStoppedAt.Equal(at) {
				t.Fatalf("data mudou: %v", got.SyncStoppedAt)
			}
		})
	}
}

func TestStopSync_DesligaAoVivo(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	snap := retrato(p, domain.EmAndamento)
	snap.Live = true
	c, _ := s.ApplySnapshot(d, m, 7, snap, t0)
	if err := s.StopSync(d.ID, p.ID, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Card(c.Key); got.Live {
		t.Fatal("continua ao vivo")
	}
}

// reatribui passa o card ao responsável novo (nil: sem responsável), como o PM.
func reatribui(t *testing.T, s *Store, key string, novo *int64, by int64, at time.Time) {
	t.Helper()
	if _, _, err := s.PatchCard(key, CardPatch{AssigneeID: &novo}, by, "web", at); err != nil {
		t.Fatal(err)
	}
}

func TestAdoptCard_RecusaReatribuidoOuCancelado(t *testing.T) {
	msg := func(key string) string {
		return "o card " + key + " foi reatribuído ou cancelado no servidor do time"
	}
	preparar := func(t *testing.T) (*Store, Member, Project, Card, Member) {
		s := novo(t)
		m, p := base(t, s)
		outro, _ := s.CreateMember("bia@x.com", "Bia", "membro", "h", t0)
		d1 := dispositivo(t, s, m, "a")
		c, err := s.ApplySnapshot(d1, m, 7, retrato(p, domain.Backlog), t0)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.RevokeDevice(d1.ID, t0.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		return s, m, p, c, outro
	}
	t.Run("reatribuido", func(t *testing.T) {
		s, m, p, c, outro := preparar(t)
		reatribui(t, s, c.Key, &outro.ID, m.ID, t0.Add(2*time.Minute))
		d2 := dispositivo(t, s, m, "b")
		snap := retrato(p, domain.Backlog)
		snap.TeamKey = c.Key
		_, err := s.ApplySnapshot(d2, m, 7, snap, t0.Add(time.Hour))
		if !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), msg(c.Key)) {
			t.Fatalf("err = %v", err)
		}
		got, _ := s.Card(c.Key)
		if got.AssigneeID == nil || *got.AssigneeID != outro.ID {
			t.Fatalf("responsável = %v", got.AssigneeID)
		}
	})
	t.Run("cancelado", func(t *testing.T) {
		s, m, p, c, _ := preparar(t)
		if _, err := s.Cancel(c.Key, m.ID, "web", t0.Add(2*time.Minute)); err != nil {
			t.Fatal(err)
		}
		d2 := dispositivo(t, s, m, "b")
		snap := retrato(p, domain.Backlog)
		snap.TeamKey = c.Key
		_, err := s.ApplySnapshot(d2, m, 7, snap, t0.Add(time.Hour))
		if !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), msg(c.Key)) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("sem responsavel", func(t *testing.T) {
		s, m, p, c, _ := preparar(t)
		reatribui(t, s, c.Key, nil, m.ID, t0.Add(2*time.Minute))
		d2 := dispositivo(t, s, m, "b")
		snap := retrato(p, domain.Backlog)
		snap.TeamKey = c.Key
		got, err := s.ApplySnapshot(d2, m, 7, snap, t0.Add(time.Hour))
		if err != nil || got.ID != c.ID || !got.Synced {
			t.Fatalf("card = %+v %v", got, err)
		}
	})
}

func TestApplySnapshot_RelinkDepoisDeReatribuirRecusa(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	outro, _ := s.CreateMember("bia@x.com", "Bia", "membro", "h", t0)
	d := dispositivo(t, s, m, "a")
	c, _ := s.ApplySnapshot(d, m, 7, retrato(p, domain.Backlog), t0)
	if err := s.StopSync(d.ID, p.ID, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	reatribui(t, s, c.Key, &outro.ID, m.ID, t0.Add(2*time.Hour))
	_, err := s.ApplySnapshot(d, m, 7, retrato(p, domain.Backlog), t0.Add(3*time.Hour))
	if !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), "o card "+c.Key+" foi reatribuído ou cancelado no servidor do time") {
		t.Fatalf("err = %v", err)
	}
	got, _ := s.Card(c.Key)
	if got.Synced || got.AssigneeID == nil || *got.AssigneeID != outro.ID {
		t.Fatalf("card = %+v", got)
	}
}

func TestApplySnapshot_GravaChaveLocal(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	c, err := s.ApplySnapshot(d, m, 7, retrato(p, domain.Backlog), t0)
	if err != nil || c.LocalKey != "NAC-1" {
		t.Fatalf("chave local = %q %v", c.LocalKey, err)
	}
	// A chave local vale a cada envio.
	snap := retrato(p, domain.Backlog)
	snap.LocalKey = "NAC-9"
	c, err = s.ApplySnapshot(d, m, 7, snap, t0.Add(time.Minute))
	if err != nil || c.LocalKey != "NAC-9" {
		t.Fatalf("chave local = %q %v", c.LocalKey, err)
	}
	got, _ := s.Card(c.Key)
	if got.LocalKey != "NAC-9" {
		t.Fatalf("chave local lida = %q", got.LocalKey)
	}
}

func TestApplySnapshot_PerguntaParaProdutoComHora(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	at := t0.Add(time.Hour)
	perguntou, respondeu := at.Add(-30*time.Minute), at.Add(-10*time.Minute)
	snap := retrato(p, domain.Pausado)
	snap.Questions = []syncproto.Question{
		{LocalID: 1, Text: "Qual regra?", AddressedTo: "product", AskedAt: &perguntou},
		{LocalID: 2, Text: "Do dev?"},
		{LocalID: 3, Text: "Já respondida?", AddressedTo: "product", AskedAt: &perguntou, Answer: "sim", AnsweredAt: &respondeu},
	}
	c, err := s.ApplySnapshot(d, m, 7, snap, at)
	if err != nil {
		t.Fatal(err)
	}
	qs, _ := s.Questions(c.ID)
	if len(qs) != 3 {
		t.Fatalf("perguntas = %+v", qs)
	}
	if qs[0].AddressedTo != "product" || qs[0].AskedAt == nil || !qs[0].AskedAt.Equal(perguntou) || !qs[0].CreatedAt.Equal(at) {
		t.Fatalf("pergunta para produto = %+v", qs[0])
	}
	// Sem hora local: vale a hora de chegada.
	if qs[1].AddressedTo != "dev" || qs[1].AskedAt == nil || !qs[1].AskedAt.Equal(at) {
		t.Fatalf("pergunta do dev = %+v", qs[1])
	}
	if qs[2].AnsweredAt == nil || !qs[2].AnsweredAt.Equal(respondeu) {
		t.Fatalf("pergunta respondida = %+v", qs[2])
	}
	// A resposta que chega depois grava a hora local; addressed_to não muda.
	resp := at.Add(5 * time.Minute)
	snap.Questions[0].Answer, snap.Questions[0].AnsweredAt = "Regra A", &resp
	snap.Questions[1].AddressedTo = "product"
	if _, err := s.ApplySnapshot(d, m, 7, snap, at.Add(20*time.Minute)); err != nil {
		t.Fatal(err)
	}
	qs, _ = s.Questions(c.ID)
	if qs[0].Answer != "Regra A" || qs[0].AnsweredAt == nil || !qs[0].AnsweredAt.Equal(resp) {
		t.Fatalf("resposta = %+v", qs[0])
	}
	if qs[1].AddressedTo != "dev" {
		t.Fatalf("addressed_to mudou: %+v", qs[1])
	}
}

func TestApplySnapshot_RelogioAdiantadoLimitado(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	c, err := s.ApplySnapshot(d, m, 7, retrato(p, domain.Backlog), t0)
	if err != nil {
		t.Fatal(err)
	}
	at := t0.Add(time.Hour)
	futuro := at.Add(time.Hour)
	snap := retrato(p, domain.EmAndamento)
	snap.ColumnAt = &futuro
	snap.Questions = []syncproto.Question{
		{LocalID: 1, Text: "Nova?", AskedAt: &futuro, Answer: "sim", AnsweredAt: &futuro},
		{LocalID: 2, Text: "Antes?"},
	}
	if _, err := s.ApplySnapshot(d, m, 7, snap, at); err != nil {
		t.Fatal(err)
	}
	qs, _ := s.Questions(c.ID)
	if !qs[0].AskedAt.Equal(at) || !qs[0].AnsweredAt.Equal(at) {
		t.Fatalf("hora do futuro = %+v", qs[0])
	}
	ch, _ := s.Changes(c.ID)
	if len(ch) == 0 || ch[len(ch)-1].Field != "column" || !ch[len(ch)-1].At.Equal(at) {
		t.Fatalf("mudança de coluna = %+v", ch)
	}
	// A resposta nunca fica antes da pergunta: a pergunta 2 foi gravada em
	// `at` e a resposta chega com hora local de antes disso.
	antes := t0
	snap.ColumnAt = nil
	snap.Questions[1].Answer, snap.Questions[1].AnsweredAt = "não", &antes
	if _, err := s.ApplySnapshot(d, m, 7, snap, at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	qs, _ = s.Questions(c.ID)
	if qs[1].AnsweredAt == nil || !qs[1].AnsweredAt.Equal(at) {
		t.Fatalf("resposta antes da pergunta = %+v", qs[1])
	}
	// Na pergunta nova também.
	perguntou := at
	snap.Questions = append(snap.Questions, syncproto.Question{LocalID: 3, Text: "Nova 2?", AskedAt: &perguntou, Answer: "x", AnsweredAt: &antes})
	if _, err := s.ApplySnapshot(d, m, 7, snap, at.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	qs, _ = s.Questions(c.ID)
	if qs[2].AnsweredAt == nil || !qs[2].AnsweredAt.Equal(perguntou) {
		t.Fatalf("resposta antes da pergunta nova = %+v", qs[2])
	}
}

func TestApplySnapshot_ColunaComHoraLocal(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	c, err := s.ApplySnapshot(d, m, 7, retrato(p, domain.Backlog), t0)
	if err != nil {
		t.Fatal(err)
	}
	at := t0.Add(time.Hour)
	entrou := at.Add(-10 * time.Minute)
	snap := retrato(p, domain.EmAndamento)
	snap.ColumnAt = &entrou
	if _, err := s.ApplySnapshot(d, m, 7, snap, at); err != nil {
		t.Fatal(err)
	}
	ch, _ := s.Changes(c.ID)
	var col *Change
	for i := range ch {
		if ch[i].Field == "column" {
			col = &ch[i]
		}
	}
	if col == nil || col.Old != "backlog" || col.New != "em_andamento" || col.Origin != "sync" || !col.At.Equal(entrou) {
		t.Fatalf("mudança de coluna = %+v", ch)
	}
}

func TestApplySnapshot_AtividadePlanoEOndeParei(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	c, err := s.ApplySnapshot(d, m, 7, retrato(p, domain.EmAndamento), t0)
	if err != nil {
		t.Fatal(err)
	}
	tarefas := func(status ...string) []syncproto.PlanTask {
		out := []syncproto.PlanTask{}
		for i, st := range status {
			out = append(out, syncproto.PlanTask{N: i + 1, Title: "t", Status: st})
		}
		return out
	}
	filtra := func(field string) []Change {
		ch, _ := s.Changes(c.ID)
		out := []Change{}
		for _, x := range ch {
			if x.Field == field {
				out = append(out, x)
			}
		}
		return out
	}
	// 1. Plano de 0 para 4 tarefas.
	snap := retrato(p, domain.EmAndamento)
	snap.Dev.Plan = &syncproto.Plan{Done: 0, Total: 4, Risk: "medio", Tasks: tarefas("a_fazer", "a_fazer", "a_fazer", "a_fazer")}
	at1 := t0.Add(time.Hour)
	if _, err := s.ApplySnapshot(d, m, 7, snap, at1); err != nil {
		t.Fatal(err)
	}
	pl := filtra("plan")
	if len(pl) != 1 || pl[0].Old != "0 tarefas" || pl[0].New != "4 tarefas" || pl[0].Origin != "sync" || !pl[0].At.Equal(at1) {
		t.Fatalf("plano = %+v", pl)
	}
	// 2. Mesmo total, status diferente: nada novo.
	snap.Dev.Plan = &syncproto.Plan{Done: 1, Total: 4, Risk: "medio", Tasks: tarefas("concluida", "em_andamento", "em_revisao", "a_fazer")}
	if _, err := s.ApplySnapshot(d, m, 7, snap, at1.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if pl := filtra("plan"); len(pl) != 1 {
		t.Fatalf("plano com o mesmo total gravou: %+v", pl)
	}
	if ws := filtra("where_stopped"); len(ws) != 0 {
		t.Fatalf("onde parei sem mudança gravou: %+v", ws)
	}
	// 3. Onde parei novo, com hora local; o texto vai cortado em 200 runes.
	parou := at1.Add(time.Minute)
	longo := strings.Repeat("é", 250)
	snap.Dev.WhereStopped, snap.Dev.WhereStoppedAt = longo, &parou
	if _, err := s.ApplySnapshot(d, m, 7, snap, at1.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	ws := filtra("where_stopped")
	if len(ws) != 1 || ws[0].Old != "" || ws[0].New != strings.Repeat("é", 200) || ws[0].Origin != "sync" || !ws[0].At.Equal(parou) {
		t.Fatalf("onde parei = %+v", ws)
	}
	if pl := filtra("plan"); len(pl) != 1 {
		t.Fatalf("plano = %+v", pl)
	}
	got, _ := s.Card(c.Key)
	if got.Dev.WhereStopped != longo {
		t.Fatal("onde parei completo não ficou no card")
	}
	// 4. Hora local do onde parei no futuro vira a hora de chegada.
	at4 := at1.Add(3 * time.Minute)
	futuro := at4.Add(time.Hour)
	snap.Dev.WhereStopped, snap.Dev.WhereStoppedAt = "outro ponto", &futuro
	if _, err := s.ApplySnapshot(d, m, 7, snap, at4); err != nil {
		t.Fatal(err)
	}
	ws = filtra("where_stopped")
	if len(ws) != 2 || ws[1].New != "outro ponto" || !ws[1].At.Equal(at4) {
		t.Fatalf("onde parei do futuro = %+v", ws)
	}
}

func TestApplySnapshot_PlanoInvalido(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	tarefa := []syncproto.PlanTask{{N: 1, Title: "t", Status: "a_fazer"}}
	negativo := int64(-1)
	casos := map[string]func(*syncproto.Snapshot){
		"feitas acima do total": func(x *syncproto.Snapshot) {
			x.Dev.Plan = &syncproto.Plan{Done: 2, Total: 1, Tasks: tarefa}
		},
		"risco fora da lista": func(x *syncproto.Snapshot) {
			x.Dev.Plan = &syncproto.Plan{Total: 1, Risk: "enorme", Tasks: tarefa}
		},
		"total diferente das tarefas": func(x *syncproto.Snapshot) {
			x.Dev.Plan = &syncproto.Plan{Total: 2, Tasks: tarefa}
		},
		"status fora da lista": func(x *syncproto.Snapshot) {
			x.Dev.Plan = &syncproto.Plan{Total: 1, Tasks: []syncproto.PlanTask{{N: 1, Title: "t", Status: "feito"}}}
		},
		"título longo": func(x *syncproto.Snapshot) {
			x.Dev.Plan = &syncproto.Plan{Total: 1, Tasks: []syncproto.PlanTask{{N: 1, Title: strings.Repeat("é", 201), Status: "a_fazer"}}}
		},
		"tarefas demais": func(x *syncproto.Snapshot) {
			x.Dev.Plan = &syncproto.Plan{Total: 201, Tasks: make([]syncproto.PlanTask, 201)}
		},
		"tempo ativo negativo": func(x *syncproto.Snapshot) {
			x.Dev.Sessions = []syncproto.Session{{Agent: "claude", ActiveS: &negativo}}
		},
	}
	for nome, muda := range casos {
		snap := retrato(p, domain.EmAndamento)
		muda(&snap)
		if _, err := s.ApplySnapshot(d, m, 7, snap, t0); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v", nome, err)
		}
	}
	// O dev corta a lista em MaxPlanTasks, mas o total conta todas.
	cheia := make([]syncproto.PlanTask, syncproto.MaxPlanTasks)
	for i := range cheia {
		cheia[i] = syncproto.PlanTask{N: i + 1, Title: "t", Status: "a_fazer"}
	}
	snap := retrato(p, domain.EmAndamento)
	snap.Dev.Plan = &syncproto.Plan{Done: 3, Total: syncproto.MaxPlanTasks + 50, Risk: "alto", Tasks: cheia}
	if _, err := s.ApplySnapshot(d, m, 7, snap, t0); err != nil {
		t.Fatalf("plano cortado = %v", err)
	}
}

// moveID devolve o ServerMoveID que desce para o dispositivo dono do card.
func moveID(t *testing.T, s *Store, d Device, m Member, key string) int64 {
	t.Helper()
	cs, err := s.CardsForDevice(d, m, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cs {
		if c.Key == key {
			return c.ServerMoveID
		}
	}
	t.Fatalf("card %s não desceu", key)
	return 0
}

func visto(id int64) *int64 { return &id }

// O dev moveu o card sem ter visto a aprovação (antes ou depois dela): a
// aprovação fica até o dispositivo confirmar que a aplicou.
func TestApplySnapshot_AprovacaoVenceMovimentoNaoVisto(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	c, _ := s.ApplySnapshot(d, m, 7, retrato(p, domain.Revisao), t0)
	if _, err := s.Approve(c.Key, m.ID, "web", t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	id := moveID(t, s, d, m, c.Key)
	if id == 0 {
		t.Fatal("aprovação sem ServerMoveID")
	}
	snap := retrato(p, domain.EmAndamento)
	snap.Title, snap.Goal, snap.DoneWhen = nil, nil, nil
	snap.ServerMoveSeen = visto(0)
	got, err := s.ApplySnapshot(d, m, 7, snap, t0.Add(2*time.Minute))
	if err != nil || got.Column != domain.Concluido {
		t.Fatalf("aprovação desfeita: coluna = %s %v", got.Column, err)
	}
	if mv := moveFrom(t, s, c.ID); mv != "revisao" {
		t.Fatalf("server_move_from = %q", mv)
	}
	if moveID(t, s, d, m, c.Key) != id {
		t.Fatal("o ServerMoveID mudou sem movimento novo")
	}
	// O dispositivo aplicou a aprovação e confirma: a marca sai.
	snap.Column = domain.Concluido
	snap.ServerMoveSeen = visto(id)
	got, err = s.ApplySnapshot(d, m, 7, snap, t0.Add(3*time.Minute))
	if err != nil || got.Column != domain.Concluido {
		t.Fatalf("coluna = %s %v", got.Column, err)
	}
	if mv := moveFrom(t, s, c.ID); mv != "" {
		t.Fatalf("server_move_from depois da confirmação = %q", mv)
	}
	if moveID(t, s, d, m, c.Key) != 0 {
		t.Fatal("ServerMoveID deveria sumir depois da confirmação")
	}
}

// Depois de ver a aprovação, mover o card é reabrir: vale, mesmo que a
// confirmação e a reabertura cheguem no mesmo retrato.
func TestApplySnapshot_ReaberturaDepoisDeVerAAprovacao(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	c, _ := s.ApplySnapshot(d, m, 7, retrato(p, domain.Revisao), t0)
	if _, err := s.Approve(c.Key, m.ID, "web", t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	snap := retrato(p, domain.EmAndamento)
	snap.Title, snap.Goal, snap.DoneWhen = nil, nil, nil
	snap.ServerMoveSeen = visto(moveID(t, s, d, m, c.Key))
	got, err := s.ApplySnapshot(d, m, 7, snap, t0.Add(2*time.Minute))
	if err != nil || got.Column != domain.EmAndamento {
		t.Fatalf("reabertura ignorada: coluna = %s %v", got.Column, err)
	}
	if mv := moveFrom(t, s, c.ID); mv != "" {
		t.Fatalf("server_move_from = %q", mv)
	}
}

// Devolver segue a mesma regra de aprovar, e uma confirmação de um movimento
// antigo não vale para o novo.
func TestApplySnapshot_DevolucaoVenceEConfirmacaoAntigaNaoVale(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	c, _ := s.ApplySnapshot(d, m, 7, retrato(p, domain.Revisao), t0)
	if _, err := s.Approve(c.Key, m.ID, "web", t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	primeiro := moveID(t, s, d, m, c.Key)
	snap := retrato(p, domain.Revisao)
	snap.Title, snap.Goal, snap.DoneWhen = nil, nil, nil
	snap.ServerMoveSeen = visto(primeiro)
	// Viu a aprovação e devolveu para revisão.
	if got, _ := s.ApplySnapshot(d, m, 7, snap, t0.Add(2*time.Minute)); got.Column != domain.Revisao {
		t.Fatalf("coluna = %s", got.Column)
	}
	if _, _, err := s.Return(c.Key, "por quê?", m.ID, "web", t0.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	segundo := moveID(t, s, d, m, c.Key)
	if segundo == 0 || segundo == primeiro {
		t.Fatalf("ServerMoveID da devolução = %d (aprovação = %d)", segundo, primeiro)
	}
	snap.Column = domain.EmAndamento // ainda confirma só o movimento antigo
	got, err := s.ApplySnapshot(d, m, 7, snap, t0.Add(4*time.Minute))
	if err != nil || got.Column != domain.Pausado {
		t.Fatalf("devolução desfeita: coluna = %s %v", got.Column, err)
	}
	if mv := moveFrom(t, s, c.ID); mv != "revisao" {
		t.Fatalf("server_move_from = %q", mv)
	}
}
