package store

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/blocks"
)

// searchFix é o banco das seis páginas, cada uma com a palavra "comum" e uma
// palavra própria. Os campos são os ids dos blocos.
type searchFix struct {
	e                *kEnv
	eng              int64   // o item global ENG
	a, b, c, eco, f  int64   // um bloco de cada página (eco é o arquivado de E)
	aAll, eAll, bAll []int64 // todos os blocos de A, os não arquivados de E e os de B
	cDoc, eDoc       int64
}

// newSearchFix monta:
//   - A: verificado, global (ENG);
//   - B: para_revisar/mudou_muito (o título mudou na v2);
//   - C: sumiu;
//   - D: recusado (sem blocos);
//   - E: verificado (OPS), com o bloco "eco" arquivado;
//   - F: busca/fora_da_base, sem item (global).
func newSearchFix(t *testing.T) *searchFix {
	t.Helper()
	e := newKEnv(t)
	eng := e.interest(nil, "espaco", "ENG")
	ops := e.interest(nil, "espaco", "OPS")
	fx := &searchFix{e: e, eng: eng.ID}

	aDoc := e.apply(e.input("A", 1, "Página A", kBlocks("comum alfa um", "comum alfa dois"), "base", eng.ID), kNow, ApplyNovo)
	bDoc := e.apply(e.input("B", 1, "Página B", kBlocks("comum bravo"), "base", eng.ID), kNow, ApplyNovo)
	e.apply(e.input("B", 2, "Página B nova", kBlocks("comum bravo nova"), "base", eng.ID), kNow, ApplyParaRevisar)
	fx.cDoc = e.apply(e.input("C", 1, "Página C", kBlocks("comum charlie"), "base", eng.ID), kNow, ApplyNovo)
	dDoc := e.apply(e.input("D", 1, "Página D", kBlocks("comum delta"), "base", eng.ID), kNow, ApplyNovo)
	in := e.input("E", 1, "Página E", kBlocks("comum echo", "comum eco"), "base", ops.ID)
	in.SpaceKey = "OPS"
	fx.eDoc = e.apply(in, kNow, ApplyNovo)
	fDoc := e.apply(e.input("F", 1, "Página F", kBlocks("comum foxtrot"), "busca"), kNow, ApplyParaRevisar)

	_, cur, _ := e.doc(aDoc)
	fx.aAll = ids(cur)
	fx.a = cur[0].ID
	_, cur, _ = e.doc(bDoc)
	fx.bAll = ids(cur)
	fx.b = cur[0].ID
	_, cur, _ = e.doc(fx.cDoc)
	fx.c = cur[0].ID
	_, cur, _ = e.doc(fx.eDoc)
	fx.eAll = []int64{cur[0].ID}
	fx.eco = cur[1].ID
	_, cur, _ = e.doc(fDoc)
	fx.f = cur[0].ID

	if err := e.s.MarkGone(fx.cDoc, domain.GoneNaoExiste, kNow); err != nil {
		t.Fatal(err)
	}
	e.review(dDoc, "tirar")
	if err := e.s.ArchiveBlock(fx.eco, true); err != nil {
		t.Fatal(err)
	}
	return fx
}

func (fx *searchFix) search(q KnowledgeQuery) []domain.KnowledgeBlock {
	fx.e.t.Helper()
	bs, err := fx.e.s.SearchKnowledge(q)
	if err != nil {
		fx.e.t.Fatalf("SearchKnowledge(%+v): %v", q, err)
	}
	if bs == nil {
		fx.e.t.Fatalf("SearchKnowledge(%+v) devolveu nil", q)
	}
	return bs
}

// sortedIDs são os ids dos blocos em ordem, para comparar conjuntos.
func sortedIDs(bs []domain.KnowledgeBlock) []int64 {
	out := ids(bs)
	slices.Sort(out)
	return out
}

func sorted(xs ...[]int64) []int64 {
	var out []int64
	for _, x := range xs {
		out = append(out, x...)
	}
	slices.Sort(out)
	return out
}

func TestSearchVerifiedOnly(t *testing.T) {
	fx := newSearchFix(t)
	got := sortedIDs(fx.search(KnowledgeQuery{FTS: blocks.FTSQuery("comum")}))
	if want := sorted(fx.aAll, fx.eAll); !reflect.DeepEqual(got, want) {
		t.Fatalf("Verificados = %v, quero %v (A e E sem o eco)", got, want)
	}
	// R20: a página sumida sai das buscas Verificadas, mesmo pela palavra dela.
	if bs := fx.search(KnowledgeQuery{FTS: blocks.FTSQuery("charlie"), AllScopes: true}); len(bs) != 0 {
		t.Fatalf("página sumida ainda aparece: %v", ids(bs))
	}
	if bs := fx.search(KnowledgeQuery{FTS: blocks.FTSQuery("charlie"), AllScopes: true, IncludeReview: true}); len(bs) != 0 {
		t.Fatalf("página sumida aparece com IncludeReview: %v", ids(bs))
	}
	// Cada bloco vem com o endereço do documento.
	bs := fx.search(KnowledgeQuery{FTS: blocks.FTSQuery("alfa um")})
	if len(bs) == 0 || bs[0].DocTitle != "Página A" || bs[0].DocStatus != domain.DocVerificado || bs[0].URL == "" || bs[0].Version != 1 {
		t.Fatalf("bloco sem o endereço do documento: %+v", bs)
	}
}

