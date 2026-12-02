package store

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

func sp(s string) *string { return &s }

func fp(f float64) *float64 { return &f }

// webCard cria um card da web com o tipo dado.
func webCard(t *testing.T, s *Store, m Member, p Project, title, typ string) Card {
	t.Helper()
	c, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: title, Type: typ}, m.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// noEpico põe o card no épico (ou tira, com epic nil) por PatchCard.
func noEpico(t *testing.T, s *Store, m Member, key string, epic *int64) {
	t.Helper()
	if _, _, err := s.PatchCard(key, CardPatch{ParentID: &epic}, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
}

func colunaSQL(t *testing.T, s *Store, id int64, col domain.Column) {
	t.Helper()
	if _, err := s.DB.Exec(`UPDATE cards SET col = ? WHERE id = ?`, string(col), id); err != nil {
		t.Fatal(err)
	}
}

func colunaDe(t *testing.T, s *Store, key string) domain.Column {
	t.Helper()
	c, err := s.Card(key)
	if err != nil {
		t.Fatal(err)
	}
	return c.Column
}

func mudancas(t *testing.T, s *Store, id int64) map[string]Change {
	t.Helper()
	all, err := s.Changes(id)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]Change{}
	for _, ch := range all {
		out[ch.Field] = ch
	}
	return out
}

func TestPatch_CamposDaWebGravamEHistorico(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	e := webCard(t, s, m, p, "Épico", "epico")
	c := webCard(t, s, m, p, "Card", "")
	if c.Type != "tarefa" || c.Priority != "media" {
		t.Fatalf("padrões: %+v", c)
	}
	eid := &e.ID
	labels := []string{"y", "x"}
	got, chs, err := s.PatchCard(c.Key, CardPatch{
		Type: sp("historia"), ParentID: &eid, Priority: sp("alta"),
		Points: func() **float64 { v := fp(3); return &v }(), Labels: &labels,
	}, m.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	if got.Type != "historia" || got.Priority != "alta" || got.Points == nil || *got.Points != 3 ||
		got.ParentID == nil || *got.ParentID != e.ID || got.ParentKey != e.Key ||
		!reflect.DeepEqual(got.Labels, []string{"x", "y"}) {
		t.Fatalf("card = %+v", got)
	}
	if len(chs) != 5 {
		t.Fatalf("changes devolvidos = %+v", chs)
	}
	all, _ := s.Changes(c.ID)
	if len(all) != 5 {
		t.Fatalf("card_changes = %+v", all)
	}
	ch := mudancas(t, s, c.ID)
	want := map[string][2]string{
		"type":      {"tarefa", "historia"},
		"priority":  {"media", "alta"},
		"points":    {"", "3"},
		"labels":    {"", "x,y"},
		"parent_id": {"", e.Key},
	}
	for f, w := range want {
		if ch[f].Old != w[0] || ch[f].New != w[1] || ch[f].Origin != "web" || ch[f].MemberID != m.ID {
			t.Errorf("%s = %+v, quero %v", f, ch[f], w)
		}
	}

	// mesmos valores (labels em outra ordem): nada muda
	labels2 := []string{"x", "y"}
	_, chs, err = s.PatchCard(c.Key, CardPatch{Type: sp("historia"), ParentID: &eid, Priority: sp("alta"),
		Points: func() **float64 { v := fp(3); return &v }(), Labels: &labels2}, m.ID, "web", t0)
	if err != nil || len(chs) != 0 {
		t.Fatalf("sem mudança: %+v %v", chs, err)
	}
}

func TestPatch_PontosZeroESemPontos(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	c := webCard(t, s, m, p, "Card", "")
	set := func(v *float64) []Change {
		t.Helper()
		_, chs, err := s.PatchCard(c.Key, CardPatch{Points: &v}, m.ID, "web", t0)
		if err != nil {
			t.Fatal(err)
		}
		return chs
	}
	set(fp(3))
	chs := set(fp(0))
	if len(chs) != 1 || chs[0].Field != "points" || chs[0].Old != "3" || chs[0].New != "0" {
		t.Fatalf("3→0: %+v", chs)
	}
	got, _ := s.Card(c.Key)
	if got.Points == nil || *got.Points != 0 {
		t.Fatalf("pontos = %v", got.Points)
	}
	chs = set(nil)
	if len(chs) != 1 || chs[0].Old != "0" || chs[0].New != "" {
		t.Fatalf("0→nulo: %+v", chs)
	}
	got, _ = s.Card(c.Key)
	if got.Points != nil {
		t.Fatalf("pontos = %v", *got.Points)
	}
	if chs = set(fp(0.5)); len(chs) != 1 || chs[0].New != "0.5" {
		t.Fatalf("0.5: %+v", chs)
	}
}

func TestPatch_CardDoDispositivoRecusa(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "1")
	c := webCard(t, s, m, p, "Card", "")
	// Card avulso do dispositivo: dono e fora do backlog (o item trazido é de produto).
	if _, err := s.DB.Exec(`UPDATE cards SET owner_device_id = ?, backlog_at = NULL, backlog_by = NULL, backlog_rank = NULL WHERE id = ?`, d.ID, c.ID); err != nil {
		t.Fatal(err)
	}
	_, _, err := s.PatchCard(c.Key, CardPatch{Priority: sp("alta"), Title: sp("Outro")}, m.ID, "web", t0)
	if !errors.Is(err, ErrConflict) || !errors.Is(err, ErrDoDev) ||
		!strings.Contains(err.Error(), "tipo, épico, prioridade, pontos e labels deste card vêm do dev") {
		t.Fatalf("err = %v", err)
	}
	got, _ := s.Card(c.Key)
	if got.Priority != "media" || got.Title.Value != "Card" {
		t.Fatalf("gravou: %+v", got)
	}
	if all, _ := s.Changes(c.ID); len(all) != 0 {
		t.Fatalf("card_changes = %+v", all)
	}
	vazio := []string{}
	if _, chs, err := s.PatchCard(c.Key, CardPatch{Priority: sp("media"), Labels: &vazio}, m.ID, "web", t0); err != nil || len(chs) != 0 {
		t.Fatalf("igual ao atual: %+v %v", chs, err)
	}
	got, chs, err := s.PatchCard(c.Key, CardPatch{Title: sp("Outro")}, m.ID, "web", t0)
	if err != nil || got.Title.Value != "Outro" || len(chs) != 1 {
		t.Fatalf("só título: %+v %v", chs, err)
	}
}

