package api

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/team/scrum"
)

func TestMe_Can(t *testing.T) {
	e := novoEnv(t)
	type meCan struct {
		Email string   `json:"email"`
		Can   []string `json:"can"`
	}
	a := jsonOf[meCan](t, e.adm("GET", "/api/me", nil))
	if len(a.Can) != 16 || !slices.Contains(a.Can, "configurar_time") ||
		slices.Contains(a.Can, "ver_custo") || a.Can[0] != "planejar_sprint" {
		t.Fatalf("can do admin = %v", a.Can)
	}
	m := jsonOf[meCan](t, e.mem("GET", "/api/me", nil))
	if m.Email != "m@x.com" || len(m.Can) != 15 || slices.Contains(m.Can, "configurar_time") {
		t.Fatalf("me do membro = %+v", m)
	}
}

func TestCamada_PoliticaQueRecusaTudo(t *testing.T) {
	e := novoEnvDeps(t, func(d *Deps) {
		d.Can = func(scrum.Member, scrum.Action, scrum.Alvo) error { return errors.New("recusado pelo teste") }
	})
	troca := strings.NewReplacer("{key}", "PRD-1", "{id}", "1")
	for _, rt := range rotasCamada {
		m, p, _ := strings.Cut(rt.padrao, " ")
		wantErr(t, e.adm(m, troca.Replace(p), map[string]any{}), 403, "recusado pelo teste")
	}
	rr := e.adm("GET", "/api/me", nil)
	if !strings.Contains(rr.Body.String(), `"can":[]`) {
		t.Fatalf("can deveria ser lista vazia: %s", rr.Body)
	}
}
