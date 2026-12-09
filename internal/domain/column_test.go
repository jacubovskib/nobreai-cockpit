package domain

import "testing"

func TestNextColumn(t *testing.T) {
	tests := []struct {
		cur  Column
		ev   Transition
		want Column
	}{
		{Backlog, SessionAttached, EmAndamento},
		{Pausado, SessionAttached, EmAndamento},
		{EmAndamento, SessionEnded, Pausado},
		{Revisao, SessionEnded, Revisao},
		{Concluido, SessionEnded, Concluido},
		{EmAndamento, AgentDone, Revisao},
		{Revisao, HumanApproved, Concluido},
		{Concluido, SessionAttached, EmAndamento},
	}
	for _, tt := range tests {
		if got := NextColumn(tt.cur, tt.ev); got != tt.want {
			t.Errorf("NextColumn(%s, %d) = %s, want %s", tt.cur, tt.ev, got, tt.want)
		}
	}
}

func TestIsManual(t *testing.T) {
	tests := []struct {
		name string
		card Card
		open bool
		want bool
	}{
		{"tarefa em andamento sem sessão", Card{Type: TypeTarefa, Column: EmAndamento}, false, true},
		{"com sessão aberta", Card{Type: TypeTarefa, Column: EmAndamento}, true, false},
		{"épico em andamento", Card{Type: TypeEpico, Column: EmAndamento}, false, false},
		{"tarefa pausada", Card{Type: TypeTarefa, Column: Pausado}, false, false},
	}
	for _, tt := range tests {
		if got := IsManual(tt.card, tt.open); got != tt.want {
			t.Errorf("%s: IsManual = %v, want %v", tt.name, got, tt.want)
		}
	}
}