func TestPatch_ValidacaoDoDominio(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "1")
	e := webCard(t, s, m, p, "Épico", "epico")
	e2 := webCard(t, s, m, p, "Outro épico", "epico")
	c := webCard(t, s, m, p, "Card", "")
	outro := webCard(t, s, m, p, "Outro", "")
	f1 := webCard(t, s, m, p, "F1", "")
	f2 := webCard(t, s, m, p, "F2", "")
	noEpico(t, s, m, f1.Key, &e.ID)
	noEpico(t, s, m, f2.Key, &e.ID)
	ed := webCard(t, s, m, p, "Épico do dev", "epico")
	if _, err := s.DB.Exec(`UPDATE cards SET owner_device_id = ? WHERE id = ?`, d.ID, ed.ID); err != nil {
		t.Fatal(err)
	}
	ec := webCard(t, s, m, p, "Épico cancelado", "epico")
	if _, err := s.Cancel(ec.Key, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	ptr := func(id int64) **int64 { v := &id; return &v }
	pts := func(f float64) **float64 { v := &f; return &v }
	lbl := func(l ...string) *[]string { return &l }
	for _, tc := range []struct {
		name  string
		key   string
		patch CardPatch
		kind  error
		frase string
	}{
		{"tipo", c.Key, CardPatch{Type: sp("xyz")}, ErrInvalid, "tipo inválido"},
		{"prioridade", c.Key, CardPatch{Priority: sp("x")}, ErrInvalid, "prioridade inválida"},
		{"pontos", c.Key, CardPatch{Points: pts(-1)}, ErrInvalid, "points não pode ser negativo"},
		{"label", c.Key, CardPatch{Labels: lbl("a b")}, ErrInvalid, "label sem espaços"},
		{"pai não épico", c.Key, CardPatch{ParentID: ptr(outro.ID)}, ErrInvalid, "o pai precisa ser um épico"},
		{"épico com pai", e2.Key, CardPatch{ParentID: ptr(e.ID)}, ErrInvalid, "um épico não pode ter pai"},
		{"deixar de ser épico", e.Key, CardPatch{Type: sp("tarefa")}, ErrInvalid, "remova as 2 filhas do épico antes"},
		{"pai do dispositivo", c.Key, CardPatch{ParentID: ptr(ed.ID)}, ErrConflict, "este épico vem do dev; só cards do dev entram nele"},
		{"épico cancelado", c.Key, CardPatch{ParentID: ptr(ec.ID)}, ErrInvalid, "o épico está cancelado"},
		{"épico inexistente", c.Key, CardPatch{ParentID: ptr(9999)}, ErrInvalid, "épico não encontrado"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := s.PatchCard(tc.key, tc.patch, m.ID, "web", t0)
			if !errors.Is(err, tc.kind) || !strings.Contains(err.Error(), tc.frase) {
				t.Fatalf("err = %v, quero %v com %q", err, tc.kind, tc.frase)
			}
		})
	}
	labels := make([]string, 201)
	for i := range labels {
		labels[i] = "l" + strings.Repeat("x", i%40) + string(rune('a'+i/40))
	}
	if _, _, err := s.PatchCard(c.Key, CardPatch{Labels: &labels}, m.ID, "web", t0); !errors.Is(err, ErrInvalid) ||
		!strings.Contains(err.Error(), "no máximo 200 labels") {
		t.Fatalf("201 labels: %v", err)
	}
	if all, _ := s.Changes(c.ID); len(all) != 0 {
		t.Fatalf("gravou: %+v", all)
	}
	if _, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "x", ParentID: &ec.ID}, m.ID, "web", t0); !errors.Is(err, ErrInvalid) ||
		!strings.Contains(err.Error(), "o épico está cancelado") {
		t.Fatalf("criar no épico cancelado: %v", err)
	}
	nenhum := int64(9999)
	if _, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "x", ParentID: &nenhum}, m.ID, "web", t0); !errors.Is(err, ErrInvalid) ||
		!strings.Contains(err.Error(), "épico não encontrado") {
		t.Fatalf("criar em épico inexistente: %v", err)
	}
	// a filha que já estava no épico depois cancelado continua editável
	if _, err := s.Cancel(e.Key, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.PatchCard(f2.Key, CardPatch{Priority: sp("alta")}, m.ID, "web", t0); err != nil {
		t.Fatalf("filha de épico cancelado: %v", err)
	}
	// tipo epico e sair do épico no mesmo patch passa
	var nada *int64
	if _, _, err := s.PatchCard(f1.Key, CardPatch{Type: sp("epico"), ParentID: &nada}, m.ID, "web", t0); err != nil {
		t.Fatalf("vira épico saindo do pai: %v", err)
	}
}

