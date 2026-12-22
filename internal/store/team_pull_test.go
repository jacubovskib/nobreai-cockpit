package store

import (
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

func TestApplyRemoteCard_CriaNovoSemPingPongEIdempotente(t *testing.T) {
	s := newTestStore(t)
	p, err := s.CreateProject("App", "/tmp/app")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.LinkTeamProject(TeamLink{ProjectID: p.ID, TeamProjectID: 10, TeamProjectName: "App"}, false); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	me := int64(2)
	pts := 5.0
	rc := syncproto.RemoteCard{
		Key: "PRD-10", ProjectID: 10,
		Title:        syncproto.ProductField{Value: "Exportar relatório", At: now},
		Goal:         syncproto.ProductField{Value: "Gerar CSV", At: now},
		DoneWhen:     syncproto.ProductField{Value: "", At: now},
		Column:       domain.Backlog,
		Type:         "historia",
		Priority:     "alta",
		Points:       &pts,
		Labels:       []string{"backend", "csv"},
		AssigneeID:   &me,
		AssigneeName: "Ana Dev",
		IsItem:       true,
		Criteria: []syncproto.RemoteCriterion{
			{Pos: 1, Text: "Colunas em UTF-8"},
			{Pos: 2, Text: "Testes passam", CheckedAt: &now},
		},
		Questions: []syncproto.RemoteQuestion{
			{ServerID: 77, Text: "Qual separador usar?", AddressedTo: "dev", AskedBySide: "product", AskedAt: &now},
		},
	}

	changed, id, err := s.ApplyRemoteCard(p.ID, rc, me, 9, now)
	if err != nil || !changed || id <= 0 {
		t.Fatalf("ApplyRemoteCard = (%v, %d, %v)", changed, id, err)
	}

	c, err := s.GetCardByID(id)
	if err != nil {
		t.Fatal(err)
	}
	if c.Title != "Exportar relatório" || c.Goal != "Gerar CSV" || c.Assignee != "Ana Dev" || c.Type != domain.TypeHistoria || c.Priority != domain.PrioAlta || c.Points == nil || *c.Points != 5 {
		t.Fatalf("card criado inesperado: %+v", c)
	}
	wantDone := "- [ ] Colunas em UTF-8\n- [x] Testes passam"
	if c.DoneWhen != wantDone {
		t.Fatalf("done_when = %q, quero %q", c.DoneWhen, wantDone)
	}
	ct, err := s.CardContent(id)
	if err != nil || len(ct.Questions) != 1 || ct.Questions[0].ServerQuestionID != 77 || ct.Questions[0].Text != "Qual separador usar?" {
		t.Fatalf("questions = %+v err=%v", ct.Questions, err)
	}
	// Não pode ter entrado na team_outbox (evita ping-pong).
	due, err := s.DueOutbox(now.Add(time.Hour), 0, 10)
	if err != nil || len(due) != 0 {
		t.Fatalf("outbox deveria estar vazia, veio %+v err=%v", due, err)
	}
	// Chave do time gravada corretamente.
	tc, err := s.TeamCard(id)
	if err != nil || tc.TeamKey != "PRD-10" || tc.SentTitle == nil || *tc.SentTitle != "Exportar relatório" {
		t.Fatalf("team_cards = %+v err=%v", tc, err)
	}

	// Segunda chamada idêntica é no-op (changed=false) e não duplica card nem pergunta.
	changed2, id2, err := s.ApplyRemoteCard(p.ID, rc, me, 9, now.Add(time.Minute))
	if err != nil || changed2 || id2 != id {
		t.Fatalf("segunda chamada = (%v, %d, %v)", changed2, id2, err)
	}
	ct2, _ := s.CardContent(id)
	if len(ct2.Questions) != 1 {
		t.Fatalf("duplicou pergunta: %+v", ct2.Questions)
	}
}

func TestApplyRemoteCard_AtualizaEscopoColunaERespostaDeProduto(t *testing.T) {
	s := newTestStore(t)
	p, _ := s.CreateProject("App", "/tmp/app")
	if _, err := s.LinkTeamProject(TeamLink{ProjectID: p.ID, TeamProjectID: 10, TeamProjectName: "App"}, false); err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	c, err := s.CreateCard(domain.Card{ProjectID: p.ID, Title: "Login", Goal: "Base", DoneWhen: "Testes", Column: domain.Revisao})
	if err != nil {
		t.Fatal(err)
	}
	q, err := s.AddQuestion(domain.Question{CardID: c.ID, Text: "Inclui login social?", AddressedTo: "product", AskedAt: t0})
	if err != nil {
		t.Fatal(err)
	}
	// Simula que o card já foi enviado ao servidor como PRD-5 (outbox vazia).
	stTitle, stGoal, stDone := "Login", "Base", "Testes"
	if err := s.MarkPushed(c.ID, 1, "PRD-5", TeamCardState{
		SentTitle: &stTitle, SentGoal: &stGoal, SentDoneWhen: &stDone,
	}, t0); err != nil {
		t.Fatal(err)
	}
	// Garante outbox limpa (perguntas adicionadas antes podem ter subido rev).
	if _, err := s.DB.Exec(`DELETE FROM team_outbox WHERE card_id = ?`, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`UPDATE team_cards SET title_at = ?, goal_at = ?, done_when_at = ? WHERE card_id = ?`,
		fmtTime(t0), fmtTime(t0), fmtTime(t0), c.ID); err != nil {
		t.Fatal(err)
	}

	// Produto edita título, devolve de revisao -> pausado (server_move_from = revisao) e responde a pergunta!
	t1 := t0.Add(10 * time.Minute)
	me := int64(2)
	devID := int64(9)
	localQID := q.ID
	rc := syncproto.RemoteCard{
		Key: "PRD-5", ProjectID: 10,
		Title:          syncproto.ProductField{Value: "Login OAuth + Senha", At: t1},
		Goal:           syncproto.ProductField{Value: "Base", At: t0},
		DoneWhen:       syncproto.ProductField{Value: "Testes", At: t0},
		Column:         domain.Pausado,
		ServerMoveFrom: "revisao",
		Type:           "tarefa",
		Priority:       "media",
		AssigneeID:     &me,
		OwnerDeviceID:  &devID,
		LocalCardID:    &c.ID,
		Questions: []syncproto.RemoteQuestion{{
			ServerID: 500, LocalID: &localQID, Text: q.Text,
			AddressedTo: "product", AskedBySide: "dev", AskedAt: &t0,
			Answer: "Não, só e-mail e senha agora.", AnsweredAt: &t1,
		}},
	}

	changed, gotID, err := s.ApplyRemoteCard(p.ID, rc, me, devID, t1)
	if err != nil || !changed || gotID != c.ID {
		t.Fatalf("ApplyRemoteCard = (%v, %d, %v)", changed, gotID, err)
	}
	updated, _ := s.GetCardByID(c.ID)
	if updated.Title != "Login OAuth + Senha" || updated.Column != domain.Pausado {
		t.Fatalf("card atualizado inesperado: %+v", updated)
	}
	ct, _ := s.CardContent(c.ID)
	if len(ct.Questions) != 1 || ct.Questions[0].Answer != "Não, só e-mail e senha agora." || ct.Questions[0].ServerQuestionID != 500 {
		t.Fatalf("pergunta não recebeu resposta do produto: %+v", ct.Questions)
	}
	// Ainda sem ping-pong na outbox.
	due, _ := s.DueOutbox(t1.Add(time.Hour), 0, 10)
	if len(due) != 0 {
		t.Fatalf("outbox deveria continuar vazia, veio %+v", due)
	}
}

func TestApplyRemoteCard_IgnoraCanceladoOuDeOutroMembroParaCardNovo(t *testing.T) {
	s := newTestStore(t)
	p, _ := s.CreateProject("App", "/tmp/app")
	now := time.Now().UTC()
	outro := int64(99)
	me := int64(2)

	// De outro membro -> ignora.
	ch, _, err := s.ApplyRemoteCard(p.ID, syncproto.RemoteCard{
		Key: "PRD-1", ProjectID: 10, Title: syncproto.ProductField{Value: "X", At: now}, AssigneeID: &outro,
	}, me, 1, now)
	if err != nil || ch {
		t.Fatalf("deveria ignorar card de outro membro: ch=%v err=%v", ch, err)
	}
	// Cancelado -> ignora.
	ch, _, err = s.ApplyRemoteCard(p.ID, syncproto.RemoteCard{
		Key: "PRD-2", ProjectID: 10, Title: syncproto.ProductField{Value: "Y", At: now}, AssigneeID: &me, CanceledAt: &now,
	}, me, 1, now)
	if err != nil || ch {
		t.Fatalf("deveria ignorar card cancelado: ch=%v err=%v", ch, err)
	}
}

// cardNoTime cria um card ligado, já enviado como teamKey e sem nada na fila.
func cardNoTime(t *testing.T, s *Store, col domain.Column, teamKey string) (domain.Project, domain.Card) {
	t.Helper()
	p, _ := s.CreateProject("App", "/tmp/app")
	if _, err := s.LinkTeamProject(TeamLink{ProjectID: p.ID, TeamProjectID: 10, TeamProjectName: "App"}, false); err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateCard(domain.Card{ProjectID: p.ID, Title: "Login", Goal: "Base", DoneWhen: "Testes", Column: col})
	if err != nil {
		t.Fatal(err)
	}
	v := "x"
	if err := s.MarkPushed(c.ID, 1, teamKey, TeamCardState{SentTitle: &v, SentGoal: &v, SentDoneWhen: &v}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`DELETE FROM team_outbox WHERE card_id = ?`, c.ID); err != nil {
		t.Fatal(err)
	}
	return p, c
}

func naFila(t *testing.T, s *Store, cardID int64) bool {
	t.Helper()
	var n int
	if err := s.DB.QueryRow(`SELECT count(*) FROM team_outbox WHERE card_id = ?`, cardID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

func aprovado(key string, col domain.Column, moveID int64, at time.Time) syncproto.RemoteCard {
	me, dev := int64(2), int64(9)
	return syncproto.RemoteCard{
		Key: key, ProjectID: 10,
		Title:    syncproto.ProductField{Value: "Login", At: at},
		Goal:     syncproto.ProductField{Value: "Base", At: at},
		DoneWhen: syncproto.ProductField{Value: "Testes", At: at},
		Column:   col, ServerMoveFrom: "revisao", ServerMoveID: moveID,
		Type: "tarefa", Priority: "media", AssigneeID: &me, OwnerDeviceID: &dev,
	}
}

// O dev tirou o card de revisão sem ter visto a aprovação: a coluna do
// servidor vence, o card guarda que viu o movimento e a confirmação entra na
// fila, tenha ou não escrita local pendente.
func TestApplyRemoteCard_AprovacaoVenceMovimentoLocalNaoVisto(t *testing.T) {
	for _, pendente := range []bool{true, false} {
		s := newTestStore(t)
		p, c := cardNoTime(t, s, domain.Revisao, "PRD-5")
		t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
		if err := s.MoveCard(c.Key, domain.EmAndamento); err != nil {
			t.Fatal(err)
		}
		if !pendente {
			if _, err := s.DB.Exec(`DELETE FROM team_outbox WHERE card_id = ?`, c.ID); err != nil {
				t.Fatal(err)
			}
		}
		if _, _, err := s.ApplyRemoteCard(p.ID, aprovado("PRD-5", domain.Concluido, 41, t0), 2, 9, t0); err != nil {
			t.Fatal(err)
		}
		got, _ := s.GetCardByID(c.ID)
		if got.Column != domain.Concluido {
			t.Fatalf("pendente=%v: coluna = %s, quer concluido", pendente, got.Column)
		}
		st, err := s.TeamCard(c.ID)
		if err != nil || st.ServerMoveSeen != 41 {
			t.Fatalf("pendente=%v: ServerMoveSeen = %d err=%v", pendente, st.ServerMoveSeen, err)
		}
		if !naFila(t, s, c.ID) {
			t.Fatalf("pendente=%v: a confirmação não entrou na fila", pendente)
		}
	}
}

// Depois de aplicar a aprovação, o dev reabre antes do próximo envio: a
// descida seguinte, que ainda traz o mesmo movimento, não desfaz a reabertura.
func TestApplyRemoteCard_ReaberturaDepoisDeVerNaoEDesfeita(t *testing.T) {
	s := newTestStore(t)
	p, c := cardNoTime(t, s, domain.Revisao, "PRD-5")
	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	rc := aprovado("PRD-5", domain.Concluido, 41, t0)
	if _, _, err := s.ApplyRemoteCard(p.ID, rc, 2, 9, t0); err != nil {
		t.Fatal(err)
	}
	if err := s.MoveCard(c.Key, domain.EmAndamento); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ApplyRemoteCard(p.ID, rc, 2, 9, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetCardByID(c.ID); got.Column != domain.EmAndamento {
		t.Fatalf("reabertura desfeita: coluna = %s", got.Column)
	}
	// Um movimento novo do servidor (outro id) volta a valer.
	if _, _, err := s.ApplyRemoteCard(p.ID, aprovado("PRD-5", domain.Pausado, 57, t0), 2, 9, t0.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetCardByID(c.ID); got.Column != domain.Pausado {
		t.Fatalf("movimento novo ignorado: coluna = %s", got.Column)
	}
}

// Card que foi parar num projeto sem ligação ainda adota a coluna do servidor,
// mas não entra na fila: não há por onde confirmar.
func TestApplyRemoteCard_ConfirmacaoNaoEntraNaFilaSemLigacao(t *testing.T) {
	s := newTestStore(t)
	p, c := cardNoTime(t, s, domain.Revisao, "PRD-5")
	solto, err := s.CreateProject("Solto", "/tmp/solto")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`UPDATE cards SET project_id = ? WHERE id = ?`, solto.ID, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`DELETE FROM team_outbox WHERE card_id = ?`, c.ID); err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	if _, _, err := s.ApplyRemoteCard(p.ID, aprovado("PRD-5", domain.Concluido, 41, t0), 2, 9, t0); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetCardByID(c.ID); got.Column != domain.Concluido {
		t.Fatalf("coluna = %s", got.Column)
	}
	if naFila(t, s, c.ID) {
		t.Fatal("card de projeto sem ligação entrou na fila")
	}
}
