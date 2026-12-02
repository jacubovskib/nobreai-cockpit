package store

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// antesDoScrum abre um banco com as migrações até a 003 (antes da camada
// Scrum), com o mesmo DSN do Open.
func antesDoScrum(t *testing.T) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "team.db")
	dsn := "file:" + path + "?_txlock=immediate&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	s := &Store{DB: db}
	t.Cleanup(func() { s.Close() })
	if err := s.migrateUpTo(3); err != nil {
		t.Fatal(err)
	}
	return s
}

func execOK(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func execErr(t *testing.T, db *sql.DB, motivo, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err == nil {
		t.Errorf("%s: esperava erro", motivo)
	}
}

type colInfo struct {
	typ     string
	notnull int
	dflt    sql.NullString
}

func colunas(t *testing.T, db *sql.DB, table string) map[string]colInfo {
	t.Helper()
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]colInfo{}
	for rows.Next() {
		var cid, pk int
		var name string
		var c colInfo
		if err := rows.Scan(&cid, &name, &c.typ, &c.notnull, &c.dflt, &pk); err != nil {
			t.Fatal(err)
		}
		out[name] = c
	}
	return out
}

// insCard grava um card só com as colunas obrigatórias de 001; o resto vai
// por UPDATE no teste.
const insCard = `INSERT INTO cards(key, project_id, title, title_at, title_by, title_origin, goal_at, goal_by, goal_origin,
 done_when_at, done_when_by, done_when_origin, created_by, created_origin, created_at)
 VALUES (?,1,?,?,1,'web',?,1,'web',?,1,'web',?,'web',?)`

func baseAntes(t *testing.T, db *sql.DB, ts string) {
	t.Helper()
	execOK(t, db, `INSERT INTO members(email, name, role, password_hash, created_at) VALUES ('a@x.com','Ana','admin','h',?)`, ts)
	execOK(t, db, `INSERT INTO members(email, name, role, password_hash, created_at) VALUES ('b@x.com','Bruno','membro','h',?)`, ts)
	execOK(t, db, `INSERT INTO projects(name, repo_url, created_at) VALUES ('App','github.com/o/a',?)`, ts)
	execOK(t, db, `INSERT INTO devices(member_id, name, token_hash, created_at) VALUES (2,'pc','th',?)`, ts)
}