func TestPatch_FilhaDeEpicoAdotadoPeloDev(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "1")
	e := webCard(t, s, m, p, "Épico", "epico")
	c := webCard(t, s, m, p, "Filha", "")
	noEpico(t, s, m, c.Key, &e.ID)
	// o épico da web foi adotado por um dispositivo depois
	if _, err := s.DB.Exec(`UPDATE cards SET owner_device_id = ? WHERE id = ?`, d.ID, e.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.PatchCard(c.Key, CardPatch{Priority: sp("alta")}, m.ID, "web", t0); err != nil {
		t.Fatalf("prioridade da filha: %v", err)
	}
	noEpico(t, s, m, c.Key, nil)
	_, _, err := s.PatchCard(c.Key, CardPatch{ParentID: func() **int64 { v := &e.ID; return &v }()}, m.ID, "web", t0)
	if !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), "este épico vem do dev") {
		t.Fatalf("voltar ao épico do dev: %v", err)
	}
}

func TestEpicoDaWeb_ColunaSegueFilhas(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	e := webCard(t, s, m, p, "Épico", "epico")
	if e.Column != domain.Backlog {
		t.Fatalf("sem filhas: %s", e.Column)
	}
	a := webCard(t, s, m, p, "A", "")
	b := webCard(t, s, m, p, "B", "")
	c := webCard(t, s, m, p, "C", "")
	colunaSQL(t, s, a.ID, domain.EmAndamento)
	noEpico(t, s, m, a.Key, &e.ID)
	if col := colunaDe(t, s, e.Key); col != domain.EmAndamento {
		t.Fatalf("filha em andamento: %s", col)
	}
	colunaSQL(t, s, a.ID, domain.Concluido)
	colunaSQL(t, s, b.ID, domain.Concluido)
	noEpico(t, s, m, b.Key, &e.ID)
	if col := colunaDe(t, s, e.Key); col != domain.Revisao {
		t.Fatalf("filhas concluídas: %s", col)
	}
	noEpico(t, s, m, a.Key, nil)
	if col := colunaDe(t, s, e.Key); col != domain.Revisao {
		t.Fatalf("depois de sair a primeira: %s", col)
	}
	noEpico(t, s, m, c.Key, &e.ID)
	if col := colunaDe(t, s, e.Key); col != domain.EmAndamento {
		t.Fatalf("filha em backlog: %s", col)
	}
	ch := mudancas(t, s, e.ID)
	if ch["column"].Old != string(domain.Revisao) || ch["column"].New != string(domain.EmAndamento) {
		t.Fatalf("última mudança de coluna = %+v", ch["column"])
	}
}

