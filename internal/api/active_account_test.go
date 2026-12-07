package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

func getJSON(t *testing.T, h http.HandlerFunc, url string, out any) {
	t.Helper()
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest("GET", url, nil))
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
		t.Fatal(err)
	}
}

func TestContaAtivaNasRespostas(t *testing.T) {
	e := newRotEnv(t)
	solo, err := e.st.CreateCompany(domain.Company{Name: "Solo"})
	if err != nil {
		t.Fatal(err)
	}
	e.reading(t, e.brav, 91, e.now.Add(time.Hour))

	var cs []map[string]any
	getJSON(t, e.s.listCompanies, "/api/companies", &cs)
	got := map[string]any{}
	for _, c := range cs {
		got[c["name"].(string)] = c["active_claude_account"]
	}
	if got["Bravonix"] != "nobretech" {
		t.Fatalf("active_claude_account = %v", got["Bravonix"])
	}
	if v, ok := got["Solo"]; ok && v != nil {
		t.Fatalf("empresa sem lista com etiqueta: %v", v)
	}
	_ = solo

	var acc struct {
		Active map[string]string `json:"active_by_company"`
	}
	getJSON(t, e.s.listAccounts, "/api/accounts", &acc)
	if acc.Active[strconv.FormatInt(e.company.ID, 10)] != "nobretech" || len(acc.Active) != 1 {
		t.Fatalf("active_by_company = %v", acc.Active)
	}

	var pl struct {
		Accounts []struct {
			Name      string   `json:"name"`
			ActiveFor []string `json:"active_for"`
		} `json:"accounts"`
	}
	getJSON(t, e.s.getPlanLimits, "/api/plan-limits?company="+strconv.FormatInt(e.company.ID, 10), &pl)
	found := false
	for _, a := range pl.Accounts {
		switch a.Name {
		case "nobretech":
			found = len(a.ActiveFor) == 1 && a.ActiveFor[0] == "Bravonix"
		case "bravonix":
			if len(a.ActiveFor) != 0 {
				t.Fatalf("bravonix active_for = %v", a.ActiveFor)
			}
		}
	}
	if !found {
		t.Fatalf("nobretech sem active_for: %+v", pl.Accounts)
	}
}
