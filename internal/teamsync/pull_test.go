package teamsync

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/store"
	teamstore "github.com/nobretech/nobreai-cockpit/internal/team/store"
)

func TestSyncBidirecional_CicloCompletoProdutoEngenharia(t *testing.T) {
	te := newTeamEnv(t)
	pm, err := te.st.CreateMember("pm@x.com", "Ana PM", "admin", "h", time.Now())
	if err != nil {
		t.Fatal(err)
	}

	localSt, err := store.Open(filepath.Join(t.TempDir(), "cockpit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { localSt.Close() })
	lp, err := localSt.CreateProject("Loja", "/tmp/loja")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := localSt.LinkTeamProject(store.TeamLink{
		ProjectID: lp.ID, TeamProjectID: te.proj.ID, TeamProjectName: te.proj.Name,
	}, false); err != nil {
		t.Fatal(err)
	}

	cfgPath := filepath.Join(t.TempDir(), "team.json")
	var clock = time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	var changes []string
	sy := &Syncer{
		St: localSt, ConfigPath: cfgPath,
		Now:      func() time.Time { return clock },
		OnChange: func(kinds ...string) { changes = append(changes, kinds...) },
	}
	// Pareia dispositivo para te.member.
	cl := &Client{URL: te.srv.URL}
	ds, err := cl.StartDevice(context.Background(), "dev-box")
	if err != nil {
		t.Fatal(err)
	}
	if err := te.st.ApproveDeviceCode(ds.UserCode, te.member.ID, clock); err != nil {
		t.Fatal(err)
	}
	dt, pending, err := cl.PollDevice(context.Background(), ds.DeviceCode)
	if err != nil || pending || dt == nil {
		t.Fatalf("PollDevice = (%v, %v, %v)", dt, pending, err)
	}
	if err := SaveConfig(cfgPath, Config{URL: te.srv.URL, Token: dt.Token, DeviceID: dt.DeviceID, Member: dt.Member}); err != nil {
		t.Fatal(err)
	}

	// 1) Produto cria um card atribuído ao dev, com critérios e pergunta para o dev.
	cProd, err := te.st.CreateCard(teamstore.NewCard{
		ProjectID:  &te.proj.ID,
		Title:      "Checkout com Pix",
		Goal:       "Aceitar pagamento instantâneo",
		AssigneeID: &te.member.ID,
		Criteria:   []string{"Gerar QR Code", "Confirmar webhook"},
	}, pm.ID, "web", clock)
	if err != nil {
		t.Fatal(err)
	}
	qFromPM, err := te.st.AddQuestion(cProd.ID, pm.ID, "Precisa de sandbox do PSP?", "web", "product", "dev", clock.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}

	// 2) Tick do syncer baixa o card para o board local sem causar push de volta.
	clock = clock.Add(2 * time.Minute)
	sy.tick(context.Background())

	cards, err := localSt.ListCards(store.CardFilter{ProjectID: lp.ID})
	if err != nil || len(cards) != 1 {
		t.Fatalf("esperava 1 card baixado no local, veio %d err=%v", len(cards), err)
	}
	lc := cards[0]
	if lc.Title != "Checkout com Pix" || lc.Goal != "Aceitar pagamento instantâneo" || lc.Assignee != "Beto" {
		t.Fatalf("card baixado inesperado: %+v", lc)
	}
	if lc.DoneWhen != "- [ ] Gerar QR Code\n- [ ] Confirmar webhook" {
		t.Fatalf("critérios não formatados em done_when: %q", lc.DoneWhen)
	}
	ct, err := localSt.CardContent(lc.ID)
	if err != nil || len(ct.Questions) != 1 || ct.Questions[0].ServerQuestionID != qFromPM.ID {
		t.Fatalf("pergunta do produto não desceu: %+v err=%v", ct.Questions, err)
	}
	if hits := te.hit("PUT /api/sync/v1/cards/1"); hits != 0 {
		t.Fatalf("descida não deveria disparar PUT de volta (hits=%d)", hits)
	}

	// 3) Dev trabalha localmente: move para revisao, anota onde parei, responde à pergunta do PM e pergunta ao Produto.
	clock = clock.Add(5 * time.Minute)
	if err := localSt.MoveCard(lc.Key, domain.Revisao); err != nil {
		t.Fatal(err)
	}
	if err := localSt.SetWhereStopped(lc.ID, "QR Code e webhook prontos", clock); err != nil {
		t.Fatal(err)
	}
	if err := localSt.AnswerQuestion(ct.Questions[0].ID, "Sim, usamos o sandbox da Efí.", clock); err != nil {
		t.Fatal(err)
	}
	qToPM, err := localSt.AddQuestion(domain.Question{
		CardID: lc.ID, Text: "Timeout do QR Code é 15 min?", AddressedTo: "product", AskedAt: clock,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 4) Tick sobe o snapshot: adota o card no servidor sem 409 e sincroniza resposta + pergunta nova!
	clock = clock.Add(time.Minute)
	sy.tick(context.Background())

	srvCard, err := te.st.Card(cProd.Key)
	if err != nil {
		t.Fatal(err)
	}
	if srvCard.Column != domain.Revisao || srvCard.Dev.WhereStopped != "QR Code e webhook prontos" || !srvCard.Synced {
		t.Fatalf("servidor não recebeu adoção/trabalho do dev: %+v", srvCard)
	}
	srvQs, err := te.st.Questions(srvCard.ID)
	if err != nil || len(srvQs) != 2 {
		t.Fatalf("esperava 2 perguntas no servidor (sem duplicar), vieram %d: %+v", len(srvQs), srvQs)
	}
	if srvQs[0].ID != qFromPM.ID || srvQs[0].Answer != "Sim, usamos o sandbox da Efí." {
		t.Fatalf("resposta do dev à pergunta do PM não subiu: %+v", srvQs[0])
	}
	if srvQs[1].Text != qToPM.Text || srvQs[1].AddressedTo != "product" {
		t.Fatalf("pergunta do dev ao produto não subiu: %+v", srvQs[1])
	}

	// 5) Produto edita título, aprova (revisao -> concluido) e responde à pergunta do dev.
	clock = clock.Add(5 * time.Minute)
	newTitle := "Checkout com Pix v1"
	if _, _, err := te.st.PatchCard(cProd.Key, teamstore.CardPatch{Title: &newTitle}, pm.ID, "web", clock); err != nil {
		t.Fatal(err)
	}
	if _, err := te.st.Approve(cProd.Key, pm.ID, "web", clock); err != nil {
		t.Fatal(err)
	}
	if _, err := te.st.AnswerQuestion(srvQs[1].ID, pm.ID, "Sim, 15 minutos exatos.", "web", clock); err != nil {
		t.Fatal(err)
	}

	// 6) Tick baixa as atualizações do Produto para o Cockpit local sem gerar reenvio.
	putsBefore := te.hit("PUT /api/sync/v1/cards/1")
	clock = clock.Add(time.Minute)
	sy.tick(context.Background())

	lcAfter, err := localSt.GetCardByID(lc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if lcAfter.Title != "Checkout com Pix v1" || lcAfter.Column != domain.Concluido {
		t.Fatalf("atualizações do produto não voltaram ao local: %+v", lcAfter)
	}
	ctAfter, err := localSt.CardContent(lc.ID)
	if err != nil || len(ctAfter.Questions) != 2 {
		t.Fatalf("perguntas locais inesperadas: %+v err=%v", ctAfter.Questions, err)
	}
	if ctAfter.Questions[1].Answer != "Sim, 15 minutos exatos." {
		t.Fatalf("resposta do produto não voltou ao local: %+v", ctAfter.Questions[1])
	}
	// A aprovação aplicada sobe uma única vez como confirmação: o servidor
	// limpa a marca do movimento e nada mais é reenviado (zero ping-pong).
	for i := 0; i < 3; i++ {
		clock = clock.Add(time.Minute)
		sy.tick(context.Background())
	}
	if putsAfter := te.hit("PUT /api/sync/v1/cards/1"); putsAfter != putsBefore+1 {
		t.Fatalf("esperava só o envio da confirmação: PUTs foi de %d para %d", putsBefore, putsAfter)
	}
	var moveFrom string
	if err := te.st.DB.QueryRow(`SELECT server_move_from FROM cards WHERE key = ?`, cProd.Key).Scan(&moveFrom); err != nil || moveFrom != "" {
		t.Fatalf("o servidor não recebeu a confirmação: server_move_from=%q err=%v", moveFrom, err)
	}
	if srv, err := te.st.Card(cProd.Key); err != nil || srv.Column != domain.Concluido {
		t.Fatalf("a aprovação não se manteve: %+v %v", srv, err)
	}
	if got, _ := localSt.GetCardByID(lc.ID); got.Column != domain.Concluido {
		t.Fatalf("coluna local = %s", got.Column)
	}

	// 7) O dev reabre depois de ter visto a aprovação: a reabertura sobe e vale.
	if err := localSt.MoveCard(lc.Key, domain.EmAndamento); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		clock = clock.Add(time.Minute)
		sy.tick(context.Background())
	}
	if srv, err := te.st.Card(cProd.Key); err != nil || srv.Column != domain.EmAndamento {
		t.Fatalf("reabertura não subiu: %+v %v", srv, err)
	}
	if got, _ := localSt.GetCardByID(lc.ID); got.Column != domain.EmAndamento {
		t.Fatalf("reabertura desfeita no local: %s", got.Column)
	}

	// 8) Volta para revisão, o produto aprova e, antes de o Cockpit local saber,
	// o dev move o card: a aprovação vence nos dois lados.
	if err := localSt.MoveCard(lc.Key, domain.Revisao); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		clock = clock.Add(time.Minute)
		sy.tick(context.Background())
	}
	if _, err := te.st.Approve(cProd.Key, pm.ID, "web", clock); err != nil {
		t.Fatal(err)
	}
	if err := localSt.MoveCard(lc.Key, domain.Pausado); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		clock = clock.Add(time.Minute)
		sy.tick(context.Background())
	}
	if srv, err := te.st.Card(cProd.Key); err != nil || srv.Column != domain.Concluido {
		t.Fatalf("aprovação desfeita por movimento local não visto: %+v %v", srv, err)
	}
	if got, _ := localSt.GetCardByID(lc.ID); got.Column != domain.Concluido {
		t.Fatalf("o local não adotou a aprovação: %s", got.Column)
	}
	if err := te.st.DB.QueryRow(`SELECT server_move_from FROM cards WHERE key = ?`, cProd.Key).Scan(&moveFrom); err != nil || moveFrom != "" {
		t.Fatalf("confirmação da segunda aprovação não chegou: %q %v", moveFrom, err)
	}
}

// Card que já estava concluído quando o projeto foi ligado não sobe; reaberto,
// passa a existir no servidor do time.
func TestSync_CardConcluidoNaLigacaoSobeAoReabrir(t *testing.T) {
	te := newTeamEnv(t)
	localSt, err := store.Open(filepath.Join(t.TempDir(), "cockpit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { localSt.Close() })
	lp, err := localSt.CreateProject("Loja", "/tmp/loja")
	if err != nil {
		t.Fatal(err)
	}
	antigo, err := localSt.CreateCard(domain.Card{ProjectID: lp.ID, Title: "Antigo pronto", Column: domain.Concluido})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := localSt.LinkTeamProject(store.TeamLink{
		ProjectID: lp.ID, TeamProjectID: te.proj.ID, TeamProjectName: te.proj.Name,
	}, true); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(t.TempDir(), "team.json")
	clock := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	sy := &Syncer{St: localSt, ConfigPath: cfgPath, Now: func() time.Time { return clock }}
	cl := &Client{URL: te.srv.URL}
	ds, err := cl.StartDevice(context.Background(), "dev-box")
	if err != nil {
		t.Fatal(err)
	}
	if err := te.st.ApproveDeviceCode(ds.UserCode, te.member.ID, clock); err != nil {
		t.Fatal(err)
	}
	dt, pending, err := cl.PollDevice(context.Background(), ds.DeviceCode)
	if err != nil || pending || dt == nil {
		t.Fatalf("PollDevice = (%v, %v, %v)", dt, pending, err)
	}
	if err := SaveConfig(cfgPath, Config{URL: te.srv.URL, Token: dt.Token, DeviceID: dt.DeviceID, Member: dt.Member}); err != nil {
		t.Fatal(err)
	}
	noServidor := func() int {
		var n int
		if err := te.st.DB.QueryRow(`SELECT count(*) FROM cards WHERE title = 'Antigo pronto'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	sy.tick(context.Background())
	if n := noServidor(); n != 0 {
		t.Fatalf("card concluído na ligação subiu: %d", n)
	}
	if err := localSt.MoveCard(antigo.Key, domain.EmAndamento); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		clock = clock.Add(time.Minute)
		sy.tick(context.Background())
	}
	if n := noServidor(); n != 1 {
		t.Fatalf("card reaberto não subiu: %d no servidor", n)
	}
	var col string
	if err := te.st.DB.QueryRow(`SELECT col FROM cards WHERE title = 'Antigo pronto'`).Scan(&col); err != nil || col != string(domain.EmAndamento) {
		t.Fatalf("coluna no servidor = %q %v", col, err)
	}
}