func TestEpicoDaWeb_SaiDeUmEntraNoutro(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	e1 := webCard(t, s, m, p, "E1", "epico")
	e2 := webCard(t, s, m, p, "E2", "epico")
	a := webCard(t, s, m, p, "A", "")
	colunaSQL(t, s, a.ID, domain.EmAndamento)
	noEpico(t, s, m, a.Key, &e1.ID)
	noEpico(t, s, m, a.Key, &e2.ID)
	if col := colunaDe(t, s, e1.Key); col != domain.Backlog {
		t.Fatalf("épico que perdeu a filha: %s", col)
	}
	if col := colunaDe(t, s, e2.Key); col != domain.EmAndamento {
		t.Fatalf("épico que ganhou a filha: %s", col)
	}
}

func TestEpicoDaWeb_CriarDentroEVirarEpico(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	e := webCard(t, s, m, p, "Épico", "epico")
	a := webCard(t, s, m, p, "A", "")
	colunaSQL(t, s, a.ID, domain.Concluido)
	noEpico(t, s, m, a.Key, &e.ID)
	if col := colunaDe(t, s, e.Key); col != domain.Revisao {
		t.Fatalf("antes: %s", col)
	}
	c, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "Nova", Type: "bug", ParentID: &e.ID,
		Priority: "baixa", Points: fp(2), Labels: []string{"b", "a", "b"}}, m.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	if c.Type != "bug" || c.Priority != "baixa" || c.Points == nil || *c.Points != 2 ||
		c.ParentKey != e.Key || !reflect.DeepEqual(c.Labels, []string{"a", "b"}) {
		t.Fatalf("card = %+v", c)
	}
	if col := colunaDe(t, s, e.Key); col != domain.EmAndamento {
		t.Fatalf("criada em backlog dentro do épico: %s", col)
	}
	for _, in := range []NewCard{
		{ProjectID: &p.ID, Title: "x", Type: "xyz"},
		{ProjectID: &p.ID, Title: "x", Priority: "x"},
		{ProjectID: &p.ID, Title: "x", Points: fp(-1)},
		{ProjectID: &p.ID, Title: "x", Labels: []string{"a b"}},
		{ProjectID: &p.ID, Title: "x", Type: "epico", ParentID: &e.ID},
		{ProjectID: &p.ID, Title: "x", ParentID: &a.ID},
	} {
		if _, err := s.CreateCard(in, m.ID, "web", t0); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: err = %v", in, err)
		}
	}

	// card pausado que vira épico recalcula a própria coluna (sem filhas: Backlog)
	x := webCard(t, s, m, p, "X", "")
	colunaSQL(t, s, x.ID, domain.Pausado)
	got, _, err := s.PatchCard(x.Key, CardPatch{Type: sp("epico")}, m.ID, "web", t0)
	if err != nil || got.Column != domain.Backlog {
		t.Fatalf("vira épico: %s %v", got.Column, err)
	}
}

func TestEpicoDaWeb_AprovarEDevolver(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	e := webCard(t, s, m, p, "Épico", "epico")
	a := webCard(t, s, m, p, "A", "")
	colunaSQL(t, s, a.ID, domain.Concluido)
	noEpico(t, s, m, a.Key, &e.ID)
	if col := colunaDe(t, s, e.Key); col != domain.Revisao {
		t.Fatalf("antes: %s", col)
	}
	_, _, err := s.Return(e.Key, "por quê?", m.ID, "web", t0)
	if !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), "a coluna do épico segue as filhas") {
		t.Fatalf("devolver épico: %v", err)
	}
	if qs, _ := s.Questions(e.ID); len(qs) != 0 {
		t.Fatalf("gravou pergunta: %+v", qs)
	}
	got, err := s.Approve(e.Key, m.ID, "web", t0)
	if err != nil || got.Column != domain.Concluido {
		t.Fatalf("aprovar: %s %v", got.Column, err)
	}
}

