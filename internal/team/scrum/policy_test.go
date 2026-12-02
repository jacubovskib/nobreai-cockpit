package scrum

import (
	"errors"
	"testing"
)

var errNegado = errors.New("negado")

func TestCan_Tabela(t *testing.T) {
	adm, eu := Member{1, "admin"}, Member{2, "membro"}
	const dono, poucas = "custo visível só ao dono e ao admin", "restrito: custo de poucas pessoas"
	c := func(k CostKind, o ...int64) Alvo { return Alvo{Owners: o, Cost: k} }
	casos := []struct {
		nome string
		me   Member
		a    Action
		alvo Alvo
		erro string // "" = pode
	}{
		{"desconhecida", adm, Action("voar"), Alvo{}, "ação desconhecida"},
		{"membro não configura", eu, ConfigurarTime, Alvo{}, "só administradores podem configurar o time"},
		{"admin configura", adm, ConfigurarTime, Alvo{}, ""},
		{"card do dono", eu, VerCusto, c(CustoCard, 2), ""},
		{"card de outro", eu, VerCusto, c(CustoCard, 3), dono},
		{"card sem dono", eu, VerCusto, c(CustoCard), dono},
		{"admin vê card", adm, VerCusto, c(CustoCard, 3), ""},
		{"item todo dele", eu, VerCusto, c(CustoItem, 2, 2), ""},
		{"item misto", eu, VerCusto, c(CustoItem, 2, 3), dono},
		{"item sem card", eu, VerCusto, c(CustoItem), ""},
		{"linha própria", eu, VerCusto, c(CustoPessoa, 2), ""},
		{"linha de outro", eu, VerCusto, c(CustoPessoa, 3), dono},
		{"total só dele", eu, VerCusto, c(CustoTime, 2), ""},
		{"total ele+1", eu, VerCusto, c(CustoTime, 2, 3), poucas},
		{"total 1 outro", eu, VerCusto, c(CustoTime, 3), poucas},
		{"total repetido conta 1", eu, VerCusto, c(CustoTime, 2, 3, 3), poucas},
		{"total ele+2", eu, VerCusto, c(CustoTime, 2, 3, 4), ""},
		{"total 2 outros", eu, VerCusto, c(CustoTime, 3, 4), ""},
		{"total vazio", eu, VerCusto, c(CustoTime), ""},
		{"sprint para todos", eu, VerCusto, c(CustoSprint, 3), ""},
		{"custo desconhecido", eu, VerCusto, c("x", 2), "tipo de custo desconhecido"},
	}
	for _, a := range Actions {
		if a == VerCusto || a == ConfigurarTime {
			continue
		}
		casos = append(casos, struct {
			nome string
			me   Member
			a    Action
			alvo Alvo
			erro string
		}{"membro pode " + string(a), eu, a, Alvo{}, ""})
	}
	for _, tc := range casos {
		t.Run(tc.nome, func(t *testing.T) {
			err := Can(tc.me, tc.a, tc.alvo)
			if (err == nil) != (tc.erro == "") {
				t.Fatalf("err = %v, quer %q", err, tc.erro)
			}
			if err != nil && err.Error() != tc.erro {
				t.Fatalf("err = %q, quer %q", err.Error(), tc.erro)
			}
		})
	}
}

func TestActions_ListaFechada(t *testing.T) {
	if len(Actions) != 17 {
		t.Fatalf("len(Actions) = %d, quer 17", len(Actions))
	}
	vistas := map[Action]bool{}
	for _, a := range Actions {
		if vistas[a] {
			t.Fatalf("ação repetida: %s", a)
		}
		vistas[a] = true
	}
	if !vistas["ver_custo"] || !vistas["configurar_time"] {
		t.Fatal("faltam ver_custo ou configurar_time")
	}
}

func TestAllowed(t *testing.T) {
	igual := func(got, want []Action) bool {
		if len(got) != len(want) {
			return false
		}
		for i := range got {
			if got[i] != want[i] {
				return false
			}
		}
		return true
	}
	var semCusto, semCustoNemConfig []Action
	for _, a := range Actions {
		if a != VerCusto {
			semCusto = append(semCusto, a)
			if a != ConfigurarTime {
				semCustoNemConfig = append(semCustoNemConfig, a)
			}
		}
	}
	if got := Allowed(Can, Member{1, "admin"}); len(got) != 16 || !igual(got, semCusto) {
		t.Fatalf("admin: %v", got)
	}
	if got := Allowed(Can, Member{2, "membro"}); len(got) != 15 || !igual(got, semCustoNemConfig) {
		t.Fatalf("membro: %v", got)
	}
	nega := func(Member, Action, Alvo) error { return errNegado }
	if got := Allowed(nega, Member{2, "membro"}); got == nil || len(got) != 0 {
		t.Fatalf("recusa tudo: %#v", got)
	}
}
