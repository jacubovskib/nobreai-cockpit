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
	dh := "dh-" + n
	if err := s.StartDeviceCode(dh, "BCDF-GHJK", n, t0, t0.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := s.ApproveDeviceCode("BCDF-GHJK", m.ID, t0); err != nil {
		t.Fatal(err)
	}
	d, _, err := s.ExchangeDeviceCode(dh, "tk-"+n, t0)
	if err != nil {
		t.Fatal(err)
	}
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
	if c.ProjectID != p.ID {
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
	w, _ := s.CreateCard(NewCard{ProjectID: p.ID, Title: "W"}, m.ID, "web", t0)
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