func TestSearchGoneLeavesVerified(t *testing.T) {
	e := newKEnv(t)
	eng := e.interest(nil, "espaco", "ENG")
	id := e.apply(e.input("1", 1, "Página", kBlocks("sumidouro"), "base", eng.ID), kNow, ApplyNovo)
	q := KnowledgeQuery{FTS: blocks.FTSQuery("sumidouro")}
	if bs, err := e.s.SearchKnowledge(q); err != nil || len(bs) != 1 {
		t.Fatalf("antes de sumir: %v, %v", bs, err)
	}
	if err := e.s.MarkGone(id, domain.GoneSemPermissao, kNow); err != nil {
		t.Fatal(err)
	}
	if bs, err := e.s.SearchKnowledge(q); err != nil || len(bs) != 0 {
		t.Fatalf("depois de sumir: %v, %v", ids(bs), err)
	}
}

func TestSearchIncludeReview(t *testing.T) {
	fx := newSearchFix(t)
	got := sortedIDs(fx.search(KnowledgeQuery{FTS: blocks.FTSQuery("comum"), IncludeReview: true}))
	if want := sorted(fx.aAll, fx.eAll, fx.bAll, []int64{fx.f}); !reflect.DeepEqual(got, want) {
		t.Fatalf("com IncludeReview = %v, quero %v (A, E sem o eco, B e F)", got, want)
	}
	for _, never := range []int64{fx.c, fx.eco} {
		if slices.Contains(got, never) {
			t.Errorf("bloco %d não devia entrar", never)
		}
	}
	// D foi tirada e não tem blocos; nem a palavra dela acha algo.
	if bs := fx.search(KnowledgeQuery{FTS: blocks.FTSQuery("delta"), IncludeReview: true, AllScopes: true}); len(bs) != 0 {
		t.Fatalf("página tirada aparece: %v", ids(bs))
	}
	// A busca (F) entra como global também numa sessão de projeto.
	root, _ := fx.e.s.CreateProject("mono", "/w/mono")
	bs := fx.search(KnowledgeQuery{FTS: blocks.FTSQuery("foxtrot"), IncludeReview: true, ProjectIDs: []int64{root.ID}})
	if len(bs) != 1 || bs[0].ID != fx.f {
		t.Fatalf("página da busca com projeto = %v, quero [%d]", ids(bs), fx.f)
	}
	// Um bloco arquivado de página em revisão também fica de fora.
	if err := fx.e.s.ArchiveBlock(fx.f, true); err != nil {
		t.Fatal(err)
	}
	if bs := fx.search(KnowledgeQuery{FTS: blocks.FTSQuery("foxtrot"), IncludeReview: true, AllScopes: true}); len(bs) != 0 {
		t.Fatalf("bloco arquivado em revisão aparece: %v", ids(bs))
	}
	if st, err := fx.e.s.BlockStates([]int64{fx.f}); err != nil || st[fx.f] != BlockIndisponivel {
		t.Fatalf("BlockStates(F arquivado) = %v, %v", st, err)
	}
}

