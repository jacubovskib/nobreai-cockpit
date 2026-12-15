package trello

import (
	"strings"
	"time"
	"unicode"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// Motivos fixos de um cartão que não entra na importação.
const (
	motivoJaLigado          = "já ligado"
	motivoListaSemDestino   = "lista sem destino"
	motivoListaFechada      = "lista fechada"
	motivoListaDesconhecida = "lista desconhecida"
)

const (
	tituloVazio   = "(sem título)"
	maxTituloRuna = 200
)

// PlanInput é tudo o que BuildPlan precisa; Linked mapeia o id do cartão do
// Trello para o card do Cockpit já ligado a ele.
type PlanInput struct {
	Cards   []Card
	Lists   []domain.TrelloList
	Members []domain.TrelloMember
	Linked  map[string]int64
}

// PlannedCard é um cartão que será importado como card do Cockpit.
type PlannedCard struct {
	TrelloCardID string          `json:"trello_card_id"`
	ListID       string          `json:"list_id"`
	ShortLink    string          `json:"short_link"`
	Title        string          `json:"title"`
	Goal         string          `json:"goal"`
	DoneWhen     string          `json:"done_when"`
	DueAt        string          `json:"due_at"`
	Assignee     string          `json:"assignee"`
	Column       domain.Column   `json:"column"`
	Type         domain.CardType `json:"type"`
	Priority     domain.Priority `json:"priority"`
	Labels       []string        `json:"labels"`
	Warnings     []string        `json:"warnings"`
}

// Skip é um cartão que ficou de fora e o motivo.
type Skip struct {
	TrelloCardID string `json:"trello_card_id"`
	Title        string `json:"title"`
	Reason       string `json:"reason"`
}

// Plan é o resultado de BuildPlan.
type Plan struct {
	Cards    []PlannedCard         `json:"cards"`
	Skipped  []Skip                `json:"skipped"`
	ByColumn map[domain.Column]int `json:"by_column"`
}

// BuildPlan decide o que importar. É pura: sem I/O e sem ler o relógio.
func BuildPlan(in PlanInput) Plan {
	plan := Plan{
		Cards:    []PlannedCard{},
		Skipped:  []Skip{},
		ByColumn: map[domain.Column]int{},
	}
	listas := make(map[string]domain.TrelloList, len(in.Lists))
	for _, l := range in.Lists {
		listas[l.ListID] = l
	}
	responsavel := make(map[string]string, len(in.Members))
	for _, m := range in.Members {
		if m.Assignee != "" {
			responsavel[m.MemberID] = m.Assignee
		}
	}

	for _, c := range in.Cards {
		titulo := tituloDe(c.Name)
		motivo := ""
		l, achou := listas[c.ListID]
		switch {
		case in.Linked[c.ID] != 0:
			motivo = motivoJaLigado
		case !achou:
			motivo = motivoListaDesconhecida
		case l.Closed:
			motivo = motivoListaFechada
		case l.Column == nil:
			motivo = motivoListaSemDestino
		}
		if motivo != "" {
			plan.Skipped = append(plan.Skipped, Skip{TrelloCardID: c.ID, Title: titulo, Reason: motivo})
			continue
		}

		pc := PlannedCard{
			TrelloCardID: c.ID,
			ListID:       c.ListID,
			ShortLink:    c.ShortLink,
			Title:        titulo,
			Column:       *l.Column,
			Labels:       []string{},
			Warnings:     []string{},
		}
		pc.Goal, pc.DoneWhen = ParseDescription(c.Desc)
		pc.DueAt = dataDe(c.Due, &pc.Warnings)
		for _, id := range c.MemberIDs {
			if a, ok := responsavel[id]; ok {
				pc.Assignee = a
				break
			}
		}
		aplicarEtiquetas(&pc, c.Labels)
		plan.Cards = append(plan.Cards, pc)
		plan.ByColumn[pc.Column]++
	}
	return plan
}

func tituloDe(nome string) string {
	t := strings.TrimSpace(nome)
	if t == "" {
		return tituloVazio
	}
	if r := []rune(t); len(r) > maxTituloRuna {
		t = string(r[:maxTituloRuna])
	}
	return t
}

// dataDe devolve AAAA-MM-DD (UTC) do prazo RFC3339; vazio vira "" sem aviso,
// inválido vira "" com aviso.
func dataDe(due string, avisos *[]string) string {
	if strings.TrimSpace(due) == "" {
		return ""
	}
	t, err := time.Parse(time.RFC3339, due)
	if err != nil {
		*avisos = append(*avisos, "data de entrega inválida ignorada: "+due)
		return ""
	}
	return t.UTC().Format("2006-01-02")
}

// aplicarEtiquetas lê Tipo:/Prioridade: e junta as demais como etiquetas livres.
func aplicarEtiquetas(pc *PlannedCard, labels []Label) {
	vistas := map[string]bool{}
	for _, l := range labels {
		nome := strings.TrimSpace(l.Name)
		if i := strings.Index(nome, ":"); i > 0 {
			valor := strings.TrimSpace(nome[i+1:])
			switch normalizar(nome[:i]) {
			case "epico":
				continue // a etiqueta Épico: … não é interpretada
			case "tipo":
				if t, ok := tipoDe(valor); ok {
					pc.Type = t
				} else {
					pc.Warnings = append(pc.Warnings, "etiqueta ignorada, tipo inválido: "+nome)
				}
				continue
			case "prioridade":
				if p, ok := prioridadeDe(valor); ok {
					pc.Priority = p
				} else {
					pc.Warnings = append(pc.Warnings, "etiqueta ignorada, prioridade inválida: "+nome)
				}
				continue
			}
		}
		if nome == "" {
			nome = strings.TrimSpace(l.Color)
		}
		if nome == "" || vistas[nome] {
			continue
		}
		limpo := saneiarEtiqueta(nome)
		if limpo == "" {
			pc.Warnings = append(pc.Warnings, "etiqueta ignorada, ficou vazia: "+nome)
			continue
		}
		if limpo != nome {
			pc.Warnings = append(pc.Warnings, "etiqueta ajustada: "+nome+" → "+limpo)
		}
		if vistas[limpo] {
			continue
		}
		vistas[limpo] = true
		pc.Labels = append(pc.Labels, limpo)
	}
}

// maxEtiquetaRuna espelha o limite de domain.NormalizeLabels.
const maxEtiquetaRuna = 50

// saneiarEtiqueta aplica as regras de domain.NormalizeLabels: espaço vira "-",
// vírgula e caractere de controle saem, e o texto é cortado em 50 runas.
func saneiarEtiqueta(nome string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(nome) {
		switch {
		case unicode.IsSpace(r):
			b.WriteRune('-')
		case r == ',' || unicode.IsControl(r):
		default:
			b.WriteRune(r)
		}
	}
	s := b.String()
	if rs := []rune(s); len(rs) > maxEtiquetaRuna {
		s = string(rs[:maxEtiquetaRuna])
	}
	return s
}

// tipoDe aceita o valor do domínio ou o nome da interface. Épico nunca é
// aceito: importar não cria épicos.
func tipoDe(v string) (domain.CardType, bool) {
	n := normalizar(strings.ReplaceAll(v, "_", " "))
	for _, t := range domain.CardTypes {
		if t == domain.TypeEpico {
			continue
		}
		if n == normalizar(string(t)) || n == normalizar(domain.TypeLabel(t)) {
			return t, true
		}
	}
	return "", false
}

func prioridadeDe(v string) (domain.Priority, bool) {
	n := normalizar(strings.ReplaceAll(v, "_", " "))
	for _, p := range []domain.Priority{domain.PrioMaisAlta, domain.PrioAlta, domain.PrioMedia, domain.PrioBaixa, domain.PrioMaisBaixa} {
		if !domain.ValidPriority(p) {
			continue
		}
		if n == normalizar(strings.ReplaceAll(string(p), "_", " ")) || n == normalizar(domain.PriorityLabel(p)) {
			return p, true
		}
	}
	return "", false
}
