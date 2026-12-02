package store

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/team/scrum"
)

const devComSessao = `{"cost_usd":1.5,"sessions":[{"agent":"claude","model":"opus","started_at":"2026-11-19T09:00:00Z","ended_at":null,"duration_s":60,"input":10,"output":20,"cache_read":5,"cache_write":1,"cost_usd":1.5}]}`

func cardComSessao(t *testing.T) Card {
	t.Helper()
	s := novo(t)
	m, p := base(t, s)
	c, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "A"}, m.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`UPDATE cards SET dev_json = ? WHERE id = ?`, devComSessao, c.ID); err != nil {
		t.Fatal(err)
	}
	c, err = s.Card(c.Key)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestDevFields_SessoesComMarca(t *testing.T) {
	c := cardComSessao(t)
	if len(c.Dev.Sessions) != 1 || c.Dev.Sessions[0].Agent != "claude" {
		t.Fatalf("sessões = %+v", c.Dev.Sessions)
	}
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(raw), `"sessions"`); n != 1 {
		t.Fatalf(`"sessions" aparece %d vezes: %s`, n, raw)
	}
	var dec struct {
		Dev struct {
			Sessions []map[string]any `json:"sessions"`
		} `json:"dev"`
	}
	if err := json.Unmarshal(raw, &dec); err != nil || len(dec.Dev.Sessions) != 1 {
		t.Fatalf("decodifica: %v: %s", err, raw)
	}
	if v, ok := dec.Dev.Sessions[0]["cost_restricted"]; !ok || v != false {
		t.Fatalf("sem a marca false na sessão: %s", raw)
	}
}

func TestFilterCost(t *testing.T) {
	dono, outro := int64(2), int64(3)
	membro := func(id int64) scrum.Member { return scrum.Member{ID: id, Role: "membro"} }

	c := cardComSessao(t)
	c.OwnerMemberID = &dono
	FilterCost(membro(dono), scrum.Can, &c)
	x := c.Dev.Sessions[0]
	if c.Dev.CostUSD == nil || c.Dev.CostRestricted || x.Input == nil || x.CostUSD == nil || x.CostRestricted {
		t.Fatalf("o dono perdeu o custo: %+v", c.Dev)
	}

	c = cardComSessao(t)
	c.OwnerMemberID = &dono
	FilterCost(membro(outro), scrum.Can, &c)
	x = c.Dev.Sessions[0]
	if c.Dev.CostUSD != nil || !c.Dev.CostRestricted || !x.CostRestricted ||
		x.CostUSD != nil || x.Input != nil || x.Output != nil || x.CacheRead != nil || x.CacheWrite != nil {
		t.Fatalf("outro membro viu custo: %+v", c.Dev)
	}
	if x.Agent != "claude" || x.Model != "opus" || x.DurationS != 60 {
		t.Fatalf("perdeu o resto da sessão: %+v", x)
	}

	web := cardComSessao(t)
	web.Dev = DevFields{}
	web.Dev.fill()
	FilterCost(membro(outro), scrum.Can, &web)
	if web.Dev.CostRestricted {
		t.Fatal("card da web marcado como restrito")
	}
}
