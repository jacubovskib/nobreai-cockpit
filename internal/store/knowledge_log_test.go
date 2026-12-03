package store

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

func TestKnowledgeTablesNoTeamTriggers(t *testing.T) {
	s := newTestStore(t)
	rows, err := s.DB.Query(`SELECT name FROM sqlite_master WHERE type='trigger' AND sql LIKE '%knowledge_%'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		names = append(names, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(names) != 0 {
		t.Fatalf("gatilhos nas tabelas knowledge_*: %v", names)
	}
}

// Os índices da 027: sem o idx_kblocks_doc (o UNIQUE de knowledge_blocks já
// cobre document_id, section_n, ordinal) e com o de interest_id na ligação,
// que a cascata e o RemoveInterest leem.
func TestKnowledgeIndexes(t *testing.T) {
	s := newTestStore(t)
	has := func(name string) bool {
		var n int
		if err := s.DB.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='index' AND name = ?`, name).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 1
	}
	if has("idx_kblocks_doc") {
		t.Error("idx_kblocks_doc repete o UNIQUE de knowledge_blocks")
	}
	if !has("idx_kdocint_interest") {
		t.Error("falta o índice de knowledge_document_interests(interest_id)")
	}
	var plan string
	rows, err := s.DB.Query(`EXPLAIN QUERY PLAN SELECT document_id FROM knowledge_document_interests WHERE interest_id = 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		plan += detail + "\n"
	}
	if !strings.Contains(plan, "idx_kdocint_interest") {
		t.Errorf("a busca por interest_id não usa o índice: %s", plan)
	}
}

func TestKnowledgeFTS5Available(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.DB.Exec(`INSERT INTO knowledge_fts(rowid, title, section, text) VALUES (7, 'Arquitetura', 'Limites', 'Ação de retenção')`); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := s.DB.QueryRow(`SELECT rowid FROM knowledge_fts WHERE knowledge_fts MATCH 'acao*'`).Scan(&id); err != nil || id != 7 {
		t.Fatalf("rowid = %d, err = %v", id, err)
	}
}

func TestInterestUniqueGlobal(t *testing.T) {
	s := newTestStore(t)
	now := fmtTime(time.Now())
	res, err := s.DB.Exec(`INSERT INTO knowledge_sources(kind, site, created_at) VALUES ('confluence', 'https://exemplo.atlassian.net', ?)`, now)
	if err != nil {
		t.Fatal(err)
	}
	src, _ := res.LastInsertId()
	ins := `INSERT INTO knowledge_interests(source_id, project_id, kind, value, origin, status, created_at)
		VALUES (?, NULL, 'espaco', 'ENG', 'base', 'ativo', ?)`
	if _, err := s.DB.Exec(ins, src, now); err != nil {
		t.Fatal(err)
	}
	_, err = s.DB.Exec(ins, src, now)
	if err == nil || !strings.Contains(err.Error(), "UNIQUE") {
		t.Fatalf("segundo item global igual: err = %v, quer UNIQUE", err)
	}
}

func TestKnowledgeDocumentGoneReason(t *testing.T) {
	s := newTestStore(t)
	now := fmtTime(time.Now())
	res, err := s.DB.Exec(`INSERT INTO knowledge_sources(kind, site, created_at) VALUES ('confluence', 'https://exemplo.atlassian.net', ?)`, now)
	if err != nil {
		t.Fatal(err)
	}
	src, _ := res.LastInsertId()
	ins := `INSERT INTO knowledge_documents(source_id, external_id, title, url, version, modified_at, status, origin, gone_reason, fetched_at, created_at)
		VALUES (?, ?, 'Arquitetura', 'https://exemplo.atlassian.net/wiki/x', 1, ?, 'sumiu', 'base', ?, ?, ?)`
	for i, r := range []string{domain.GoneNaoExiste, domain.GoneSemPermissao} {
		if _, err := s.DB.Exec(ins, src, string(rune('a'+i)), now, r, now, now); err != nil {
			t.Fatalf("gone_reason %q: %v", r, err)
		}
	}
	if _, err := s.DB.Exec(ins, src, "z", now, "outro", now, now); err == nil {
		t.Fatal("gone_reason fora da lista foi aceito")
	}
}

func TestStartSweepReturnsRunning(t *testing.T) {
	s := newTestStore(t)
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	first, running, err := s.StartSweep("", now)
	if err != nil || running {
		t.Fatalf("primeira: running = %v, err = %v", running, err)
	}
	if first.ID == 0 || first.Status != "rodando" || !first.StartedAt.Equal(now) || first.FinishedAt != nil {
		t.Fatalf("primeira = %+v", first)
	}
	second, running, err := s.StartSweep("12", now.Add(time.Minute))
	if err != nil || !running {
		t.Fatalf("segunda: running = %v, err = %v", running, err)
	}
	if second.ID != first.ID || second.Scope != "" {
		t.Fatalf("segunda = %+v, quer a primeira %+v", second, first)
	}
}

func TestFinishSweepAndList(t *testing.T) {
	s := newTestStore(t)
	t0 := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	if last, err := s.LastSweep(false); err != nil || last != nil {
		t.Fatalf("sem varredura: %+v, %v", last, err)
	}
	sw, _, err := s.StartSweep("", t0)
	if err != nil {
		t.Fatal(err)
	}
	sw.Status = "ok"
	sw.Checked, sw.Fetched, sw.Added, sw.Updated, sw.ToReview, sw.Removed = 9, 5, 3, 1, 1, 2
	if err := s.FinishSweep(sw, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	sw2, _, err := s.StartSweep("7", t0.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	sw2.Status = "sem_conexao"
	sw2.Error = "sem conexão com o Confluence"
	if err := s.FinishSweep(sw2, t0.Add(time.Hour+time.Second)); err != nil {
		t.Fatal(err)
	}

	list, err := s.ListSweeps(10)
	if err != nil || len(list) != 2 {
		t.Fatalf("ListSweeps = %+v, %v", list, err)
	}
	if list[0].ID != sw2.ID || list[0].Scope != "7" || list[0].Error != "sem conexão com o Confluence" {
		t.Fatalf("mais nova primeiro: %+v", list[0])
	}
	got := list[1]
	if got.Status != "ok" || got.Checked != 9 || got.Fetched != 5 || got.Added != 3 || got.Updated != 1 ||
		got.ToReview != 1 || got.Removed != 2 || got.FinishedAt == nil || !got.FinishedAt.Equal(t0.Add(time.Minute)) {
		t.Fatalf("gravada = %+v", got)
	}
	last, err := s.LastSweep(false)
	if err != nil || last == nil || last.ID != sw2.ID {
		t.Fatalf("LastSweep(false) = %+v, %v", last, err)
	}
	last, err = s.LastSweep(true)
	if err != nil || last == nil || last.ID != sw.ID {
		t.Fatalf("LastSweep(true) = %+v, %v", last, err)
	}
}

func TestSweepsKeep50(t *testing.T) {
	s := newTestStore(t)
	t0 := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	var firstID, lastID int64
	for i := range 55 {
		sw, running, err := s.StartSweep("", t0.Add(time.Duration(i)*time.Minute))
		if err != nil || running {
			t.Fatalf("%d: running = %v, err = %v", i, running, err)
		}
		if i == 0 {
			firstID = sw.ID
		}
		lastID = sw.ID
		sw.Status = "ok"
		if err := s.FinishSweep(sw, t0.Add(time.Duration(i)*time.Minute+time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	var minID, maxID int64
	if err := s.DB.QueryRow(`SELECT count(*), min(id), max(id) FROM knowledge_sweeps`).Scan(&n, &minID, &maxID); err != nil {
		t.Fatal(err)
	}
	if n != 50 || minID != firstID+5 || maxID != lastID {
		t.Fatalf("count = %d, min = %d, max = %d (primeira %d, última %d)", n, minID, maxID, firstID, lastID)
	}
	if list, err := s.ListSweeps(3); err != nil || len(list) != 3 || list[0].ID != lastID {
		t.Fatalf("ListSweeps(3) = %+v, %v", list, err)
	}
}

func TestAsksLifecycle(t *testing.T) {
	s := newTestStore(t)
	p, err := s.CreateProject("api", "/w/api")
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	a, err := s.CreateAsk(domain.KnowledgeAsk{ProjectID: &p.ID, Question: "Qual o limite de retenção?", OnlyVerified: true,
		Agent: "claude", BlockIDs: []int64{3, 4}, StartedAt: t0})
	if err != nil {
		t.Fatal(err)
	}
	if a.ID == 0 || a.Status != "buscando" {
		t.Fatalf("criada = %+v", a)
	}
	if err := s.SetAskSource(a.ID); err != nil {
		t.Fatal(err)
	}
	fin := t0.Add(30 * time.Second)
	a.Status = "pronta"
	a.Answer = "São 30 dias [1]."
	a.Citations = []domain.AskCitation{{N: 1, BlockID: 4}}
	a.BlockIDs = []int64{3, 4, 9}
	a.Cost = "12.340 tokens"
	a.FinishedAt = &fin
	if err := s.FinishAsk(a); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetAsk(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ProjectID == nil || *got.ProjectID != p.ID || got.Question != "Qual o limite de retenção?" || !got.OnlyVerified ||
		got.Agent != "claude" || !got.WentToSource || got.Status != "pronta" || got.Answer != "São 30 dias [1]." ||
		len(got.Citations) != 1 || got.Citations[0] != (domain.AskCitation{N: 1, BlockID: 4}) ||
		len(got.BlockIDs) != 3 || got.BlockIDs[2] != 9 || got.Cost != "12.340 tokens" ||
		!got.StartedAt.Equal(t0) || got.FinishedAt == nil || !got.FinishedAt.Equal(fin) {
		t.Fatalf("lida = %+v", got)
	}

	// Sem projeto e sem blocos: listas vazias, não nil, e project_id nulo.
	b, err := s.CreateAsk(domain.KnowledgeAsk{Question: "Onde fica o runbook?", Agent: "kiro", StartedAt: t0.Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	gb, err := s.GetAsk(b.ID)
	if err != nil || gb.ProjectID != nil || gb.Citations == nil || gb.BlockIDs == nil || gb.FinishedAt != nil {
		t.Fatalf("sem projeto = %+v, %v", gb, err)
	}
	list, err := s.ListAsks(10)
	if err != nil || len(list) != 2 || list[0].ID != b.ID || list[1].ID != a.ID {
		t.Fatalf("ListAsks = %+v, %v", list, err)
	}
	if err := s.DeleteAsk(b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetAsk(b.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetAsk depois do delete: %v", err)
	}
	if err := s.DeleteAsk(b.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteAsk de novo: %v", err)
	}
	if err := s.FinishAsk(domain.KnowledgeAsk{ID: 999, Status: "erro"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("FinishAsk inexistente: %v", err)
	}
	if err := s.SetAskSource(999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SetAskSource inexistente: %v", err)
	}
}

func TestAsksKeep30(t *testing.T) {
	s := newTestStore(t)
	t0 := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	var firstID, lastID int64
	for i := range 33 {
		a, err := s.CreateAsk(domain.KnowledgeAsk{Question: "pergunta", Agent: "claude", StartedAt: t0.Add(time.Duration(i) * time.Minute)})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			firstID = a.ID
		}
		lastID = a.ID
	}
	var n int
	var minID, maxID int64
	if err := s.DB.QueryRow(`SELECT count(*), min(id), max(id) FROM knowledge_asks`).Scan(&n, &minID, &maxID); err != nil {
		t.Fatal(err)
	}
	if n != 30 || minID != firstID+3 || maxID != lastID {
		t.Fatalf("count = %d, min = %d, max = %d (primeira %d, última %d)", n, minID, maxID, firstID, lastID)
	}
}

func TestFailRunningAfterRestart(t *testing.T) {
	path := t.TempDir() + "/cockpit.db"
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	sw, _, err := s.StartSweep("", t0)
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.CreateAsk(domain.KnowledgeAsk{Question: "Qual o limite?", Agent: "claude", StartedAt: t0})
	if err != nil {
		t.Fatal(err)
	}
	// Uma pergunta já terminada não muda.
	done, err := s.CreateAsk(domain.KnowledgeAsk{Question: "Outra?", Agent: "claude", StartedAt: t0})
	if err != nil {
		t.Fatal(err)
	}
	done.Status = "pronta"
	done.FinishedAt = &t0
	if err := s.FinishAsk(done); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := t0.Add(5 * time.Minute)
	if err := s.FailRunningSweeps(now); err != nil {
		t.Fatal(err)
	}
	if err := s.FailRunningAsks(now); err != nil {
		t.Fatal(err)
	}
	last, err := s.LastSweep(false)
	if err != nil || last == nil || last.ID != sw.ID {
		t.Fatalf("LastSweep = %+v, %v", last, err)
	}
	if last.Status != "erro" || last.Error != "o Cockpit reiniciou" || last.FinishedAt == nil || !last.FinishedAt.Equal(now) {
		t.Fatalf("varredura = %+v", last)
	}
	ga, err := s.GetAsk(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ga.Status != "erro" || ga.Error != "o Cockpit reiniciou" || ga.FinishedAt == nil || !ga.FinishedAt.Equal(now) {
		t.Fatalf("pergunta = %+v", ga)
	}
	if gd, err := s.GetAsk(done.ID); err != nil || gd.Status != "pronta" || gd.Error != "" {
		t.Fatalf("pergunta pronta mudou: %+v, %v", gd, err)
	}
	next, running, err := s.StartSweep("", now)
	if err != nil || running || next.ID == sw.ID {
		t.Fatalf("próxima: %+v, running = %v, err = %v", next, running, err)
	}
}

func TestKnowledgeConnectionDefault(t *testing.T) {
	s := newTestStore(t)
	c, err := s.GetKnowledgeConnection()
	if err != nil || c.State != "sem_credencial" || c.Site != "" || c.Since != nil {
		t.Fatalf("padrão = %+v, %v", c, err)
	}
	since := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	want := domain.KnowledgeConnection{Site: "https://exemplo.atlassian.net", Account: "pessoa@exemplo.com", State: "sem_conexao", Since: &since}
	if err := s.PutKnowledgeConnection(want); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetKnowledgeConnection()
	if err != nil || got.Site != want.Site || got.Account != want.Account || got.State != want.State ||
		got.Since == nil || !got.Since.Equal(since) {
		t.Fatalf("lida = %+v, %v", got, err)
	}
}

// FailAsk fecha só a pergunta dada, e só se ela ainda está buscando.
func TestFailAsk(t *testing.T) {
	s := newTestStore(t)
	t0 := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	a, err := s.CreateAsk(domain.KnowledgeAsk{Question: "Qual o limite?", Agent: "claude", StartedAt: t0})
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.CreateAsk(domain.KnowledgeAsk{Question: "Outra?", Agent: "claude", StartedAt: t0})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FailAsk(a.ID, "não consegui gravar a resposta", t0); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetAsk(a.ID)
	if err != nil || got.Status != "erro" || got.Error != "não consegui gravar a resposta" || got.FinishedAt == nil {
		t.Fatalf("a = %+v (%v)", got, err)
	}
	if o, _ := s.GetAsk(other.ID); o.Status != "buscando" {
		t.Fatalf("a outra mudou: %+v", o)
	}
	// Já terminada: não muda. Inexistente: sem erro.
	if err := s.FailAsk(a.ID, "outro", t0); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetAsk(a.ID); got.Error != "não consegui gravar a resposta" {
		t.Fatalf("mudou a terminada: %+v", got)
	}
	if err := s.FailAsk(99999, "x", t0); err != nil {
		t.Fatal(err)
	}
}