func TestMigracaoScrum_PreservaCards(t *testing.T) {
	s := antesDoScrum(t)
	db := s.DB
	ts := fmtTime(t0)
	baseAntes(t, db, ts)
	execOK(t, db, insCard, "APP-1", "épico", ts, ts, ts, 1, ts)
	execOK(t, db, `UPDATE cards SET type = 'epico' WHERE id = 1`)
	execOK(t, db, insCard, "APP-2", "dev", ts, ts, ts, 2, ts)
	execOK(t, db, `UPDATE cards SET owner_device_id = 1, local_card_id = 7, dev_json = '{"summary":"x"}',
 live = 1, synced_at = ?, sync_stopped_at = ?, server_move_from = 'revisao', type = 'historia', parent_id = 1,
 priority = 'alta', points = 3.5, assignee_id = 2, assigned_by = 1, assigned_at = ?, col = 'em_andamento',
 canceled_at = NULL WHERE id = 2`, ts, ts, ts)
	execOK(t, db, `INSERT INTO card_changes(card_id, member_id, field, old, new, origin, at) VALUES (2,1,'title','a','b','web',?)`, ts)
	execOK(t, db, `INSERT INTO questions(card_id, author_id, text, origin, asked_by_side, addressed_to, created_at, device_id, local_id)
 VALUES (2,2,'e aí?','sync','dev','product',?,1,3)`, ts)
	execOK(t, db, `INSERT INTO card_labels(card_id, label) VALUES (2, 'loja')`)
	antes := colunas(t, db, "cards")

	if err := s.migrate(); err != nil {
		t.Fatalf("migrar: %v", err)
	}

	var (
		id, ownerDev, localID, live, parentID, assignee int
		key, devJSON, synced, stopped, moveFrom         string
		typ, prio, col                                  string
		points                                          float64
	)
	err := db.QueryRow(`SELECT id, key, owner_device_id, local_card_id, dev_json, live, synced_at, sync_stopped_at,
 server_move_from, type, parent_id, priority, points, assignee_id, col FROM cards WHERE key = 'APP-2'`).Scan(
		&id, &key, &ownerDev, &localID, &devJSON, &live, &synced, &stopped, &moveFrom, &typ, &parentID, &prio, &points, &assignee, &col)
	if err != nil {
		t.Fatal(err)
	}
	if id != 2 || ownerDev != 1 || localID != 7 || devJSON != `{"summary":"x"}` || live != 1 || synced != ts ||
		stopped != ts || moveFrom != "revisao" || typ != "historia" || parentID != 1 || prio != "alta" ||
		points != 3.5 || assignee != 2 || col != "em_andamento" {
		t.Errorf("card mudou: id=%d dev=%d local=%d json=%s live=%d synced=%s stopped=%s move=%s type=%s parent=%d prio=%s pts=%v assignee=%d col=%s",
			id, ownerDev, localID, devJSON, live, synced, stopped, moveFrom, typ, parentID, prio, points, assignee, col)
	}
	var nLabels, nChanges, nQuestions int
	db.QueryRow(`SELECT COUNT(*) FROM card_labels WHERE card_id = 2`).Scan(&nLabels)
	db.QueryRow(`SELECT COUNT(*) FROM card_changes WHERE card_id = 2`).Scan(&nChanges)
	db.QueryRow(`SELECT COUNT(*) FROM questions WHERE card_id = 2`).Scan(&nQuestions)
	if nLabels != 1 || nChanges != 1 || nQuestions != 1 {
		t.Errorf("labels=%d changes=%d questions=%d", nLabels, nChanges, nQuestions)
	}

	// Colunas antigas: mesmo tipo, NOT NULL e padrão; só project_id passa a aceitar NULL.
	depois := colunas(t, db, "cards")
	for name, a := range antes {
		d, ok := depois[name]
		if !ok {
			t.Errorf("coluna %s sumiu", name)
			continue
		}
		if name == "project_id" {
			a.notnull = 0
		}
		if a != d {
			t.Errorf("coluna %s: antes %+v, depois %+v", name, a, d)
		}
	}
	novas := map[string]colInfo{
		"backlog_at":    {typ: "TEXT"},
		"backlog_by":    {typ: "INTEGER"},
		"backlog_rank":  {typ: "REAL"},
		"story_id":      {typ: "INTEGER"},
		"local_key":     {typ: "TEXT", notnull: 1, dflt: sql.NullString{String: "''", Valid: true}},
		"accepted_at":   {typ: "TEXT"},
		"accepted_by":   {typ: "INTEGER"},
		"created_via":   {typ: "TEXT", notnull: 1, dflt: sql.NullString{String: "''", Valid: true}},
		"epic_color":    {typ: "TEXT", notnull: 1, dflt: sql.NullString{String: "''", Valid: true}},
		"target_sprint": {typ: "INTEGER"},
	}
	for name, want := range novas {
		if got, ok := depois[name]; !ok || got != want {
			t.Errorf("coluna nova %s = %+v (existe=%v), esperava %+v", name, got, ok, want)
		}
	}
	if len(depois) != len(antes)+len(novas) {
		t.Errorf("cards tem %d colunas, esperava %d", len(depois), len(antes)+len(novas))
	}

	rows, err := db.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		t.Error("foreign_key_check devolveu linhas")
	}
	rows.Close()
	var fk int
	if err := db.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil || fk != 1 {
		t.Errorf("foreign_keys = %d, err = %v", fk, err)
	}
	for _, idx := range []string{"idx_cards_project", "idx_cards_assignee", "idx_cards_device_local", "idx_cards_parent", "idx_cards_story"} {
		var n int
		db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ? AND tbl_name = 'cards'`, idx).Scan(&n)
		if n != 1 {
			t.Errorf("índice %s ausente", idx)
		}
	}

	// project_id nulo passa; key repetida, CHECKs e FKs continuam valendo.
	semProjeto := `INSERT INTO cards(key, project_id, title_at, title_by, title_origin, goal_at, goal_by, goal_origin,
 done_when_at, done_when_by, done_when_origin, created_by, created_origin, created_at, type, priority, col)
 VALUES (?,NULL,?,1,'web',?,1,'web',?,1,'web',1,'web',?,?,?,?)`
	execOK(t, db, semProjeto, "APP-3", ts, ts, ts, ts, "historia", "media", "backlog")
	var pid sql.NullInt64
	if err := db.QueryRow(`SELECT project_id FROM cards WHERE key = 'APP-3'`).Scan(&pid); err != nil || pid.Valid {
		t.Errorf("project_id = %+v, err = %v", pid, err)
	}
	execErr(t, db, "key repetida", semProjeto, "APP-3", ts, ts, ts, ts, "historia", "media", "backlog")
	execErr(t, db, "type inválido", semProjeto, "APP-4", ts, ts, ts, ts, "x", "media", "backlog")
	execErr(t, db, "priority inválida", semProjeto, "APP-5", ts, ts, ts, ts, "tarefa", "x", "backlog")
	execErr(t, db, "col inválida", semProjeto, "APP-6", ts, ts, ts, ts, "tarefa", "media", "x")
	execErr(t, db, "mesmo dispositivo e id local", `UPDATE cards SET owner_device_id = 1, local_card_id = 7 WHERE key = 'APP-1'`)
	execErr(t, db, "story_id inexistente", `UPDATE cards SET story_id = 999 WHERE key = 'APP-1'`)
	execErr(t, db, "projeto inexistente", `UPDATE cards SET project_id = 999 WHERE key = 'APP-1'`)
	execErr(t, db, "label de card inexistente", `INSERT INTO card_labels(card_id, label) VALUES (999, 'x')`)
}

func TestMigracaoScrum_Unicos(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	db := s.DB
	ts := fmtTime(t0)
	insSprint := `INSERT INTO sprints(number, name, state, created_at, created_by) VALUES (?, ?, ?, ?, ?)`
	execOK(t, db, insSprint, 1, "Sprint 1", "encerrado", ts, m.ID)
	execOK(t, db, insSprint, 2, "Sprint 2", "encerrado", ts, m.ID)
	execOK(t, db, insSprint, 3, "Sprint 3", "ativo", ts, m.ID)
	execOK(t, db, insSprint, 4, "Sprint 4", "planejado", ts, m.ID)
	execErr(t, db, "segundo planejado", insSprint, 5, "Sprint 5", "planejado", ts, m.ID)
	execErr(t, db, "segundo ativo", insSprint, 6, "Sprint 6", "ativo", ts, m.ID)
	execErr(t, db, "número repetido", insSprint, 4, "Sprint 4b", "encerrado", ts, m.ID)
	execErr(t, db, "estado inválido", insSprint, 7, "Sprint 7", "x", ts, m.ID)

	c, err := s.CreateCard(NewCard{ProjectID: &[]int64{1}[0], Title: "A"}, m.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	insItem := `INSERT INTO sprint_items(sprint_id, card_id, added_at, added_by, removed_at) VALUES (?, ?, ?, ?, ?)`
	execOK(t, db, insItem, 3, c.ID, ts, m.ID, nil)
	execErr(t, db, "segunda linha aberta", insItem, 4, c.ID, ts, m.ID, nil)
	execOK(t, db, insItem, 2, c.ID, ts, m.ID, ts)

	execErr(t, db, "forecast_mode inválido", `UPDATE settings SET forecast_mode = 'x' WHERE id = 1`)
	execOK(t, db, `UPDATE settings SET forecast_mode = 'pontos' WHERE id = 1`)
}

func TestMigracaoScrum_Padroes(t *testing.T) {
	s := novo(t)
	var tz, mode string
	var days int
	var po sql.NullInt64
	if err := s.DB.QueryRow(`SELECT timezone, sprint_days, forecast_mode, po_member_id FROM settings WHERE id = 1`).Scan(&tz, &days, &mode, &po); err != nil {
		t.Fatal(err)
	}
	if tz != "America/Sao_Paulo" || days != 14 || mode != "nenhuma" || po.Valid {
		t.Errorf("settings = %s, %d, %s, %+v", tz, days, mode, po)
	}
	for table, cols := range map[string][]string{
		"questions":       {"asked_at"},
		"sprints":         {"number", "name", "goal", "state", "scrum_master_id", "ai_budget_usd", "started_at", "ended_at", "start_date", "end_date", "committed_points", "committed_unestimated", "delivered_points", "created_at", "created_by"},
		"sprint_items":    {"sprint_id", "card_id", "added_at", "added_by", "removed_at", "removed_by", "removed_reason", "committed", "carried_from"},
		"criteria":        {"card_id", "pos", "text", "checked_at", "checked_by", "checked_origin", "note", "note_card_id", "created_at", "removed_at"},
		"milestones":      {"name", "created_at"},
		"milestone_epics": {"milestone_id", "card_id"},
	} {
		got := colunas(t, s.DB, table)
		for _, c := range cols {
			if _, ok := got[c]; !ok {
				t.Errorf("%s.%s ausente", table, c)
			}
		}
	}
}

func TestMigracaoScrum_CardsDaWebViramItens(t *testing.T) {
	s := antesDoScrum(t)
	db := s.DB
	baseAntes(t, db, fmtTime(t0))
	at := func(min int) string { return fmtTime(t0.Add(time.Duration(min) * time.Minute)) }
	// A ordem de created_at não é a dos ids; o épico e o cancelado vêm antes
	// de um item, para que um filtro errado apareça no rank.
	cards := []struct {
		key     string
		created string
		by      int
	}{
		{"APP-1", at(30), 1}, // web, segundo item (empata em created_at com APP-5, id menor)
		{"APP-2", at(5), 2},  // web, cancelado
		{"APP-3", at(1), 1},  // web, épico
		{"APP-4", at(10), 2}, // web, primeiro item
		{"APP-5", at(30), 2}, // web, terceiro item (empate desfeito pelo id)
		{"APP-6", at(0), 2},  // sincronizado
	}
	for _, c := range cards {
		execOK(t, db, insCard, c.key, c.key, c.created, c.created, c.created, c.by, c.created)
	}
	execOK(t, db, `UPDATE cards SET canceled_at = ? WHERE key = 'APP-2'`, at(40))
	execOK(t, db, `UPDATE cards SET type = 'epico' WHERE key = 'APP-3'`)
	execOK(t, db, `UPDATE cards SET owner_device_id = 1, local_card_id = 1 WHERE key = 'APP-6'`)
	// Pronto quando em texto: nos itens vira o primeiro critério (D17); fora
	// de item, fica.
	for key, done := range map[string]string{"APP-4": " baixa o CSV ", "APP-1": "  ", "APP-3": "épico pronto", "APP-2": "cancelado", "APP-6": "do dev"} {
		execOK(t, db, `UPDATE cards SET done_when = ? WHERE key = ?`, done, key)
	}

	if err := s.migrate(); err != nil {
		t.Fatalf("migrar: %v", err)
	}

	crit, err := db.Query(`SELECT c.key, k.pos, k.text, k.created_at, k.removed_at IS NULL FROM criteria k JOIN cards c ON c.id = k.card_id`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for crit.Next() {
		var key, text, created string
		var pos int
		var vivo bool
		if err := crit.Scan(&key, &pos, &text, &created, &vivo); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%s %d %q %s %v", key, pos, text, created, vivo))
	}
	crit.Close()
	if len(got) != 1 || got[0] != fmt.Sprintf("APP-4 0 %q %s true", "baixa o CSV", at(10)) {
		t.Fatalf("critérios = %v", got)
	}
	for key, want := range map[string]string{"APP-4": "", "APP-1": "", "APP-5": "", "APP-3": "épico pronto", "APP-2": "cancelado", "APP-6": "do dev"} {
		var done string
		if err := db.QueryRow(`SELECT done_when FROM cards WHERE key = ?`, key).Scan(&done); err != nil || done != want {
			t.Errorf("%s: done_when = %q, quer %q (%v)", key, done, want, err)
		}
	}
	var mudancas int
	db.QueryRow(`SELECT COUNT(*) FROM card_changes`).Scan(&mudancas)
	if mudancas != 0 {
		t.Errorf("a migração não grava histórico: %d", mudancas)
	}

	want := map[string]float64{"APP-4": 1, "APP-1": 2, "APP-5": 3}
	rows, err := db.Query(`SELECT key, created_at, created_by, backlog_at, backlog_by, backlog_rank FROM cards ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var key, created string
		var by int
		var bAt sql.NullString
		var bBy sql.NullInt64
		var rank sql.NullFloat64
		if err := rows.Scan(&key, &created, &by, &bAt, &bBy, &rank); err != nil {
			t.Fatal(err)
		}
		r, item := want[key]
		if !item {
			if bAt.Valid || bBy.Valid || rank.Valid {
				t.Errorf("%s não devia virar item: %+v %+v %+v", key, bAt, bBy, rank)
			}
			continue
		}
		if bAt.String != created || bBy.Int64 != int64(by) || rank.Float64 != r || !rank.Valid {
			t.Errorf("%s: backlog_at=%+v backlog_by=%+v rank=%+v, esperava %s, %d, %v", key, bAt, bBy, rank, created, by, r)
		}
	}
}
