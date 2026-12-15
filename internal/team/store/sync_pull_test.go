package store

import (
	"errors"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

func TestCardsForDevice_FiltraAtribuidosEOwnerEProjetos(t *testing.T) {
	s := novo(t)
	pm, p1 := base(t, s)
	p2, err := s.CreateProject("App 2", "https://github.com/x/app2", t0)
	if err != nil {
		t.Fatal(err)
	}
	devMember, err := s.CreateMember("dev@ex", "Dev Ana", "membro", "h", t0)
	if err != nil {
		t.Fatal(err)
	}
	otherMember, err := s.CreateMember("outro@ex", "Outro", "membro", "h", t0)
	if err != nil {
		t.Fatal(err)
	}
	dev := dispositivo(t, s, devMember, "a")

	// 1) Card de produto atribuído ao dev no p1 -> deve descer.
	c1, err := s.CreateCard(NewCard{
		ProjectID: &p1.ID, Title: "Atribuído p1", Goal: "Obj 1",
		AssigneeID: &devMember.ID, Criteria: []string{"Crit A", "Crit B"},
	}, pm.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddQuestion(c1.ID, pm.ID, "Qual endpoint?", "web", "product", "dev", t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	// 2) Card de produto atribuído ao dev no p2 -> só desce se p2 estiver no filtro.
	if _, err := s.CreateCard(NewCard{
		ProjectID: &p2.ID, Title: "Atribuído p2", AssigneeID: &devMember.ID,
	}, pm.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	// 3) Card atribuído a outro membro no p1 -> NÃO deve descer.
	if _, err := s.CreateCard(NewCard{
		ProjectID: &p1.ID, Title: "Do outro", AssigneeID: &otherMember.ID,
	}, pm.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	// 4) Card sem responsável no p1 -> NÃO deve descer.
	if _, err := s.CreateCard(NewCard{
		ProjectID: &p1.ID, Title: "Sem dono",
	}, pm.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	// 5) Card atribuído ao dev mas cancelado -> NÃO deve descer.
	c5, err := s.CreateCard(NewCard{
		ProjectID: &p1.ID, Title: "Cancelado", AssigneeID: &devMember.ID,
	}, pm.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Cancel(c5.Key, pm.ID, "web", t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	// 6) Card que o dev subiu deste dispositivo, depois desatribuído -> DEVE descer (owner_device_id = dev.ID).
	snap := retrato(p1, domain.Revisao)
	snap.Questions = []syncproto.Question{{LocalID: 99, Text: "Pode subir?", AddressedTo: "product"}}
	c6, err := s.ApplySnapshot(dev, devMember, 7, snap, t0.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Approve(c6.Key, pm.ID, "web", t0.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	qs6, _ := s.Questions(c6.ID)
	if _, err := s.AnswerQuestion(qs6[0].ID, pm.ID, "Pode sim!", "web", t0.Add(4*time.Minute)); err != nil {
		t.Fatal(err)
	}

	got, err := s.CardsForDevice(dev, devMember, []int64{p1.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("esperava 2 cards em p1, vieram %d: %+v", len(got), got)
	}
	if got[0].Key != c1.Key || got[0].AssigneeName != "Dev Ana" || len(got[0].Criteria) != 2 || len(got[0].Questions) != 1 || got[0].Questions[0].LocalID != nil {
		t.Fatalf("c1 remoto inesperado: %+v", got[0])
	}
	if got[1].Key != c6.Key || got[1].Column != domain.Concluido || got[1].ServerMoveFrom != "revisao" || len(got[1].Questions) != 1 || got[1].Questions[0].LocalID == nil || *got[1].Questions[0].LocalID != 99 || got[1].Questions[0].Answer != "Pode sim!" {
		t.Fatalf("c6 remoto inesperado: %+v", got[1])
	}

	// Sem filtro de projeto traz p1 + p2 (3 cards).
	all, err := s.CardsForDevice(dev, devMember, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 {
		t.Fatalf("esperava 3 cards sem filtro, vieram %d", len(all))
	}
}

func TestApplySnapshot_AdotaCardNascidoNoProdutoERespondePergunta(t *testing.T) {
	s := novo(t)
	pm, p := base(t, s)
	devMember, _ := s.CreateMember("dev@ex", "Dev Ana", "membro", "h", t0)
	otherMember, _ := s.CreateMember("outro@ex", "Outro", "membro", "h", t0)
	dev := dispositivo(t, s, devMember, "a")
	otherDev := dispositivo(t, s, otherMember, "b")

	c, err := s.CreateCard(NewCard{
		ProjectID: &p.ID, Title: "Feature do produto", Goal: "Meta",
		AssigneeID: &devMember.ID, Criteria: []string{"Testes passam"},
	}, pm.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	qProd, err := s.AddQuestion(c.ID, pm.ID, "Precisa de migração?", "web", "product", "dev", t0.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}

	// Outro membro não pode adotar o card atribuído a devMember.
	snapOutro := retrato(p, domain.EmAndamento)
	snapOutro.TeamKey = c.Key
	if _, err := s.ApplySnapshot(otherDev, otherMember, 10, snapOutro, t0.Add(2*time.Minute)); !errors.Is(err, ErrConflict) {
		t.Fatalf("outro membro deveria falhar com ErrConflict, veio %v", err)
	}

	// O dev atribuído adota o card e responde à pergunta nascida no produto via ServerID.
	ansAt := t0.Add(3 * time.Minute)
	snap := syncproto.Snapshot{
		ProjectID: p.ID, LocalKey: "NAC-10", TeamKey: c.Key, Column: domain.EmAndamento, Live: true,
		Dev: syncproto.Dev{WhereStopped: "começando implementação"},
		Questions: []syncproto.Question{{
			LocalID: 55, ServerID: qProd.ID, Text: qProd.Text, Answer: "Sim, migração 039", AnsweredAt: &ansAt,
		}},
	}
	got, err := s.ApplySnapshot(dev, devMember, 10, snap, t0.Add(4*time.Minute))
	if err != nil {
		t.Fatalf("adoção de card do produto falhou: %v", err)
	}
	if got.Key != c.Key || !got.Synced || got.Column != domain.EmAndamento {
		t.Fatalf("card adotado inesperado: %+v", got)
	}
	qs, err := s.Questions(c.ID)
	if err != nil || len(qs) != 1 {
		t.Fatalf("não deveria duplicar pergunta: %+v err=%v", qs, err)
	}
	if qs[0].ID != qProd.ID || qs[0].Answer != "Sim, migração 039" {
		t.Fatalf("resposta não gravada: %+v", qs[0])
	}
	// PM deve ter recebido notificação question_answered na caixa de entrada.
	inbox, _, err := s.InboxList(pm.ID, 20)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, it := range inbox {
		if it.Kind == "question_answered" && it.CardKey == c.Key {
			found = true
		}
	}
	if !found {
		t.Fatalf("PM não recebeu question_answered: %+v", inbox)
	}
}
