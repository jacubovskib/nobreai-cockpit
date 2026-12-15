package trello

import (
	"reflect"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

func TestProposeColumnTabela(t *testing.T) {
	casos := map[string]domain.Column{
		"Backlog": domain.Backlog, "A fazer": domain.Backlog, "To Do": domain.Backlog, "TODO": domain.Backlog,
		"Ideias": domain.Backlog, "Icebox": domain.Backlog,
		"Doing": domain.EmAndamento, "Fazendo": domain.EmAndamento, "Em andamento": domain.EmAndamento,
		"In Progress": domain.EmAndamento, "WIP": domain.EmAndamento, "Desenvolvimento": domain.EmAndamento,
		"Pausado": domain.Pausado, "Bloqueado": domain.Pausado, "Blocked": domain.Pausado,
		"On Hold": domain.Pausado, "Aguardando": domain.Pausado, "Waiting": domain.Pausado,
		"Review": domain.Revisao, "Revisão": domain.Revisao, "Em revisão": domain.Revisao,
		"In Review": domain.Revisao, "Testing": domain.Revisao, "Teste": domain.Revisao,
		"QA": domain.Revisao, "Homologação": domain.Revisao,
		"Done": domain.Concluido, "Feito": domain.Concluido, "Concluído": domain.Concluido,
		"Pronto": domain.Concluido, "Finalizado": domain.Concluido, "Complete": domain.Concluido,
		"Completed":        domain.Concluido,
		"  ✅ Concluído!! ": domain.Concluido, "-- A FAZER --": domain.Backlog,
	}
	for nome, want := range casos {
		got, ok := ProposeColumn(nome)
		if !ok || got != want {
			t.Errorf("ProposeColumn(%q) = %q, %v; quero %q", nome, got, ok, want)
		}
	}
	for _, nome := range []string{"Sprint 12", "", "!!!"} {
		if _, ok := ProposeColumn(nome); ok {
			t.Errorf("ProposeColumn(%q) deveria devolver false", nome)
		}
	}
}

func TestProposeListsUmaPrincipalPorColuna(t *testing.T) {
	out := ProposeLists([]domain.TrelloList{
		{ListID: "1", Name: "Backlog"},
		{ListID: "2", Name: "A fazer"},
		{ListID: "3", Name: "Doing"},
		{ListID: "4", Name: "Done", Closed: true},
		{ListID: "5", Name: "Sprint 12"},
		{ListID: "6", Name: "Feito"},
	})
	if len(out) != 6 {
		t.Fatalf("len = %d", len(out))
	}
	col := func(i int) domain.Column { return *out[i].Column }
	if col(0) != domain.Backlog || !out[0].Primary || col(1) != domain.Backlog || out[1].Primary {
		t.Errorf("backlog: %+v %+v", out[0], out[1])
	}
	if col(2) != domain.EmAndamento || !out[2].Primary {
		t.Errorf("doing: %+v", out[2])
	}
	if out[3].Column != nil || out[3].Primary {
		t.Errorf("lista fechada deve ficar pendente: %+v", out[3])
	}
	if out[4].Column != nil || out[4].Primary {
		t.Errorf("fora da tabela deve ficar pendente: %+v", out[4])
	}
	if col(5) != domain.Concluido || !out[5].Primary {
		t.Errorf("feito (a fechada não conta): %+v", out[5])
	}
}

func TestProposeMembersCasaPorNomeOuUsuario(t *testing.T) {
	membros := []domain.TrelloMember{
		{MemberID: "a", Username: "joaosilva", FullName: "João Silva"},
		{MemberID: "b", Username: "maria_s", FullName: "Maria Souza"},
		{MemberID: "c", Username: "zeca", FullName: "José Carlos"},
	}
	out := ProposeMembers(membros, []string{"joao silva", "Maria_S"})
	got := []string{out[0].Assignee, out[1].Assignee, out[2].Assignee}
	want := []string{"joao silva", "Maria_S", ""}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Assignee = %q; quero %q", got, want)
	}
}