func TestEpicoDaWeb_AprovarFilhaRecalcula(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	e := webCard(t, s, m, p, "Épico", "epico")
	a := webCard(t, s, m, p, "A", "")
	b := webCard(t, s, m, p, "B", "")
	colunaSQL(t, s, a.ID, domain.Concluido)
	colunaSQL(t, s, b.ID, domain.Revisao)
	noEpico(t, s, m, a.Key, &e.ID)
	noEpico(t, s, m, b.Key, &e.ID)
	if col := colunaDe(t, s, e.Key); col != domain.EmAndamento {
		t.Fatalf("antes: %s", col)
	}
	if _, err := s.Approve(b.Key, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	if col := colunaDe(t, s, e.Key); col != domain.Revisao {
		t.Fatalf("depois de aprovar a filha: %s", col)
	}
	if _, err := s.Approve(e.Key, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	colunaSQL(t, s, b.ID, domain.Revisao)
	if _, _, err := s.Return(b.Key, "falta X", m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	if col := colunaDe(t, s, e.Key); col != domain.EmAndamento {
		t.Fatalf("depois de devolver a filha: %s", col)
	}
}

func TestEpicoDaWeb_FilhaCanceladaNaoConta(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	e := webCard(t, s, m, p, "Épico", "epico")
	a := webCard(t, s, m, p, "A", "")
	b := webCard(t, s, m, p, "B", "")
	colunaSQL(t, s, a.ID, domain.Concluido)
	noEpico(t, s, m, a.Key, &e.ID)
	noEpico(t, s, m, b.Key, &e.ID)
	if col := colunaDe(t, s, e.Key); col != domain.EmAndamento {
		t.Fatalf("antes: %s", col)
	}
	if _, err := s.Cancel(b.Key, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	if col := colunaDe(t, s, e.Key); col != domain.Revisao {
		t.Fatalf("depois de cancelar: %s", col)
	}
}

// Card criado pela web: os campos entram sem histórico; a mudança seguinte grava.
func TestCriarPelaWeb_SemHistoricoDosCampos(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	e := webCard(t, s, m, p, "Épico", "epico")
	c, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "C", Type: "historia", Priority: "alta", Points: fp(2),
		Labels: []string{"a"}, ParentID: &e.ID}, m.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	campos := []string{"type", "priority", "points", "labels", "parent_id"}
	ch := mudancas(t, s, c.ID)
	for _, f := range campos {
		if _, ok := ch[f]; ok {
			t.Fatalf("gravou %s na criação: %+v", f, ch[f])
		}
	}
	var nada *int64
	if _, _, err := s.PatchCard(c.Key, CardPatch{Type: sp("bug"), Priority: sp("baixa"),
		Points: func() **float64 { v := fp(3); return &v }(), Labels: &[]string{"b"}, ParentID: &nada}, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	ch = mudancas(t, s, c.ID)
	for _, f := range campos {
		if _, ok := ch[f]; !ok {
			t.Fatalf("mudança de %s sem histórico: %+v", f, ch)
		}
	}
}

// P3 vale só para o épico da web: o épico do dispositivo segue o retrato e
// aprova e devolve como qualquer card.
func TestEpicoDoDispositivo_AprovarEDevolver(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	mk := func(id int64) Card {
		ep := retrato(p, domain.Revisao)
		ep.Type = sp("epico")
		e := envia(t, s, d, m, id, ep, t0)
		fi := retrato(p, domain.Backlog)
		fi.EpicKey = sp(e.Key)
		envia(t, s, d, m, id+100, fi, t0)
		return e
	}
	e1, e2 := mk(1), mk(2)
	if got, _, err := s.Return(e1.Key, "por quê?", m.ID, "web", t0); err != nil || got.Column != domain.Pausado {
		t.Fatalf("devolver épico do dispositivo: %s %v", got.Column, err)
	}
	if got, err := s.Approve(e2.Key, m.ID, "web", t0); err != nil || got.Column != domain.Concluido {
		t.Fatalf("aprovar épico do dispositivo com filha pendente: %s %v", got.Column, err)
	}
}