func TestSearchPerDocAndLimit(t *testing.T) {
	e := newKEnv(t)
	eng := e.interest(nil, "espaco", "ENG")
	nine := func(page int) []blocks.Block {
		texts := make([]string, 9)
		for i := range texts {
			texts[i] = fmt.Sprintf("lote p%dbloco%d", page, i)
		}
		return kBlocks(texts...)
	}
	first := e.apply(e.input("1", 1, "Página 1", nine(1), "base", eng.ID), kNow, ApplyNovo)
	bs, err := e.s.SearchKnowledge(KnowledgeQuery{FTS: blocks.FTSQuery("lote"), Limit: 20, PerDoc: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(bs) != 5 {
		t.Fatalf("uma página com 9 blocos deu %d blocos, quero 5", len(bs))
	}
	for _, b := range bs {
		if b.DocumentID != first {
			t.Fatalf("bloco de outra página: %+v", b)
		}
	}
	for p := 2; p <= 6; p++ {
		e.apply(e.input(fmt.Sprint(p), 1, fmt.Sprintf("Página %d", p), nine(p), "base", eng.ID), kNow, ApplyNovo)
	}
	bs, err = e.s.SearchKnowledge(KnowledgeQuery{FTS: blocks.FTSQuery("lote"), Limit: 20, PerDoc: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(bs) != 20 {
		t.Fatalf("6 páginas de 9 blocos deram %d blocos, quero 20", len(bs))
	}
	perDoc := map[int64]int{}
	for _, b := range bs {
		perDoc[b.DocumentID]++
	}
	for doc, n := range perDoc {
		if n > 5 {
			t.Errorf("página %d com %d blocos, mais de 5", doc, n)
		}
	}
	// Sem Limit e PerDoc, valem os números da spec: 20 e 5.
	bs, err = e.s.SearchKnowledge(KnowledgeQuery{FTS: blocks.FTSQuery("lote")})
	if err != nil {
		t.Fatal(err)
	}
	if len(bs) != 20 {
		t.Fatalf("padrão deu %d blocos, quero 20", len(bs))
	}
	// Um Limit menor corta antes.
	bs, err = e.s.SearchKnowledge(KnowledgeQuery{FTS: blocks.FTSQuery("lote"), Limit: 3, PerDoc: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(bs) != 3 {
		t.Fatalf("Limit 3, PerDoc 2 deu %d blocos, quero 3", len(bs))
	}
	perDoc = map[int64]int{}
	for _, b := range bs {
		if perDoc[b.DocumentID]++; perDoc[b.DocumentID] > 2 {
			t.Fatalf("Limit 3, PerDoc 2: página %d com mais de 2 blocos: %+v", b.DocumentID, bs)
		}
	}
}

// TestSearchTitlePageDoesNotCrowdOut: o título está na linha do FTS de todo
// bloco da página, então uma página cujo título casa tem todos os blocos no
// topo. O corte por página vem antes do Limit, e as outras páginas entram.
func TestSearchTitlePageDoesNotCrowdOut(t *testing.T) {
	e := newKEnv(t)
	eng := e.interest(nil, "espaco", "ENG")
	many := make([]string, 120)
	for i := range many {
		many[i] = fmt.Sprintf("parte%d do manual", i)
	}
	title := e.apply(e.input("T", 1, "Roteador", kBlocks(many...), "base", eng.ID), kNow, ApplyNovo)
	others := map[int64]bool{}
	for i := 1; i <= 3; i++ {
		id := e.apply(e.input(fmt.Sprint(i), 1, fmt.Sprintf("Notas %d", i), kBlocks(fmt.Sprintf("o roteador da sala %d", i)), "base", eng.ID), kNow, ApplyNovo)
		others[id] = true
	}
	bs, err := e.s.SearchKnowledge(KnowledgeQuery{FTS: blocks.FTSQuery("roteador"), Limit: 20, PerDoc: 5})
	if err != nil {
		t.Fatal(err)
	}
	perDoc := map[int64]int{}
	for _, b := range bs {
		perDoc[b.DocumentID]++
	}
	if perDoc[title] != 5 {
		t.Errorf("página do título com %d blocos, quero 5", perDoc[title])
	}
	for id := range others {
		if perDoc[id] != 1 {
			t.Errorf("página %d com %d blocos, quero 1", id, perDoc[id])
		}
	}
	if len(bs) != 8 {
		t.Errorf("deu %d blocos, quero 8 (5 + 3)", len(bs))
	}
}

func TestSearchTitleWeighs(t *testing.T) {
	fx := newSearchFix(t) // as outras páginas ficam no banco, como num uso real
	e := fx.e
	inText := e.apply(e.input("T1", 1, "Notas soltas", kBlocks("o roteador central fica no prédio dois"), "base", fx.eng), kNow, ApplyNovo)
	inTitle := e.apply(e.input("T2", 1, "Roteador", kBlocks("fica no prédio dois perto da entrada"), "base", fx.eng), kNow, ApplyNovo)
	bs := fx.search(KnowledgeQuery{FTS: blocks.FTSQuery("roteador")})
	if len(bs) != 2 {
		t.Fatalf("roteador deu %d blocos, quero 2", len(bs))
	}
	if bs[0].DocumentID != inTitle || bs[1].DocumentID != inText {
		t.Fatalf("ordem = [%d %d], quero o do título (%d) antes do do texto (%d)", bs[0].DocumentID, bs[1].DocumentID, inTitle, inText)
	}
}

func TestSearchScope(t *testing.T) {
	e := newKEnv(t)
	p, _ := e.s.CreateProject("app", "/w/app")
	q, _ := e.s.CreateProject("solo", "/w/solo")
	global := e.interest(nil, "espaco", "ENG")
	ofP := e.interest(&p.ID, "espaco", "PRJ")
	g := e.apply(e.input("G", 1, "Global", kBlocks("escopo global"), "base", global.ID), kNow, ApplyNovo)
	pp := e.apply(e.input("P", 1, "De P", kBlocks("escopo de p"), "base", ofP.ID), kNow, ApplyNovo)

	docs := func(q KnowledgeQuery) []int64 {
		t.Helper()
		q.FTS = blocks.FTSQuery("escopo")
		bs, err := e.s.SearchKnowledge(q)
		if err != nil {
			t.Fatal(err)
		}
		var out []int64
		for _, b := range bs {
			out = append(out, b.DocumentID)
		}
		slices.Sort(out)
		return out
	}
	both := []int64{g, pp}
	slices.Sort(both)
	if got := docs(KnowledgeQuery{ProjectIDs: []int64{q.ID}}); !reflect.DeepEqual(got, []int64{g}) {
		t.Errorf("Q = %v, quero só o global %d", got, g)
	}
	if got := docs(KnowledgeQuery{ProjectIDs: []int64{p.ID}}); !reflect.DeepEqual(got, both) {
		t.Errorf("P = %v, quero %v", got, both)
	}
	if got := docs(KnowledgeQuery{}); !reflect.DeepEqual(got, []int64{g}) {
		t.Errorf("sem projeto = %v, quero só o global %d", got, g)
	}
	if got := docs(KnowledgeQuery{AllScopes: true}); !reflect.DeepEqual(got, both) {
		t.Errorf("AllScopes = %v, quero %v", got, both)
	}
	if got := docs(KnowledgeQuery{AllScopes: true, IncludeReview: true}); !reflect.DeepEqual(got, both) {
		t.Errorf("AllScopes com IncludeReview = %v, quero %v", got, both)
	}
	// Uma página de P em revisão segue o escopo também com IncludeReview (a
	// pergunta com projeto da Tarefa 13).
	rev := e.apply(e.input("R", 1, "Revisão de P", kBlocks("escopo em revisão"), "base", ofP.ID), kNow, ApplyNovo)
	e.apply(e.input("R", 2, "Revisão de P nova", kBlocks("escopo em revisão nova"), "base", ofP.ID), kNow, ApplyParaRevisar)
	all := []int64{g, pp, rev}
	slices.Sort(all)
	if got := docs(KnowledgeQuery{ProjectIDs: []int64{q.ID}, IncludeReview: true}); !reflect.DeepEqual(got, []int64{g}) {
		t.Errorf("Q com IncludeReview = %v, quero só o global %d", got, g)
	}
	if got := docs(KnowledgeQuery{IncludeReview: true}); !reflect.DeepEqual(got, []int64{g}) {
		t.Errorf("sem projeto com IncludeReview = %v, quero só o global %d", got, g)
	}
	if got := docs(KnowledgeQuery{ProjectIDs: []int64{p.ID}, IncludeReview: true}); !reflect.DeepEqual(got, all) {
		t.Errorf("P com IncludeReview = %v, quero %v", got, all)
	}
	if got := docs(KnowledgeQuery{ProjectIDs: []int64{p.ID}}); !reflect.DeepEqual(got, both) {
		t.Errorf("P sem IncludeReview = %v, quero %v (sem a em revisão)", got, both)
	}
}

// TestSearchSyntaxSafe é o Review Focus 2: pergunta só de sintaxe do FTS5 ou
// só de palavras vazias nunca dá erro de SQL. Só sintaxe dá zero blocos; só
// palavras vazias busca pelas próprias palavras.
func TestSearchSyntaxSafe(t *testing.T) {
	fx := newSearchFix(t)
	e := fx.e
	stop := e.apply(e.input("S", 1, "Vazias", kBlocks("a regra de o"), "base", fx.eng), kNow, ApplyNovo)
	near := e.apply(e.input("N", 1, "Perto", kBlocks("near not x"), "base", fx.eng), kNow, ApplyNovo)
	cases := map[string]int64{ // 0 = nenhum bloco; senão, o documento que deve aparecer
		"*":       0,
		`""`:      0,
		"NOT -x:": near,
		"NEAR(":   near,
		"de a o":  stop,
	}
	for s, wantDoc := range cases {
		for _, review := range []bool{false, true} {
			bs, err := e.s.SearchKnowledge(KnowledgeQuery{FTS: blocks.FTSQuery(s), IncludeReview: review})
			if err != nil {
				t.Fatalf("SearchKnowledge(%q): %v", s, err)
			}
			if wantDoc == 0 {
				if len(bs) != 0 {
					t.Errorf("%q deu %v, quero nenhum bloco", s, ids(bs))
				}
				continue
			}
			found := false
			for _, b := range bs {
				found = found || b.DocumentID == wantDoc
			}
			if !found {
				t.Errorf("%q não achou o documento %d: %v", s, wantDoc, ids(bs))
			}
		}
	}
	// As outras leituras com lista vazia também não montam um IN () inválido.
	if m, err := e.s.VerifiedBlocks(nil); err != nil || len(m) != 0 || m == nil {
		t.Errorf("VerifiedBlocks(nil) = %v, %v", m, err)
	}
	if m, err := e.s.VerifiedBlocksInScope(nil, nil); err != nil || len(m) != 0 || m == nil {
		t.Errorf("VerifiedBlocksInScope(nil) = %v, %v", m, err)
	}
	if m, err := e.s.BlockStates(nil); err != nil || len(m) != 0 || m == nil {
		t.Errorf("BlockStates(nil) = %v, %v", m, err)
	}
	if bs, err := e.s.BlocksByID(nil); err != nil || len(bs) != 0 || bs == nil {
		t.Errorf("BlocksByID(nil) = %v, %v", bs, err)
	}
}

func TestVerifiedBlocksAndStates(t *testing.T) {
	fx := newSearchFix(t)
	asked := []int64{fx.a, fx.b, fx.c, fx.eco, 9999}
	vb, err := fx.e.s.VerifiedBlocks(asked)
	if err != nil {
		t.Fatal(err)
	}
	if len(vb) != 1 || vb[fx.a].ID != fx.a || vb[fx.a].DocTitle != "Página A" {
		t.Fatalf("VerifiedBlocks = %+v, quero só A (%d)", vb, fx.a)
	}
	st, err := fx.e.s.BlockStates(asked)
	if err != nil {
		t.Fatal(err)
	}
	want := map[int64]string{
		fx.a: "verificado", fx.b: "revisao", fx.c: "indisponivel", fx.eco: "indisponivel", 9999: "indisponivel",
	}
	if !reflect.DeepEqual(st, want) {
		t.Fatalf("BlockStates = %v, quero %v", st, want)
	}
	// A página da busca (F) também está em revisão.
	if st, err := fx.e.s.BlockStates([]int64{fx.f}); err != nil || st[fx.f] != "revisao" {
		t.Fatalf("BlockStates(F) = %v, %v", st, err)
	}
}

// TestVerifiedBlocksInScope é o R11: na sessão de agente, o id que o agente
// escolhe só vale dentro do escopo da sessão.
func TestVerifiedBlocksInScope(t *testing.T) {
	e := newKEnv(t)
	p, _ := e.s.CreateProject("app", "/w/app")
	q, _ := e.s.CreateProject("solo", "/w/solo")
	global := e.interest(nil, "espaco", "ENG")
	ofP := e.interest(&p.ID, "espaco", "PRJ")
	gDoc := e.apply(e.input("G", 1, "Global", kBlocks("bloco global"), "base", global.ID), kNow, ApplyNovo)
	pDoc := e.apply(e.input("P", 1, "De P", kBlocks("bloco de p"), "base", ofP.ID), kNow, ApplyNovo)
	fDoc := e.apply(e.input("F", 1, "Da busca", kBlocks("bloco da busca"), "busca"), kNow, ApplyParaRevisar)
	_, cur, _ := e.doc(gDoc)
	g := cur[0].ID
	_, cur, _ = e.doc(pDoc)
	pb := cur[0].ID
	_, cur, _ = e.doc(fDoc)
	f := cur[0].ID

	in := func(scope []int64) []int64 {
		t.Helper()
		m, err := e.s.VerifiedBlocksInScope([]int64{g, pb, f, 9999}, scope)
		if err != nil {
			t.Fatal(err)
		}
		var out []int64
		for id := range m {
			out = append(out, id)
		}
		slices.Sort(out)
		return out
	}
	both := []int64{g, pb}
	slices.Sort(both)
	if got := in([]int64{p.ID}); !reflect.DeepEqual(got, both) {
		t.Errorf("sessão de P = %v, quero %v", got, both)
	}
	if got := in([]int64{q.ID}); !reflect.DeepEqual(got, []int64{g}) {
		t.Errorf("sessão de Q = %v, quero só o global %d", got, g)
	}
	if got := in(nil); !reflect.DeepEqual(got, []int64{g}) {
		t.Errorf("sessão sem projeto = %v, quero só o global %d", got, g)
	}
	// Sem escopo (render e prompts, que são do usuário), o de P também vale.
	m, err := e.s.VerifiedBlocks([]int64{g, pb, f})
	if err != nil {
		t.Fatal(err)
	}
	if len(m) != 2 || m[g].ID != g || m[pb].ID != pb {
		t.Errorf("VerifiedBlocks sem escopo = %v, quero G e P", m)
	}
}

// TestBlocksByID é o R16: a leitura da web por id ignora a regra Verificado.
func TestBlocksByID(t *testing.T) {
	fx := newSearchFix(t)
	bs, err := fx.e.s.BlocksByID([]int64{fx.b, 9999, fx.eco, fx.c, fx.a, fx.f})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ids(bs), []int64{fx.b, fx.eco, fx.c, fx.a, fx.f}; !reflect.DeepEqual(got, want) {
		t.Fatalf("BlocksByID = %v, quero %v (na ordem pedida, sem o inexistente)", got, want)
	}
	if bs[0].DocStatus != domain.DocParaRevisar || !bs[1].Archived || bs[2].DocStatus != domain.DocSumiu {
		t.Fatalf("estados: %+v", bs[:3])
	}
}

func TestDocumentVerifiedBlocks(t *testing.T) {
	fx := newSearchFix(t)
	read := func(id int64) []int64 {
		t.Helper()
		bs, err := fx.e.s.DocumentVerifiedBlocks(id, nil)
		if err != nil {
			t.Fatal(err)
		}
		if bs == nil {
			t.Fatalf("DocumentVerifiedBlocks(%d) devolveu nil", id)
		}
		return ids(bs)
	}
	if got := read(fx.aAll[1]); !reflect.DeepEqual(got, fx.aAll) {
		t.Errorf("página de A = %v, quero %v em ordem", got, fx.aAll)
	}
	if got := read(fx.eco); !reflect.DeepEqual(got, fx.eAll) {
		t.Errorf("página de E pelo eco = %v, quero %v (sem o arquivado)", got, fx.eAll)
	}
	for _, id := range []int64{fx.b, fx.c, fx.f, 9999} {
		if got := read(id); len(got) != 0 {
			t.Errorf("página do bloco %d = %v, quero vazia", id, got)
		}
	}
	// Uma página de projeto só sai no escopo dele.
	e := fx.e
	p, _ := e.s.CreateProject("app", "/w/app")
	q, _ := e.s.CreateProject("solo", "/w/solo")
	ofP := e.interest(&p.ID, "espaco", "PRJ")
	pDoc := e.apply(e.input("P", 1, "De P", kBlocks("p um", "p dois"), "base", ofP.ID), kNow, ApplyNovo)
	_, cur, _ := e.doc(pDoc)
	inScope := func(scope []int64) int {
		t.Helper()
		bs, err := e.s.DocumentVerifiedBlocks(cur[0].ID, scope)
		if err != nil {
			t.Fatal(err)
		}
		return len(bs)
	}
	if n := inScope([]int64{p.ID}); n != 2 {
		t.Errorf("página de P na sessão de P = %d blocos, quero 2", n)
	}
	if n := inScope([]int64{q.ID}); n != 0 {
		t.Errorf("página de P na sessão de Q = %d blocos, quero 0", n)
	}
	if n := inScope(nil); n != 0 {
		t.Errorf("página de P sem projeto = %d blocos, quero 0", n)
	}
	if bs, err := e.s.DocumentVerifiedBlocks(fx.a, []int64{q.ID}); err != nil || len(bs) != len(fx.aAll) {
		t.Errorf("página global na sessão de Q = %v, %v", ids(bs), err)
	}
}

func TestKnowledgeSummary(t *testing.T) {
	fx := newSearchFix(t)
	e := fx.e
	sum := func(scope []int64) (int, []string) {
		t.Helper()
		n, spaces, err := e.s.KnowledgeSummary(scope)
		if err != nil {
			t.Fatal(err)
		}
		if spaces == nil {
			t.Fatal("espaços nil")
		}
		return n, spaces
	}
	if n, spaces := sum(nil); n != 2 || !reflect.DeepEqual(spaces, []string{"ENG", "OPS"}) {
		t.Fatalf("resumo = %d %v, quero 2 [ENG OPS]", n, spaces)
	}
	// Uma página de projeto só conta no escopo dele.
	p, _ := e.s.CreateProject("app", "/w/app")
	ofP := e.interest(&p.ID, "espaco", "PRJ")
	in := e.input("P", 1, "De P", kBlocks("de p"), "base", ofP.ID)
	in.SpaceKey = "PRJ"
	e.apply(in, kNow, ApplyNovo)
	if n, spaces := sum(nil); n != 2 || !reflect.DeepEqual(spaces, []string{"ENG", "OPS"}) {
		t.Fatalf("sem projeto = %d %v, quero 2 [ENG OPS]", n, spaces)
	}
	if n, spaces := sum([]int64{p.ID}); n != 3 || !reflect.DeepEqual(spaces, []string{"ENG", "OPS", "PRJ"}) {
		t.Fatalf("com P = %d %v, quero 3 [ENG OPS PRJ]", n, spaces)
	}
	// A página que some sai do resumo.
	if err := e.s.MarkGone(fx.eDoc, domain.GoneNaoExiste, kNow); err != nil {
		t.Fatal(err)
	}
	if n, spaces := sum(nil); n != 1 || !reflect.DeepEqual(spaces, []string{"ENG"}) {
		t.Fatalf("depois de E sumir = %d %v, quero 1 [ENG]", n, spaces)
	}
}

func TestNeighborBlocks(t *testing.T) {
	e := newKEnv(t)
	eng := e.interest(nil, "espaco", "ENG")
	bs := []blocks.Block{
		{SectionN: 0, SectionPath: blocks.StartSection, Ordinal: 0, Text: "s0 b0"},
		{SectionN: 0, SectionPath: blocks.StartSection, Ordinal: 1, Text: "s0 b1"},
		{SectionN: 0, SectionPath: blocks.StartSection, Ordinal: 2, Text: "s0 b2"},
		{SectionN: 0, SectionPath: blocks.StartSection, Ordinal: 3, Text: "s0 b3"},
		{SectionN: 1, SectionPath: "Outra", SectionAnchor: "outra", Ordinal: 0, Text: "s1 b0"},
	}
	for i := range bs {
		bs[i].Hash = blocks.Hash(bs[i].Text)
	}
	doc := e.apply(e.input("1", 1, "Página", bs, "base", eng.ID), kNow, ApplyNovo)
	other := e.apply(e.input("2", 1, "Outra página", kBlocks("x0", "x1"), "base", eng.ID), kNow, ApplyNovo)
	_, cur, _ := e.doc(doc)
	_, oth, _ := e.doc(other)
	text := func(b *domain.KnowledgeBlock) string {
		if b == nil {
			return "<nil>"
		}
		return b.Text
	}
	check := func(id int64, wantPrev, wantNext string) {
		t.Helper()
		prev, next, err := e.s.NeighborBlocks(id, BlockRule{})
		if err != nil {
			t.Fatal(err)
		}
		if text(prev) != wantPrev || text(next) != wantNext {
			t.Errorf("vizinhos de %d = %s / %s, quero %s / %s", id, text(prev), text(next), wantPrev, wantNext)
		}
	}
	check(cur[1].ID, "s0 b0", "s0 b2")
	check(cur[0].ID, "<nil>", "s0 b1") // primeiro da seção
	check(cur[3].ID, "s0 b2", "<nil>") // não pula para a seção seguinte
	check(cur[4].ID, "<nil>", "<nil>") // seção de um bloco só
	check(oth[0].ID, "<nil>", "x1")    // outra página não se mistura
	check(9999, "<nil>", "<nil>")      // bloco inexistente
	if err := e.s.ArchiveBlock(cur[2].ID, true); err != nil {
		t.Fatal(err)
	}
	check(cur[1].ID, "s0 b0", "<nil>") // o arquivado fica de fora, sem pular
	prev, _, err := e.s.NeighborBlocks(cur[1].ID, BlockRule{})
	if err != nil || prev == nil || prev.DocTitle != "Página" || prev.URL == "" {
		t.Fatalf("vizinho sem o endereço do documento: %+v, %v", prev, err)
	}
}

// TestNeighborBlocksRule: os vizinhos seguem a regra da busca. Página fora do
// escopo, em revisão (sem IncludeReview) ou sumida não dá vizinhos.
func TestNeighborBlocksRule(t *testing.T) {
	e := newKEnv(t)
	p, _ := e.s.CreateProject("app", "/w/app")
	q, _ := e.s.CreateProject("solo", "/w/solo")
	eng := e.interest(nil, "espaco", "ENG")
	ofP := e.interest(&p.ID, "espaco", "PRJ")
	three := func(seed string) []blocks.Block { return kBlocks(seed+" um", seed+" dois", seed+" três") }
	pDoc := e.apply(e.input("P", 1, "De P", three("p"), "base", ofP.ID), kNow, ApplyNovo)
	rDoc := e.apply(e.input("R", 1, "Revisão", three("r"), "base", eng.ID), kNow, ApplyNovo)
	e.apply(e.input("R", 2, "Revisão nova", three("r"), "base", eng.ID), kNow, ApplyParaRevisar)
	gDoc := e.apply(e.input("G", 1, "Some", three("g"), "base", eng.ID), kNow, ApplyNovo)
	mid := func(doc int64) int64 {
		_, cur, _ := e.doc(doc)
		return cur[1].ID
	}
	count := func(id int64, rule BlockRule) int {
		t.Helper()
		prev, next, err := e.s.NeighborBlocks(id, rule)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		if prev != nil {
			n++
		}
		if next != nil {
			n++
		}
		return n
	}
	pm, rm, gm := mid(pDoc), mid(rDoc), mid(gDoc)
	if n := count(pm, BlockRule{ProjectIDs: []int64{p.ID}}); n != 2 {
		t.Errorf("página de P na sessão de P: %d vizinhos, quero 2", n)
	}
	if n := count(pm, BlockRule{ProjectIDs: []int64{q.ID}}); n != 0 {
		t.Errorf("página de P na sessão de Q: %d vizinhos, quero 0", n)
	}
	if n := count(pm, BlockRule{}); n != 0 {
		t.Errorf("página de P sem projeto: %d vizinhos, quero 0", n)
	}
	if n := count(pm, BlockRule{AllScopes: true}); n != 2 {
		t.Errorf("página de P com AllScopes: %d vizinhos, quero 2", n)
	}
	if n := count(rm, BlockRule{}); n != 0 {
		t.Errorf("página em revisão sem IncludeReview: %d vizinhos, quero 0", n)
	}
	if n := count(rm, BlockRule{IncludeReview: true}); n != 2 {
		t.Errorf("página em revisão com IncludeReview: %d vizinhos, quero 2", n)
	}
	if n := count(gm, BlockRule{}); n != 2 {
		t.Errorf("antes de sumir: %d vizinhos, quero 2", n)
	}
	// A página some entre a busca e a leitura dos vizinhos.
	if err := e.s.MarkGone(gDoc, domain.GoneNaoExiste, kNow); err != nil {
		t.Fatal(err)
	}
	if n := count(gm, BlockRule{IncludeReview: true, AllScopes: true}); n != 0 {
		t.Errorf("página sumida: %d vizinhos, quero 0", n)
	}
	// A regra da busca é a da KnowledgeQuery.
	if r := (KnowledgeQuery{FTS: "x", ProjectIDs: []int64{p.ID}, IncludeReview: true, Limit: 3}).Rule(); !reflect.DeepEqual(r,
		BlockRule{ProjectIDs: []int64{p.ID}, IncludeReview: true}) {
		t.Errorf("Rule = %+v", r)
	}
}

func TestCiteOf(t *testing.T) {
	b := domain.KnowledgeBlock{
		Text: "texto", DocTitle: "Página", SectionPath: "Arquitetura › Limites", SectionAnchor: "limites",
		URL: "https://exemplo.atlassian.net/wiki/spaces/ENG/pages/1", Version: 7,
	}
	want := blocks.Cite{
		Text: "texto", DocTitle: "Página", SectionPath: "Arquitetura › Limites", Anchor: "limites",
		URL: "https://exemplo.atlassian.net/wiki/spaces/ENG/pages/1", Version: 7,
	}
	if got := CiteOf(b); got != want {
		t.Fatalf("CiteOf = %+v, quero %+v", got, want)
	}
}

// TestBlockVars: cada {{bloco.N}} do corpo vira a linha do bloco Verificado
// (o texto atual) ou a mensagem do estado; o resto do corpo não conta.
func TestBlockVars(t *testing.T) {
	fx := newSearchFix(t)
	n := func(id int64) string { return fmt.Sprint(id) }
	body := "{{bloco." + n(fx.a) + "}} {{ bloco.0" + n(fx.b) + " }} {{bloco." + n(fx.c) + "}} {{bloco." + n(fx.eco) + "}}" +
		" {{bloco." + n(fx.f) + "}} {{bloco.9999}} {{bloco.99999999999999999999}} {{card.id}}"
	v, err := fx.e.s.BlockVars(body, BlockRule{AllScopes: true})
	if err != nil {
		t.Fatal(err)
	}
	vb, err := fx.e.s.VerifiedBlocks([]int64{fx.a})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"bloco." + n(fx.a):           blocks.Line(CiteOf(vb[fx.a])),
		"bloco." + n(fx.b):           "(bloco " + n(fx.b) + " fora: em revisão no Second Brain)",
		"bloco." + n(fx.c):           "(bloco " + n(fx.c) + " não está disponível)",
		"bloco." + n(fx.eco):         "(bloco " + n(fx.eco) + " não está disponível)",
		"bloco." + n(fx.f):           "(bloco " + n(fx.f) + " fora: em revisão no Second Brain)",
		"bloco.9999":                 "(bloco 9999 não está disponível)",
		"bloco.99999999999999999999": "(bloco 99999999999999999999 não está disponível)",
	}
	if !reflect.DeepEqual(map[string]string(v), want) {
		t.Fatalf("BlockVars =\n%v\nquero\n%v", v, want)
	}
	if v, err := fx.e.s.BlockVars("sem blocos {{card.id}}", BlockRule{AllScopes: true}); err != nil || len(v) != 0 {
		t.Fatalf("sem refs = %v, %v", v, err)
	}
}

// TestBlockVarsScope: no texto que vai ao agente pelo card, só o escopo do
// projeto do card (CardBlockRule). Um bloco de outro projeto, Verificado ou
// em revisão, é "não está disponível", como um inexistente.
func TestBlockVarsScope(t *testing.T) {
	e := newKEnv(t)
	p, _ := e.s.CreateProject("app", "/w/app")
	q, _ := e.s.CreateProject("solo", "/w/solo")
	global := e.interest(nil, "espaco", "ENG")
	ofP := e.interest(&p.ID, "espaco", "PRJ")
	gDoc := e.apply(e.input("G", 1, "Global", kBlocks("bloco global"), "base", global.ID), kNow, ApplyNovo)
	pDoc := e.apply(e.input("P", 1, "De P", kBlocks("bloco de p"), "base", ofP.ID), kNow, ApplyNovo)
	rDoc := e.apply(e.input("R", 1, "Revisão de P", kBlocks("bloco r"), "base", ofP.ID), kNow, ApplyNovo)
	e.apply(e.input("R", 2, "Revisão de P nova", kBlocks("bloco r novo"), "base", ofP.ID), kNow, ApplyParaRevisar)
	first := func(doc int64) domain.KnowledgeBlock {
		_, cur, _ := e.doc(doc)
		return cur[0]
	}
	g, pb, r := first(gDoc), first(pDoc), first(rDoc)
	n := func(id int64) string { return fmt.Sprint(id) }
	body := "{{bloco." + n(g.ID) + "}} {{bloco." + n(pb.ID) + "}} {{bloco." + n(r.ID) + "}}"
	gLine := blocks.Line(CiteOf(g))
	off := func(id int64) string { return "(bloco " + n(id) + " não está disponível)" }
	review := "(bloco " + n(r.ID) + " fora: em revisão no Second Brain)"

	for _, tc := range []struct {
		what string
		pid  int64
		want []string // g, pb, r
	}{
		{"card de P", p.ID, []string{gLine, blocks.Line(CiteOf(pb)), review}},
		{"card de Q", q.ID, []string{gLine, off(pb.ID), off(r.ID)}},
		{"card sem projeto", 0, []string{gLine, off(pb.ID), off(r.ID)}},
	} {
		rule, err := e.s.CardBlockRule(tc.pid)
		if err != nil {
			t.Fatal(err)
		}
		v, err := e.s.BlockVars(body, rule)
		if err != nil {
			t.Fatal(err)
		}
		got := []string{v["bloco."+n(g.ID)], v["bloco."+n(pb.ID)], v["bloco."+n(r.ID)]}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s =\n%q\nquero\n%q", tc.what, got, tc.want)
		}
	}
	// Sem escopo (a prévia do usuário), o de P vale.
	v, err := e.s.BlockVars(body, BlockRule{AllScopes: true})
	if err != nil {
		t.Fatal(err)
	}
	if v["bloco."+n(pb.ID)] != blocks.Line(CiteOf(pb)) || v["bloco."+n(r.ID)] != review {
		t.Fatalf("sem escopo = %v", v)
	}
}
