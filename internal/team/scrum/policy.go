// Package scrum reúne as funções puras da camada Scrum: sem banco, sem HTTP.
package scrum

import "errors"

// Member é quem faz o pedido.
type Member struct {
	ID   int64
	Role string // "admin" ou "membro"
}

type Action string

const (
	PlanejarSprint  Action = "planejar_sprint"
	EditarSprint    Action = "editar_sprint"
	IniciarSprint   Action = "iniciar_sprint"
	EncerrarSprint  Action = "encerrar_sprint"
	EditarBacklog   Action = "editar_backlog"
	EditarCriterios Action = "editar_criterios"
	MarcarCriterio  Action = "marcar_criterio"
	Estimar         Action = "estimar"
	PedirEstimativa Action = "pedir_estimativa"
	Aceitar         Action = "aceitar"
	Devolver        Action = "devolver"
	Reabrir         Action = "reabrir"
	Cancelar        Action = "cancelar"
	EditarEpico     Action = "editar_epico"
	EditarMarcos    Action = "editar_marcos"
	ConfigurarTime  Action = "configurar_time"
	VerCusto        Action = "ver_custo"
)

// Actions é a lista fechada, nesta ordem (é a ordem de `can`).
var Actions = []Action{
	PlanejarSprint, EditarSprint, IniciarSprint, EncerrarSprint,
	EditarBacklog, EditarCriterios, MarcarCriterio, Estimar, PedirEstimativa,
	Aceitar, Devolver, Reabrir, Cancelar,
	EditarEpico, EditarMarcos, ConfigurarTime, VerCusto,
}

type CostKind string

const (
	CustoCard   CostKind = "card" // card ou sessão (custo e tokens), cards parecidos da estimativa
	CustoItem   CostKind = "item"
	CustoPessoa CostKind = "pessoa" // linha da tabela por pessoa
	CustoTime   CostKind = "time"   // épico, custo por ponto, média de N pts
	CustoSprint CostKind = "sprint" // total do sprint
)

// Alvo é o que a decisão precisa saber do objeto. Owners: membros donos do custo (pode repetir).
type Alvo struct {
	Owners []int64
	Cost   CostKind
}

type Policy func(me Member, a Action, alvo Alvo) error

var (
	errDesconhecida = errors.New("ação desconhecida")
	errConfigurar   = errors.New("só administradores podem configurar o time")
	errDono         = errors.New("custo visível só ao dono e ao admin")
	errPoucas       = errors.New("restrito: custo de poucas pessoas")
	errTipoCusto    = errors.New("tipo de custo desconhecido")
)

// Can é a política única: devolve nil se me pode a sobre alvo.
func Can(me Member, a Action, alvo Alvo) error {
	known := false
	for _, k := range Actions {
		if k == a {
			known = true
			break
		}
	}
	if !known {
		return errDesconhecida
	}
	switch a {
	case ConfigurarTime:
		if me.Role != "admin" {
			return errConfigurar
		}
	case VerCusto:
		return verCusto(me, alvo)
	}
	return nil
}

func verCusto(me Member, alvo Alvo) error {
	if me.Role == "admin" {
		return nil
	}
	donos := map[int64]bool{}
	for _, o := range alvo.Owners {
		donos[o] = true
	}
	soEu := donos[me.ID] && len(donos) == 1
	switch alvo.Cost {
	case CustoCard, CustoPessoa:
		if !soEu {
			return errDono
		}
	case CustoItem:
		if len(donos) > 0 && !soEu {
			return errDono
		}
	case CustoTime:
		outros := len(donos)
		if donos[me.ID] {
			outros--
		}
		if len(donos) != 0 && !soEu && outros < 2 {
			return errPoucas
		}
	case CustoSprint:
	default:
		return errTipoCusto
	}
	return nil
}

// Allowed devolve as ações sem alvo que p deixa me fazer, na ordem de Actions,
// sem VerCusto (que depende de alvo). Nunca nil.
func Allowed(p Policy, me Member) []Action {
	out := []Action{}
	for _, a := range Actions {
		if a != VerCusto && p(me, a, Alvo{}) == nil {
			out = append(out, a)
		}
	}
	return out
}
