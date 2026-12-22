package syncproto

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestCheckServerURL(t *testing.T) {
	for _, ok := range []string{"https://time.x.com", "http://127.0.0.1:7430", "http://localhost:7430", "http://[::1]:7430"} {
		if err := CheckServerURL(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, ruim := range []string{"http://time.x.com", "http://localhost.evil.com", "ftp://x", "ftp://localhost", "", "https://"} {
		if err := CheckServerURL(ruim); err == nil {
			t.Errorf("%q deveria ser recusada", ruim)
		}
	}
}

// O pior caso cabe no teto do corpo: todas as listas cheias e todo texto no
// limite, com um caractere que o JSON escreve como < (6 bytes).
func TestMaxSnapshotBytesCobreOPiorCaso(t *testing.T) {
	txt := func(n int) string { return strings.Repeat("<", n) }
	now := time.Now()
	cost := 1.5
	n := int64(1)
	pf := func(n int) *ProductField { return &ProductField{Value: txt(n), At: now} }
	s := Snapshot{ProjectID: 1, LocalKey: txt(20), TeamKey: txt(20),
		Title: pf(MaxTitle), Goal: pf(MaxText), DoneWhen: pf(MaxText), Column: "fazendo",
		Dev: Dev{WhereStopped: txt(MaxText), WhereStoppedAt: &now, HowToTest: txt(MaxText),
			Branch: txt(MaxShort), PauseReason: txt(MaxShort), BlockedBy: txt(MaxShort), CostUSD: &cost,
			Plan: &Plan{Done: 1 << 40, Total: 1 << 40, Risk: txt(MaxShort)}},
		ColumnAt: &now}
	for i := range MaxPlanTasks {
		s.Dev.Plan.Tasks = append(s.Dev.Plan.Tasks, PlanTask{N: 1<<40 + i, Title: txt(MaxTitle), Status: txt(MaxShort)})
	}
	for range MaxListItems {
		s.Dev.Decisions = append(s.Dev.Decisions, Decision{What: txt(MaxText), Why: txt(MaxText), At: now})
		s.Dev.Files = append(s.Dev.Files, File{Path: txt(MaxPath), Lines: txt(MaxLines), Why: txt(MaxText)})
		s.Dev.Todos = append(s.Dev.Todos, Todo{Text: txt(MaxText), Done: true})
		s.Dev.Sessions = append(s.Dev.Sessions, Session{Agent: txt(MaxLabel), Model: txt(MaxLabel),
			StartedAt: now, EndedAt: &now, DurationS: 1 << 40, Input: &n, Output: &n, CacheRead: &n, CacheWrite: &n, CostUSD: &cost, ActiveS: &n})
		s.Questions = append(s.Questions, Question{LocalID: 1 << 40, Text: txt(MaxQuestion), Answer: txt(MaxQuestion),
			AddressedTo: txt(MaxShort), AskedAt: &now, AnsweredAt: &now})
	}
	s.Orchestration = &Orchestration{Gate: &Gate{RunID: 1 << 40, Step: txt(40), Title: txt(MaxShort), Version: 1 << 40,
		Digest: strings.Repeat("a", 64), Roles: GateRoles, Pending: GateRoles, Summary: txt(MaxText)}}
	if err := s.Orchestration.Gate.Check(); err != nil {
		t.Fatalf("o pior gate deve ser válido: %v", err)
	}
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > MaxSnapshotBytes {
		t.Fatalf("pior caso = %d bytes, teto = %d", len(raw), MaxSnapshotBytes)
	}
	t.Logf("pior caso = %.1f MiB de %d MiB", float64(len(raw))/(1<<20), MaxSnapshotBytes>>20)
}

func TestSnapshot_CamposNovosOmitidosQuandoVazios(t *testing.T) {
	s := Snapshot{ProjectID: 1, LocalKey: "k", Column: "fazendo",
		Dev:       Dev{Sessions: []Session{{Agent: "a"}}},
		Questions: []Question{{LocalID: 1, Text: "?"}}}
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	for _, campo := range []string{`"plan"`, `"active_s"`, `"addressed_to"`, `"asked_at"`, `"answered_at"`, `"column_at"`} {
		if strings.Contains(string(raw), campo) {
			t.Errorf("%s não deveria sair: %s", campo, raw)
		}
	}
}

func TestSnapshot_RetratoAntigoDecodifica(t *testing.T) {
	antigo := `{"project_id":1,"local_key":"k","column":"fazendo","live":false,
		"dev":{"where_stopped":"","where_stopped_at":null,"how_to_test":"","branch":"","pause_reason":"","blocked_by":"",
		"handoff_incomplete":false,"decisions":[],"files":[],"todos":[],
		"sessions":[{"agent":"a","model":"m","started_at":"2026-01-01T00:00:00Z","ended_at":null,"duration_s":5,
		"input":null,"output":null,"cache_read":null,"cache_write":null,"cost_usd":null}],"cost_usd":null},
		"questions":[{"local_id":1,"text":"?","answer":""}]}`
	var s Snapshot
	if err := json.Unmarshal([]byte(antigo), &s); err != nil {
		t.Fatal(err)
	}
	if s.Dev.Plan != nil || s.Dev.Sessions[0].ActiveS != nil || s.ColumnAt != nil {
		t.Errorf("campos novos deveriam ser nil: %+v", s)
	}
	q := s.Questions[0]
	if q.AddressedTo != "" || q.AskedAt != nil || q.AnsweredAt != nil {
		t.Errorf("pergunta antiga: %+v", q)
	}
}

func TestNormalizeServerURL(t *testing.T) {
	grupos := [][]string{
		{"https://Time.X:443/", "HTTPS://time.x", "https://time.x", " https://time.x/?a=1#f "},
		{"http://localhost:7430", "http://127.0.0.1:7430", "http://LOCALHOST:7430/"},
		{"http://localhost", "http://127.0.0.1:80/"},
		{"http://[::1]:7430/", "http://[::1]:7430"},
		{"https://time.x/base/", "https://TIME.x:443/base"},
	}
	for _, g := range grupos {
		want, err := NormalizeServerURL(g[0])
		if err != nil {
			t.Fatalf("%s: %v", g[0], err)
		}
		for _, u := range g[1:] {
			got, err := NormalizeServerURL(u)
			if err != nil || got != want {
				t.Errorf("%q = %q %v, quer %q", u, got, err, want)
			}
		}
	}
	if got, _ := NormalizeServerURL("https://Time.X:443/"); got != "https://time.x" {
		t.Errorf("forma normal = %q", got)
	}
	if got, _ := NormalizeServerURL("http://localhost:7430/"); got != "http://127.0.0.1:7430" {
		t.Errorf("localhost = %q", got)
	}
	// em https, localhost fica localhost (o certificado é para esse nome)
	httpsLocal, err := NormalizeServerURL("https://LOCALHOST:7430/")
	if err != nil || httpsLocal != "https://localhost:7430" {
		t.Errorf("https localhost = %q %v", httpsLocal, err)
	}
	if ip, _ := NormalizeServerURL("https://127.0.0.1:7430"); ip == httpsLocal {
		t.Errorf("https localhost e 127.0.0.1 não deveriam ser iguais: %q", ip)
	}
	if got, _ := NormalizeServerURL("https://time.x:8443"); got != "https://time.x:8443" {
		t.Errorf("porta não padrão = %q", got)
	}
	for _, ruim := range []string{"http://time.x", "ftp://x", ""} {
		if _, err := NormalizeServerURL(ruim); err == nil {
			t.Errorf("%q deveria ser recusada", ruim)
		}
	} // usuário e senha na URL: recusa
	for _, u := range []string{"https://user:pw@time.x", "https://user@time.x"} {
		if _, err := NormalizeServerURL(u); err == nil || err.Error() != "tire usuário e senha da URL" {
			t.Errorf("%q: erro = %v", u, err)
		}
	}
}

func TestServerKey(t *testing.T) {
	if ServerKey("http://localhost:7430/") != ServerKey("http://127.0.0.1:7430") {
		t.Error("localhost e 127.0.0.1 em http deveriam ser o mesmo servidor")
	}
	if ServerKey("HTTPS://Time.X:443/") != "https://time.x" {
		t.Errorf("https = %q", ServerKey("HTTPS://Time.X:443/"))
	}
	// o que não normaliza volta sem espaços nem barra final
	if got := ServerKey(" http://time.x/ "); got != "http://time.x" {
		t.Errorf("sem normalizar = %q", got)
	}
}

func TestOptPoints_TresEstados(t *testing.T) {
	var s Snapshot
	if err := json.Unmarshal([]byte(`{}`), &s); err != nil || s.Points.Set {
		t.Fatalf("{} = %+v, %v", s.Points, err)
	}
	if err := json.Unmarshal([]byte(`{"points":null}`), &s); err != nil || !s.Points.Set || s.Points.Value != nil {
		t.Fatalf("null = %+v, %v", s.Points, err)
	}
	s = Snapshot{}
	if err := json.Unmarshal([]byte(`{"points":2.5}`), &s); err != nil || !s.Points.Set || s.Points.Value == nil || *s.Points.Value != 2.5 {
		t.Fatalf("2.5 = %+v, %v", s.Points, err)
	}
	b, _ := json.Marshal(Snapshot{})
	if strings.Contains(string(b), `"points"`) {
		t.Fatalf("points apareceu sem Set: %s", b)
	}
	b, _ = json.Marshal(Snapshot{Points: OptPoints{Set: true}})
	if !strings.Contains(string(b), `"points":null`) {
		t.Fatalf("null sumiu: %s", b)
	}
	v := 3.0
	b, _ = json.Marshal(Snapshot{Points: OptPoints{Set: true, Value: &v}})
	if !strings.Contains(string(b), `"points":3`) {
		t.Fatalf("número sumiu: %s", b)
	}
}
