package store

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/blocks"
)

var kNow = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// kPara monta um parágrafo de pelo menos n caracteres com palavras próprias
// da semente ("alfa0 alfa1 …"), para que parágrafos diferentes não se pareçam.
func kPara(seed string, n int) string {
	var words []string
	size := 0
	for i := 0; size < n; i++ {
		w := fmt.Sprintf("%s%d", seed, i)
		words = append(words, w)
		size += len(w) + 1
	}
	return strings.Join(words, " ")
}

// kBlocks põe os textos na seção do início, um bloco por texto.
func kBlocks(texts ...string) []blocks.Block {
	out := make([]blocks.Block, len(texts))
	for i, t := range texts {
		out[i] = blocks.Block{SectionN: 0, SectionPath: blocks.StartSection, Ordinal: i, Text: t, Hash: blocks.Hash(t)}
	}
	return out
}

type kEnv struct {
	t   *testing.T
	s   *Store
	src int64
}

func newKEnv(t *testing.T) *kEnv {
	t.Helper()
	s := newTestStore(t)
	src, err := s.EnsureKnowledgeSource("https://exemplo.atlassian.net", kNow)
	if err != nil {
		t.Fatal(err)
	}
	return &kEnv{t: t, s: s, src: src}
}

func (e *kEnv) interest(projectID *int64, kind, value string) domain.KnowledgeInterest {
	e.t.Helper()
	in, err := e.s.AddInterest(domain.KnowledgeInterest{SourceID: e.src, ProjectID: projectID, Kind: kind, Value: value, Origin: "base"}, kNow)
	if err != nil {
		e.t.Fatal(err)
	}
	return in
}

func (e *kEnv) input(ext string, v int, title string, bs []blocks.Block, origin string, interests ...int64) PageInput {
	return PageInput{
		SourceID: e.src, ExternalID: ext, Title: title, SpaceKey: "ENG",
		URL:     "https://exemplo.atlassian.net/wiki/spaces/ENG/pages/" + ext,
		Version: v, ModifiedAt: kNow, Blocks: bs, InterestIDs: interests, Origin: origin,
	}
}

func (e *kEnv) apply(in PageInput, now time.Time, want ApplyResult) int64 {
	e.t.Helper()
	id, res, err := e.s.ApplyPage(in, now)
	if err != nil {
		e.t.Fatal(err)
	}
	if res != want {
		e.t.Fatalf("ApplyPage(%s v%d) = %s, quero %s", in.ExternalID, in.Version, res, want)
	}
	return id
}

func (e *kEnv) doc(id int64) (domain.KnowledgeDocument, []domain.KnowledgeBlock, []domain.KnowledgeBlock) {
	e.t.Helper()
	d, cur, pend, err := e.s.GetDocument(id)
	if err != nil {
		e.t.Fatal(err)
	}
	return d, cur, pend
}

func (e *kEnv) review(id int64, action string) {
	e.t.Helper()
	if err := e.s.ReviewDocument(id, action, nil, kNow); err != nil {
		e.t.Fatalf("%s: %v", action, err)
	}
}

// hits conta as linhas do FTS que casam com a consulta.
func (e *kEnv) hits(q string) int {
	e.t.Helper()
	var n int
	if err := e.s.DB.QueryRow(`SELECT count(*) FROM knowledge_fts WHERE knowledge_fts MATCH ?`, q).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *kEnv) count(table string) int {
	e.t.Helper()
	var n int
	if err := e.s.DB.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// checkFTSSync confere que cada bloco tem a sua linha no FTS, e só ela.
func (e *kEnv) checkFTSSync(step string) {
	e.t.Helper()
	var missing, extra int
	if err := e.s.DB.QueryRow(`SELECT count(*) FROM knowledge_blocks WHERE id NOT IN (SELECT rowid FROM knowledge_fts)`).Scan(&missing); err != nil {
		e.t.Fatal(err)
	}
	if err := e.s.DB.QueryRow(`SELECT count(*) FROM knowledge_fts WHERE rowid NOT IN (SELECT id FROM knowledge_blocks)`).Scan(&extra); err != nil {
		e.t.Fatal(err)
	}
	if fts, bs := e.count("knowledge_fts"), e.count("knowledge_blocks"); fts != bs || missing != 0 || extra != 0 {
		e.t.Fatalf("%s: fts=%d blocos=%d (sem FTS %d, FTS sobrando %d)", step, fts, bs, missing, extra)
	}
}

func texts(bs []domain.KnowledgeBlock) []string {
	out := make([]string, len(bs))
	for i, b := range bs {
		out[i] = b.Text
	}
	return out
}

func ids(bs []domain.KnowledgeBlock) []int64 {
	out := make([]int64, len(bs))
	for i, b := range bs {
		out[i] = b.ID
	}
	return out
}

func docIDs(ds []domain.KnowledgeDocument) []int64 {
	out := []int64{}
	for _, d := range ds {
		out = append(out, d.ID)
	}
	slices.Sort(out)
	return out
}

// v1 tem quatro parágrafos de ~300 caracteres (~1.200 no total).
func v1Texts(seed string) []string {
	return []string{kPara(seed+"a", 300), kPara(seed+"b", 300), kPara(seed+"c", 300), kPara(seed+"d", 300)}
}

// editWord troca a primeira palavra do parágrafo: mudança pequena, mesmo id.
func editWord(p, word string) string {
	_, rest, _ := strings.Cut(p, " ")
	return word + " " + rest
}

func TestKnowledgeSourceAndInterests(t *testing.T) {
	e := newKEnv(t)
	again, err := e.s.EnsureKnowledgeSource("https://exemplo.atlassian.net", kNow)
	if err != nil || again != e.src {
		t.Fatalf("EnsureKnowledgeSource de novo = %d, %v; quero %d", again, err, e.src)
	}
	id, site, ok, err := e.s.KnowledgeSource()
	if err != nil || !ok || id != e.src || site != "https://exemplo.atlassian.net" {
		t.Fatalf("KnowledgeSource = %d %q %v %v", id, site, ok, err)
	}

	in := e.interest(nil, "espaco", "ENG")
	if in.Status != "ativo" || in.Origin != "base" || in.ID == 0 || !in.CreatedAt.Equal(kNow) {
		t.Fatalf("item = %+v", in)
	}
	if _, err := e.s.AddInterest(domain.KnowledgeInterest{SourceID: e.src, Kind: "espaco", Value: "ENG"}, kNow); !errors.Is(err, ErrInterestExists) {
		t.Fatalf("repetido: err = %v", err)
	}
	if _, err := e.s.AddInterest(domain.KnowledgeInterest{SourceID: e.src, Kind: "pasta", Value: "x"}, kNow); !errors.Is(err, ErrKnowledge) {
		t.Fatalf("tipo desconhecido: err = %v", err)
	}
	if _, err := e.s.AddInterest(domain.KnowledgeInterest{SourceID: e.src, Kind: "label", Value: "  "}, kNow); !errors.Is(err, ErrKnowledge) {
		t.Fatalf("valor vazio: err = %v", err)
	}
	missing := int64(9999)
	if _, err := e.s.AddInterest(domain.KnowledgeInterest{SourceID: e.src, ProjectID: &missing, Kind: "espaco", Value: "ENG"}, kNow); !errors.Is(err, ErrKnowledge) {
		t.Fatalf("projeto inexistente: err = %v", err)
	}
	if _, err := e.s.AddInterest(domain.KnowledgeInterest{SourceID: missing, Kind: "espaco", Value: "ENG"}, kNow); !errors.Is(err, ErrKnowledge) {
		t.Fatalf("fonte inexistente: err = %v", err)
	}
	full := kNow.Add(time.Hour)
	if err := e.s.SetInterestStats(in.ID, 12, 3, &full, "falhou"); err != nil {
		t.Fatal(err)
	}
	got, err := e.s.GetInterest(in.ID)
	if err != nil || got.PageCount != 12 || got.OverLimit != 3 || got.LastFullAt == nil || !got.LastFullAt.Equal(full) || got.LastError != "falhou" {
		t.Fatalf("GetInterest = %+v, %v", got, err)
	}
	list, err := e.s.ListInterests()
	if err != nil || len(list) != 1 || list[0].ID != in.ID {
		t.Fatalf("ListInterests = %+v, %v", list, err)
	}
	if _, err := e.s.GetInterest(9999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetInterest(9999): err = %v", err)
	}
	if err := e.s.SetInterestStats(9999, 0, 0, nil, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SetInterestStats(9999): err = %v", err)
	}
}

func TestApplyNewFromBaseVerified(t *testing.T) {
	e := newKEnv(t)
	eng := e.interest(nil, "espaco", "ENG")
	id := e.apply(e.input("100", 3, "Arquitetura do Cockpit", kBlocks(v1Texts("alfa")[:3]...), "base", eng.ID), kNow, ApplyNovo)

	d, cur, pend := e.doc(id)
	if d.Status != domain.DocVerificado || d.ReviewReason != "" || d.Origin != "base" {
		t.Fatalf("doc = %+v", d)
	}
	if d.RefVersion == nil || *d.RefVersion != 3 || d.Version != 3 || d.Blocks != 3 {
		t.Fatalf("ref = %v, versão = %d, blocos = %d", d.RefVersion, d.Version, d.Blocks)
	}
	if !d.Global || !reflect.DeepEqual(d.Origins, []string{"espaço ENG"}) || len(d.ProjectIDs) != 0 {
		t.Fatalf("escopo = global %v, origens %v, projetos %v", d.Global, d.Origins, d.ProjectIDs)
	}
	if len(cur) != 3 || len(pend) != 0 || cur[0].DocTitle != "Arquitetura do Cockpit" || cur[0].DocStatus != domain.DocVerificado {
		t.Fatalf("blocos = %+v, pendentes = %d", cur, len(pend))
	}
	if n := e.hits("arquitetura"); n != 3 {
		t.Fatalf("FTS pelo título = %d, quero 3", n)
	}
	if n := e.hits("title:arquitetura"); n != 3 {
		t.Fatalf("FTS na coluna title = %d, quero 3", n)
	}
	if n := e.hits(`section:"Início"`); n != 3 {
		t.Fatalf("FTS na coluna section = %d, quero 3", n)
	}
	e.checkFTSSync("novo")

	st, err := e.s.DocStates(e.src, []string{"100", "404"})
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]DocState{"100": {ID: id, Version: 3, Status: domain.DocVerificado}}; !reflect.DeepEqual(st, want) {
		t.Fatalf("DocStates = %+v", st)
	}
}

func TestApplyNewFromSearchToReview(t *testing.T) {
	e := newKEnv(t)
	id := e.apply(e.input("200", 1, "Achada na busca", kBlocks(v1Texts("beta")[:2]...), "busca"), kNow, ApplyParaRevisar)
	d, cur, _ := e.doc(id)
	if d.Status != domain.DocParaRevisar || d.ReviewReason != domain.ReviewForaDaBase || d.Origin != "busca" {
		t.Fatalf("doc = %+v", d)
	}
	if len(cur) != 2 || d.RefVersion != nil {
		t.Fatalf("blocos = %d, ref = %v", len(cur), d.RefVersion)
	}
	if !d.Global || len(d.Origins) != 0 {
		t.Fatalf("busca sem item: global = %v, origens = %v", d.Global, d.Origins)
	}
	e.checkFTSSync("busca")

	// Uma versão nova da página da busca troca os blocos e segue em revisão.
	e.apply(e.input("200", 2, "Achada na busca", kBlocks(kPara("gama", 900)), "busca"), kNow, ApplyParaRevisar)
	d, cur, _ = e.doc(id)
	if d.Status != domain.DocParaRevisar || d.ReviewReason != domain.ReviewForaDaBase || d.Version != 2 || len(cur) != 1 {
		t.Fatalf("v2 da busca: %+v, %d blocos", d, len(cur))
	}

	// Uma página já da base achada de novo na busca não perde a origem.
	eng := e.interest(nil, "espaco", "ENG")
	base := e.apply(e.input("201", 1, "Da base", kBlocks("texto da base"), "base", eng.ID), kNow, ApplyNovo)
	e.apply(e.input("201", 1, "Da base", kBlocks("texto da base"), "busca"), kNow, ApplyIgual)
	if d, _, _ := e.doc(base); d.Origin != "base" || d.Status != domain.DocVerificado {
		t.Fatalf("base achada na busca: %+v", d)
	}
}

func TestApplySearchCoveredLaterIsPromoted(t *testing.T) {
	e := newKEnv(t)
	bs := kBlocks(v1Texts("delta")[:2]...)
	// Pela leitura de uma versão nova coberta por um item.
	a := e.apply(e.input("300", 1, "A", bs, "busca"), kNow, ApplyParaRevisar)
	eng := e.interest(nil, "espaco", "ENG")
	e.apply(e.input("300", 1, "A", bs, "base", eng.ID), kNow, ApplyNovo)
	d, _, _ := e.doc(a)
	if d.Status != domain.DocVerificado || d.Origin != "base" || d.RefVersion == nil || *d.RefVersion != 1 || d.ReviewReason != "" {
		t.Fatalf("promovida pelo ApplyPage: %+v", d)
	}

	// Pela ligação, sem ler a página de novo: o item é um link colado.
	b := e.apply(e.input("301", 4, "B", bs, "busca"), kNow, ApplyParaRevisar)
	link, err := e.s.AddInterest(domain.KnowledgeInterest{SourceID: e.src, Kind: "pagina", Value: "301", Origin: "link"}, kNow)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.s.LinkInterest(b, link.ID); err != nil {
		t.Fatal(err)
	}
	d, _, _ = e.doc(b)
	if d.Status != domain.DocVerificado || d.Origin != "link" || d.RefVersion == nil || *d.RefVersion != 4 ||
		!reflect.DeepEqual(d.Origins, []string{"link colado"}) {
		t.Fatalf("promovida pelo LinkInterest: %+v", d)
	}
}

func TestApplySmallChangeKeepsIDsAndRef(t *testing.T) {
	e := newKEnv(t)
	eng := e.interest(nil, "espaco", "ENG")
	v1 := v1Texts("alfa")
	id := e.apply(e.input("100", 1, "Página", kBlocks(v1...), "base", eng.ID), kNow, ApplyNovo)
	_, cur1, _ := e.doc(id)

	v2 := slices.Clone(v1)
	v2[2] = editWord(v2[2], "editado")
	e.apply(e.input("100", 2, "Página", kBlocks(v2...), "base", eng.ID), kNow, ApplyAtualizado)
	d, cur2, pend := e.doc(id)
	if !reflect.DeepEqual(ids(cur2), ids(cur1)) {
		t.Fatalf("ids v1 = %v, v2 = %v", ids(cur1), ids(cur2))
	}
	if !reflect.DeepEqual(texts(cur2), v2) || len(pend) != 0 {
		t.Fatalf("textos v2 = %v", texts(cur2))
	}
	if d.Status != domain.DocVerificado || d.Version != 2 || d.RefVersion == nil || *d.RefVersion != 1 {
		t.Fatalf("doc = %+v", d)
	}
	if e.hits("editado") != 1 || e.hits("alfac0") != 0 {
		t.Fatalf("FTS não acompanhou a edição")
	}
	e.checkFTSSync("mudança pequena")
	e.apply(e.input("100", 2, "Página", kBlocks(v2...), "base", eng.ID), kNow, ApplyIgual)
}

func TestApplyBigChangeHoldsOldBlocks(t *testing.T) {
	e := newKEnv(t)
	eng := e.interest(nil, "espaco", "ENG")
	v1, v2 := v1Texts("alfa"), v1Texts("omega")
	id := e.apply(e.input("100", 1, "Página", kBlocks(v1...), "base", eng.ID), kNow, ApplyNovo)
	e.apply(e.input("100", 2, "Página", kBlocks(v2...), "base", eng.ID), kNow, ApplyParaRevisar)

	d, cur, pend := e.doc(id)
	if !reflect.DeepEqual(texts(cur), v1) || !reflect.DeepEqual(texts(pend), v2) {
		t.Fatalf("atuais = %v, pendentes = %v", texts(cur), texts(pend))
	}
	if d.Status != domain.DocParaRevisar || d.ReviewReason != domain.ReviewMudouMuito {
		t.Fatalf("estado = %s/%s", d.Status, d.ReviewReason)
	}
	if d.Version != 1 || d.PendingVersion == nil || *d.PendingVersion != 2 || *d.RefVersion != 1 {
		t.Fatalf("versão = %d, pendente = %v, ref = %v", d.Version, d.PendingVersion, d.RefVersion)
	}
	if e.hits("omegaa0") != 0 || e.hits("alfaa0") != 1 {
		t.Fatal("o FTS deve ter só os blocos atuais")
	}
	// A versão pendente conta como vista: a varredura não a lê de novo.
	st, _ := e.s.DocStates(e.src, []string{"100"})
	if st["100"].Version != 2 || st["100"].Status != domain.DocParaRevisar {
		t.Fatalf("DocStates = %+v", st)
	}
	e.apply(e.input("100", 2, "Página", kBlocks(v2...), "base", eng.ID), kNow, ApplyIgual)

	// O JSON do pending tem nomes fixos, não os dos campos de blocks.Block.
	var raw string
	if err := e.s.DB.QueryRow(`SELECT pending FROM knowledge_documents WHERE id = ?`, id).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"title":`, `"version":2`, `"blocks":`, `"section_n":0`, `"section_path":`, `"section_anchor":`, `"ordinal":`, `"text":`, `"hash":`} {
		if !strings.Contains(raw, key) {
			t.Errorf("pending sem %s: %.200s", key, raw)
		}
	}
	if strings.Contains(raw, `"SectionN"`) || strings.Contains(raw, `"Text"`) {
		t.Errorf("pending com nomes de campo de Go: %.200s", raw)
	}

	// O título mudado também é mudar muito.
	other := e.apply(e.input("101", 1, "Antes", kBlocks(v1...), "base", eng.ID), kNow, ApplyNovo)
	e.apply(e.input("101", 2, "Depois", kBlocks(v1...), "base", eng.ID), kNow, ApplyParaRevisar)
	if d, _, _ := e.doc(other); d.Title != "Antes" || d.ReviewReason != domain.ReviewMudouMuito {
		t.Fatalf("título mudado: %+v", d)
	}
}

// TestReviewChangePct: o GetDocument dá a parte do texto que mudou desde a
// referência (a de ChangedALot) enquanto há versão pendente, e 0 sem ela.
func TestReviewChangePct(t *testing.T) {
	e := newKEnv(t)
	eng := e.interest(nil, "espaco", "ENG")
	v1 := v1Texts("alfa")
	// Três dos quatro parágrafos trocados: nem 0 nem 100.
	v2 := []string{v1[0], kPara("omegab", 300), kPara("omegac", 300), kPara("omegad", 300)}
	id := e.apply(e.input("100", 1, "Página", kBlocks(v1...), "base", eng.ID), kNow, ApplyNovo)
	if d, _, _ := e.doc(id); d.ChangePct != 0 {
		t.Fatalf("sem pendente: change_pct = %d", d.ChangePct)
	}
	e.apply(e.input("100", 2, "Página", kBlocks(v2...), "base", eng.ID), kNow, ApplyParaRevisar)

	runes := func(ss ...string) int {
		n := 0
		for _, s := range ss {
			n += utf8.RuneCountInString(s)
		}
		return n
	}
	total := runes(v1...)
	changed := max(runes(v1[1:]...), runes(v2[1:]...))
	want := int(math.Round(float64(changed) * 100 / float64(total)))
	if want <= 30 || want >= 100 {
		t.Fatalf("o caso precisa de uma mudança parcial acima de 30%%: %d", want)
	}
	if d, _, _ := e.doc(id); d.ChangePct != want {
		t.Fatalf("change_pct = %d, quero %d", d.ChangePct, want)
	}

	// Aceita, a versão nova vira a referência e não há mais o que comparar.
	e.review(id, "aceitar")
	if d, _, _ := e.doc(id); d.ChangePct != 0 {
		t.Fatalf("depois de aceitar: change_pct = %d", d.ChangePct)
	}

	// Reescrita inteira: 100%.
	other := e.apply(e.input("101", 1, "Outra", kBlocks(v1Texts("beta")...), "base", eng.ID), kNow, ApplyNovo)
	e.apply(e.input("101", 2, "Outra", kBlocks(v1Texts("gama")...), "base", eng.ID), kNow, ApplyParaRevisar)
	if d, _, _ := e.doc(other); d.ChangePct != 100 {
		t.Fatalf("reescrita: change_pct = %d", d.ChangePct)
	}
}

func TestReviewAccept(t *testing.T) {
	e := newKEnv(t)
	eng := e.interest(nil, "espaco", "ENG")
	v1, v2 := v1Texts("alfa"), v1Texts("omega")
	id := e.apply(e.input("100", 1, "Antes", kBlocks(v1...), "base", eng.ID), kNow, ApplyNovo)
	e.apply(e.input("100", 2, "Depois", kBlocks(v2...), "base", eng.ID), kNow, ApplyParaRevisar)
	e.review(id, "aceitar")

	d, cur, pend := e.doc(id)
	if !reflect.DeepEqual(texts(cur), v2) || len(pend) != 0 {
		t.Fatalf("atuais = %v, pendentes = %d", texts(cur), len(pend))
	}
	if d.Status != domain.DocVerificado || d.ReviewReason != "" || d.Version != 2 || d.PendingVersion != nil ||
		d.RefVersion == nil || *d.RefVersion != 2 || d.Title != "Depois" {
		t.Fatalf("doc = %+v", d)
	}
	if e.hits("omegaa0") != 1 || e.hits("alfaa0") != 0 || e.hits("title:depois") != 4 || e.hits("title:antes") != 0 {
		t.Fatal("o FTS não acompanhou o aceite")
	}
	e.checkFTSSync("aceitar")

	// A referência agora é a v2 (com o título novo): mudança pequena segue Verificada.
	v3 := slices.Clone(v2)
	v3[0] = editWord(v3[0], "ajuste")
	e.apply(e.input("100", 3, "Depois", kBlocks(v3...), "base", eng.ID), kNow, ApplyAtualizado)
	if d, _, _ := e.doc(id); d.Status != domain.DocVerificado || *d.RefVersion != 2 {
		t.Fatalf("v3: %+v", d)
	}
}

func TestReviewExpectVersion(t *testing.T) {
	e := newKEnv(t)
	eng := e.interest(nil, "espaco", "ENG")
	v1, v2, v3 := v1Texts("alfa"), v1Texts("omega"), v1Texts("sigma")
	id := e.apply(e.input("100", 1, "Página", kBlocks(v1...), "base", eng.ID), kNow, ApplyNovo)
	e.apply(e.input("100", 2, "Página", kBlocks(v2...), "base", eng.ID), kNow, ApplyParaRevisar)
	// O usuário abriu com a v2 pendente; a varredura trouxe a v3 antes da decisão.
	e.apply(e.input("100", 3, "Página", kBlocks(v3...), "base", eng.ID), kNow, ApplyParaRevisar)
	two := 2
	if err := e.s.ReviewDocument(id, "aceitar", &two, kNow); !errors.Is(err, ErrDocChanged) {
		t.Fatalf("versão velha: err = %v", err)
	}
	if d, cur, _ := e.doc(id); d.Status != domain.DocParaRevisar || !reflect.DeepEqual(texts(cur), v1) {
		t.Fatalf("a ação não podia ter sido aplicada: %+v", d)
	}
	three := 3
	if err := e.s.ReviewDocument(id, "aceitar", &three, kNow); err != nil {
		t.Fatal(err)
	}
	// Sem pendente, vale a versão atual.
	if err := e.s.ReviewDocument(id, "tirar", &two, kNow); !errors.Is(err, ErrDocChanged) {
		t.Fatalf("sem pendente, versão errada: err = %v", err)
	}
	if err := e.s.ReviewDocument(id, "tirar", &three, kNow); err != nil {
		t.Fatal(err)
	}
}

func TestReviewRemoveThenSweepIgnores(t *testing.T) {
	e := newKEnv(t)
	eng := e.interest(nil, "espaco", "ENG")
	id := e.apply(e.input("100", 1, "Página", kBlocks(v1Texts("alfa")...), "base", eng.ID), kNow, ApplyNovo)
	e.review(id, "tirar")
	d, cur, _ := e.doc(id)
	if d.Status != domain.DocRecusado || len(cur) != 0 || e.count("knowledge_fts") != 0 {
		t.Fatalf("tirada: %+v, %d blocos", d, len(cur))
	}
	e.apply(e.input("100", 2, "Página", kBlocks(v1Texts("beta")...), "base", eng.ID), kNow, ApplyRecusado)
	if d, _, _ := e.doc(id); d.Status != domain.DocRecusado || d.Version != 1 {
		t.Fatalf("recusada mudou: %+v", d)
	}
	e.review(id, "desfazer")
	if _, _, _, err := e.s.GetDocument(id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("depois de desfazer: err = %v", err)
	}
	e.apply(e.input("100", 2, "Página", kBlocks(v1Texts("beta")...), "base", eng.ID), kNow, ApplyNovo)
}

// TestReviewUndoForcesFullCheck: Desfazer limpa o last_full_at dos itens que
// cobriam a página, e só deles. Assim a próxima varredura confere esses itens
// por inteiro e lê de novo até a página antiga, que a incremental não lista.
func TestReviewUndoForcesFullCheck(t *testing.T) {
	e := newKEnv(t)
	eng := e.interest(nil, "espaco", "ENG")
	ops := e.interest(nil, "espaco", "OPS")
	other := e.interest(nil, "label", "adr")
	for _, in := range []domain.KnowledgeInterest{eng, ops, other} {
		at := kNow
		if err := e.s.SetInterestStats(in.ID, 1, 0, &at, ""); err != nil {
			t.Fatal(err)
		}
	}
	id := e.apply(e.input("100", 1, "Página", kBlocks(v1Texts("alfa")...), "base", eng.ID, ops.ID), kNow, ApplyNovo)
	e.review(id, "tirar")
	e.review(id, "desfazer")
	for _, in := range []domain.KnowledgeInterest{eng, ops} {
		if got, _ := e.s.GetInterest(in.ID); got.LastFullAt != nil {
			t.Errorf("item %s: last_full_at = %v, quer nulo depois de desfazer", in.Value, got.LastFullAt)
		}
	}
	if got, _ := e.s.GetInterest(other.ID); got.LastFullAt == nil {
		t.Error("item que não cobria a página perdeu o last_full_at")
	}
}

func TestReviewApproveCreatesLinkInterest(t *testing.T) {
	e := newKEnv(t)
	id := e.apply(e.input("200", 5, "Achada", kBlocks(v1Texts("beta")[:2]...), "busca"), kNow, ApplyParaRevisar)
	e.review(id, "aprovar")

	d, cur, _ := e.doc(id)
	if d.Status != domain.DocVerificado || d.ReviewReason != "" || d.Origin != "link" || d.RefVersion == nil || *d.RefVersion != 5 {
		t.Fatalf("doc = %+v", d)
	}
	if len(cur) != 2 || !d.Global || !reflect.DeepEqual(d.Origins, []string{"link colado"}) {
		t.Fatalf("blocos = %d, global = %v, origens = %v", len(cur), d.Global, d.Origins)
	}
	list, err := e.s.ListInterests()
	if err != nil || len(list) != 1 {
		t.Fatalf("itens = %+v, %v", list, err)
	}
	in := list[0]
	if in.Kind != "pagina" || in.Value != "200" || in.Origin != "link" || in.Status != "ativo" || in.ProjectID != nil || in.Title != "Achada" {
		t.Fatalf("item = %+v", in)
	}

	// Um item igual que já existe é reaproveitado.
	other := e.apply(e.input("201", 1, "Outra", kBlocks("texto"), "busca"), kNow, ApplyParaRevisar)
	if _, err := e.s.AddInterest(domain.KnowledgeInterest{SourceID: e.src, Kind: "pagina", Value: "201", Origin: "base", Status: "recusado"}, kNow); err != nil {
		t.Fatal(err)
	}
	e.review(other, "aprovar")
	list, _ = e.s.ListInterests()
	if len(list) != 2 || list[1].Status != "ativo" || list[1].Origin != "link" {
		t.Fatalf("itens = %+v, quero 2 com o reaproveitado link e ativo", list)
	}
	if d, _, _ := e.doc(other); d.Origin != "link" || !reflect.DeepEqual(d.Origins, []string{"link colado"}) {
		t.Fatalf("origem = %s, origens = %v", d.Origin, d.Origins)
	}
}

func TestReviewInvalidAction(t *testing.T) {
	e := newKEnv(t)
	eng := e.interest(nil, "espaco", "ENG")
	id := e.apply(e.input("100", 1, "Página", kBlocks("um texto"), "base", eng.ID), kNow, ApplyNovo)
	for _, a := range []string{"aceitar", "aprovar", "recusar", "desfazer", "apagar"} {
		if err := e.s.ReviewDocument(id, a, nil, kNow); !errors.Is(err, ErrKnowledge) {
			t.Errorf("%s numa verificada: err = %v", a, err)
		}
	}
	if err := e.s.ReviewDocument(9999, "tirar", nil, kNow); !errors.Is(err, ErrNotFound) {
		t.Errorf("documento inexistente: err = %v", err)
	}
	e.review(id, "tirar")
	if err := e.s.ReviewDocument(id, "tirar", nil, kNow); !errors.Is(err, ErrKnowledge) {
		t.Errorf("tirar uma recusada: err = %v", err)
	}
}

func TestDeletedBlockIDNotReused(t *testing.T) {
	e := newKEnv(t)
	eng := e.interest(nil, "espaco", "ENG")
	v1 := v1Texts("alfa")
	id := e.apply(e.input("100", 1, "Página", kBlocks(v1...), "base", eng.ID), kNow, ApplyNovo)
	_, cur1, _ := e.doc(id)
	last := cur1[3].ID

	// v2: o último parágrafo sai e entra um novo no meio (mudança pequena).
	v2 := []string{v1[0], kPara("novo", 300), v1[1], v1[2]}
	e.apply(e.input("100", 2, "Página", kBlocks(v2...), "base", eng.ID), kNow, ApplyAtualizado)
	_, cur2, _ := e.doc(id)
	if cur2[1].ID <= last {
		t.Fatalf("bloco novo com id %d, maior anterior %d", cur2[1].ID, last)
	}
	if slices.Contains(ids(cur2), last) {
		t.Fatalf("id apagado %d ainda existe", last)
	}
	if !reflect.DeepEqual([]int64{cur2[0].ID, cur2[2].ID, cur2[3].ID}, ids(cur1)[:3]) {
		t.Fatalf("ids mantidos v1 = %v, v2 = %v", ids(cur1), ids(cur2))
	}
	e.checkFTSSync("bloco apagado")
}

func TestApplyMovesBlocksAcrossSections(t *testing.T) {
	e := newKEnv(t)
	eng := e.interest(nil, "espaco", "ENG")
	a, b, c, d := kPara("alfa", 300), kPara("beta", 300), kPara("gama", 300), kPara("delta", 300)
	blk := func(n int, path string, ord int, text string) blocks.Block {
		return blocks.Block{SectionN: n, SectionPath: path, SectionAnchor: blocks.Anchor(path), Ordinal: ord, Text: text, Hash: blocks.Hash(text)}
	}
	// v1: seções 0 e 3 (SectionN com buraco).
	v1 := []blocks.Block{blk(0, blocks.StartSection, 0, a), blk(0, blocks.StartSection, 1, b), blk(3, "Arquitetura", 0, c), blk(3, "Arquitetura", 1, d)}
	id := e.apply(e.input("100", 1, "Página", v1, "base", eng.ID), kNow, ApplyNovo)
	_, cur1, _ := e.doc(id)
	idOf := map[string]int64{}
	for _, bl := range cur1 {
		idOf[bl.Text] = bl.ID
	}
	if err := e.s.ArchiveBlock(idOf[a], true); err != nil {
		t.Fatal(err)
	}

	// v2: a e b trocam de lugar, d sobe na seção 3 e c vai para a seção 5.
	v2 := []blocks.Block{blk(0, blocks.StartSection, 0, b), blk(0, blocks.StartSection, 1, a), blk(3, "Arquitetura", 0, d), blk(5, "Arquitetura › Limites", 0, c)}
	e.apply(e.input("100", 2, "Página", v2, "base", eng.ID), kNow, ApplyAtualizado)
	_, cur2, _ := e.doc(id)
	if want := []int64{idOf[b], idOf[a], idOf[d], idOf[c]}; !reflect.DeepEqual(ids(cur2), want) {
		t.Fatalf("ids = %v, quero %v", ids(cur2), want)
	}
	for i, bl := range cur2 {
		if bl.SectionN != v2[i].SectionN || bl.Ordinal != v2[i].Ordinal || bl.SectionPath != v2[i].SectionPath || bl.SectionAnchor != v2[i].SectionAnchor {
			t.Fatalf("bloco %d em %d/%d %q, quero %d/%d %q", bl.ID, bl.SectionN, bl.Ordinal, bl.SectionPath, v2[i].SectionN, v2[i].Ordinal, v2[i].SectionPath)
		}
	}
	if !cur2[1].Archived || cur2[0].Archived {
		t.Fatalf("arquivado não acompanhou o bloco: %v %v", cur2[0].Archived, cur2[1].Archived)
	}
	if e.hits("section:limites") != 1 || e.hits("section:arquitetura") != 2 || e.hits(`section:"Início"`) != 2 {
		t.Fatal("a coluna section do FTS não acompanhou a mudança de seção")
	}
	if n := e.hits(`section:limites AND gama0`); n != 1 {
		t.Fatalf("o bloco movido não está na seção nova no FTS (%d)", n)
	}
	e.checkFTSSync("blocos entre seções")
}

func TestRemoveInterestDryRunCount(t *testing.T) {
	e := newKEnv(t)
	a := e.interest(nil, "espaco", "ENG")
	b := e.interest(nil, "label", "adr")
	onlyA := e.apply(e.input("1", 1, "Só A", kBlocks("texto um"), "base", a.ID), kNow, ApplyNovo)
	both := e.apply(e.input("2", 1, "Dos dois", kBlocks("texto dois"), "base", a.ID, b.ID), kNow, ApplyNovo)
	refused := e.apply(e.input("3", 1, "Recusada de A", kBlocks("texto tres"), "base", a.ID), kNow, ApplyNovo)
	e.review(refused, "tirar")

	n, err := e.s.RemoveInterest(a.ID, true)
	if err != nil || n != 1 {
		t.Fatalf("dry = %d, %v; quero 1", n, err)
	}
	if e.count("knowledge_documents") != 3 {
		t.Fatal("o dry apagou documentos")
	}
	if _, err := e.s.GetInterest(a.ID); err != nil {
		t.Fatalf("o dry apagou o item: %v", err)
	}

	n, err = e.s.RemoveInterest(a.ID, false)
	if err != nil || n != 1 {
		t.Fatalf("remover = %d, %v; quero 1", n, err)
	}
	for _, id := range []int64{onlyA, refused} {
		if _, _, _, err := e.s.GetDocument(id); !errors.Is(err, ErrNotFound) {
			t.Errorf("documento %d ficou: %v", id, err)
		}
	}
	d, _, _ := e.doc(both)
	if !reflect.DeepEqual(d.Origins, []string{"label adr"}) {
		t.Fatalf("origens = %v", d.Origins)
	}
	if _, err := e.s.GetInterest(a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("item ficou: %v", err)
	}
	if _, err := e.s.RemoveInterest(a.ID, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("item inexistente: err = %v", err)
	}
	e.checkFTSSync("RemoveInterest")
}

func TestRemoveGlobalKeepsProjectScope(t *testing.T) {
	e := newKEnv(t)
	root, _ := e.s.CreateProject("mono", "/w/mono")
	p, _, err := e.s.CreateChild("app", "/w/mono/app", root.ID)
	if err != nil {
		t.Fatal(err)
	}
	q, _ := e.s.CreateProject("solo", "/w/solo")
	global := e.interest(nil, "espaco", "ENG")
	ofP := e.interest(&p.ID, "espaco", "ENG")
	id := e.apply(e.input("1", 1, "Página", kBlocks("texto"), "base", global.ID, ofP.ID), kNow, ApplyNovo)

	in := func(f DocFilter) bool {
		t.Helper()
		ds, err := e.s.ListDocuments(f)
		if err != nil {
			t.Fatal(err)
		}
		return slices.Contains(docIDs(ds), id)
	}
	scopeP, err := e.s.KnowledgeScope(&p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !in(DocFilter{ProjectIDs: []int64{q.ID}}) {
		t.Fatal("antes: a página global devia aparecer em Q")
	}
	if n, err := e.s.RemoveInterest(global.ID, false); err != nil || n != 0 {
		t.Fatalf("RemoveInterest = %d, %v; quero 0", n, err)
	}
	if in(DocFilter{ProjectIDs: []int64{q.ID}}) {
		t.Error("depois: a página ainda aparece em Q")
	}
	if !in(DocFilter{ProjectIDs: []int64{p.ID}}) || !in(DocFilter{ProjectIDs: scopeP}) {
		t.Error("depois: a página devia aparecer em P")
	}
	if in(DocFilter{ProjectIDs: []int64{root.ID}}) {
		t.Error("depois: a página de P não aparece na raiz sozinha")
	}
	if in(DocFilter{}) {
		t.Error("depois: a página não é mais global")
	}
	d, _, _ := e.doc(id)
	if d.Global || !reflect.DeepEqual(d.ProjectIDs, []int64{p.ID}) {
		t.Fatalf("global = %v, projetos = %v", d.Global, d.ProjectIDs)
	}
}

func TestUnlinkMissingAndDropUncovered(t *testing.T) {
	e := newKEnv(t)
	a := e.interest(nil, "espaco", "ENG")
	b := e.interest(nil, "label", "adr")
	d1 := e.apply(e.input("1", 1, "Um", kBlocks("texto um"), "base", a.ID), kNow, ApplyNovo)
	d2 := e.apply(e.input("2", 1, "Dois", kBlocks("texto dois"), "base", a.ID), kNow, ApplyNovo)
	d3 := e.apply(e.input("3", 1, "Três", kBlocks("texto tres"), "base", a.ID, b.ID), kNow, ApplyNovo)
	d4 := e.apply(e.input("4", 1, "Busca", kBlocks("texto quatro"), "busca"), kNow, ApplyParaRevisar)
	d5 := e.apply(e.input("5", 1, "Sumida", kBlocks("texto cinco"), "base", a.ID), kNow, ApplyNovo)
	if err := e.s.MarkGone(d5, domain.GoneNaoExiste, kNow); err != nil {
		t.Fatal(err)
	}

	unlinked, err := e.s.UnlinkMissing(a.ID, []string{"1"})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(unlinked)
	if !reflect.DeepEqual(unlinked, []int64{d2, d3, d5}) {
		t.Fatalf("desligados = %v, quero %v", unlinked, []int64{d2, d3, d5})
	}
	removed, err := e.s.DropUncovered([]int64{d2, d3, d4, d5})
	if err != nil || removed != 1 {
		t.Fatalf("DropUncovered = %d, %v; quero 1", removed, err)
	}
	if _, _, _, err := e.s.GetDocument(d2); !errors.Is(err, ErrNotFound) {
		t.Errorf("d2 ficou: %v", err)
	}
	for _, id := range []int64{d1, d3, d4, d5} {
		if _, _, _, err := e.s.GetDocument(id); err != nil {
			t.Errorf("documento %d saiu: %v", id, err)
		}
	}
	if d, _, _ := e.doc(d5); d.Status != domain.DocSumiu {
		t.Errorf("sumida: %s", d.Status)
	}
	if e.hits("dois") != 0 {
		t.Error("o FTS ainda acha o texto apagado")
	}
	e.checkFTSSync("DropUncovered")
}

func TestGoneAndPurge(t *testing.T) {
	e := newKEnv(t)
	eng := e.interest(nil, "espaco", "ENG")
	v1 := v1Texts("alfa")
	gone := e.apply(e.input("1", 2, "Sumida", kBlocks(v1...), "base", eng.ID), kNow, ApplyNovo)
	kept := e.apply(e.input("2", 1, "Fica", kBlocks("texto que fica"), "base", eng.ID), kNow, ApplyNovo)
	found := e.apply(e.input("3", 1, "Da busca", kBlocks("texto da busca"), "busca"), kNow, ApplyParaRevisar)

	if err := e.s.MarkGone(gone, "talvez", kNow); !errors.Is(err, ErrKnowledge) {
		t.Fatalf("motivo inválido: err = %v", err)
	}
	if err := e.s.MarkGone(9999, domain.GoneNaoExiste, kNow); !errors.Is(err, ErrNotFound) {
		t.Fatalf("documento inexistente: err = %v", err)
	}
	if err := e.s.MarkGone(gone, domain.GoneSemPermissao, kNow); err != nil {
		t.Fatal(err)
	}
	d, cur, _ := e.doc(gone)
	if d.Status != domain.DocSumiu || d.GoneAt == nil || !d.GoneAt.Equal(kNow) || d.GoneReason != domain.GoneSemPermissao || len(cur) != 4 {
		t.Fatalf("sumida: %+v, %d blocos", d, len(cur))
	}
	ds, err := e.s.ListDocuments(DocFilter{Status: domain.DocSumiu, AllScopes: true})
	if err != nil || len(ds) != 1 || ds[0].ID != gone || ds[0].GoneReason != domain.GoneSemPermissao {
		t.Fatalf("ListDocuments(sumiu) = %+v, %v", ds, err)
	}
	if ds, _ := e.s.ListDocuments(DocFilter{Status: domain.DocVerificado, AllScopes: true}); !reflect.DeepEqual(docIDs(ds), []int64{kept}) {
		t.Fatalf("Verificadas = %v", docIDs(ds))
	}
	st, _ := e.s.DocStates(e.src, []string{"1"})
	if st["1"].Status != domain.DocSumiu {
		t.Fatalf("DocStates = %+v", st)
	}

	// Voltou com a mesma versão: é versão nova, volta a Verificado.
	e.apply(e.input("1", 2, "Sumida", kBlocks(v1...), "base", eng.ID), kNow, ApplyAtualizado)
	d, _, _ = e.doc(gone)
	if d.Status != domain.DocVerificado || d.GoneAt != nil || d.GoneReason != "" {
		t.Fatalf("voltou: %+v", d)
	}

	// Sumiu de novo; a segunda marca não reinicia a contagem dos 30 dias.
	if err := e.s.MarkGone(gone, domain.GoneNaoExiste, kNow); err != nil {
		t.Fatal(err)
	}
	if err := e.s.MarkGone(gone, domain.GoneNaoExiste, kNow.AddDate(0, 0, 20)); err != nil {
		t.Fatal(err)
	}
	if n, err := e.s.PurgeKnowledge(kNow.AddDate(0, 0, 29)); err != nil || n != 0 {
		t.Fatalf("purge com 29 dias = %d, %v", n, err)
	}
	if n, err := e.s.PurgeKnowledge(kNow.AddDate(0, 0, 31)); err != nil || n != 2 {
		t.Fatalf("purge com 31 dias = %d, %v; quero 2", n, err)
	}
	for _, id := range []int64{gone, found} {
		if _, _, _, err := e.s.GetDocument(id); !errors.Is(err, ErrNotFound) {
			t.Errorf("documento %d ficou: %v", id, err)
		}
	}
	if ds, _ := e.s.ListDocuments(DocFilter{AllScopes: true}); !reflect.DeepEqual(docIDs(ds), []int64{kept}) {
		t.Fatalf("ficaram = %v", docIDs(ds))
	}
	e.checkFTSSync("PurgeKnowledge")

	// Uma recusada não vira sumida.
	refused := e.apply(e.input("4", 1, "Recusada", kBlocks("texto"), "base", eng.ID), kNow, ApplyNovo)
	e.review(refused, "tirar")
	if err := e.s.MarkGone(refused, domain.GoneNaoExiste, kNow); err != nil {
		t.Fatal(err)
	}
	if d, _, _ := e.doc(refused); d.Status != domain.DocRecusado || d.GoneAt != nil {
		t.Fatalf("recusada marcada como sumida: %+v", d)
	}
}

func TestArchiveSurvivesSmallChange(t *testing.T) {
	e := newKEnv(t)
	eng := e.interest(nil, "espaco", "ENG")
	v1 := v1Texts("alfa")
	id := e.apply(e.input("100", 1, "Página", kBlocks(v1...), "base", eng.ID), kNow, ApplyNovo)
	_, cur, _ := e.doc(id)
	if err := e.s.ArchiveBlock(cur[0].ID, true); err != nil {
		t.Fatal(err)
	}
	v2 := slices.Clone(v1)
	v2[2] = editWord(v2[2], "editado")
	e.apply(e.input("100", 2, "Página", kBlocks(v2...), "base", eng.ID), kNow, ApplyAtualizado)
	_, cur2, _ := e.doc(id)
	if cur2[0].ID != cur[0].ID || !cur2[0].Archived || cur2[1].Archived {
		t.Fatalf("arquivado: %+v", cur2[:2])
	}
	if err := e.s.ArchiveBlock(cur[0].ID, false); err != nil {
		t.Fatal(err)
	}
	if _, cur3, _ := e.doc(id); cur3[0].Archived {
		t.Fatal("desarquivar não valeu")
	}
	if err := e.s.ArchiveBlock(9999, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bloco inexistente: err = %v", err)
	}
}

func TestKnowledgeScopeFamily(t *testing.T) {
	s := newTestStore(t)
	root, _ := s.CreateProject("mono", "/w/mono")
	app, _, err := s.CreateChild("app", "/w/mono/app", root.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.KnowledgeScope(&app.ID)
	if err != nil || !reflect.DeepEqual(got, []int64{app.ID, root.ID}) {
		t.Fatalf("filho = %v, %v", got, err)
	}
	got, err = s.KnowledgeScope(&root.ID)
	if err != nil || !reflect.DeepEqual(got, []int64{root.ID}) {
		t.Fatalf("raiz = %v, %v", got, err)
	}
	got, err = s.KnowledgeScope(nil)
	if err != nil || got != nil {
		t.Fatalf("nil = %v, %v", got, err)
	}
	missing := int64(9999)
	if _, err := s.KnowledgeScope(&missing); !errors.Is(err, ErrNotFound) {
		t.Fatalf("inexistente: err = %v", err)
	}
}

func TestWipeKnowledge(t *testing.T) {
	e := newKEnv(t)
	eng := e.interest(nil, "espaco", "ENG")
	e.apply(e.input("1", 1, "Um", kBlocks(v1Texts("alfa")...), "base", eng.ID), kNow, ApplyNovo)
	e.apply(e.input("2", 1, "Dois", kBlocks("texto"), "busca"), kNow, ApplyParaRevisar)
	if _, _, err := e.s.StartSweep("", kNow); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.CreateAsk(domain.KnowledgeAsk{Question: "como?", Agent: "claude", StartedAt: kNow}); err != nil {
		t.Fatal(err)
	}
	conn := domain.KnowledgeConnection{Site: "https://exemplo.atlassian.net", Account: "pessoa@exemplo.com", State: "ok"}
	if err := e.s.PutKnowledgeConnection(conn); err != nil {
		t.Fatal(err)
	}

	if err := e.s.WipeKnowledge(); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"knowledge_sources", "knowledge_interests", "knowledge_documents", "knowledge_document_interests",
		"knowledge_blocks", "knowledge_fts", "knowledge_sweeps", "knowledge_asks"} {
		if n := e.count(table); n != 0 {
			t.Errorf("%s com %d linhas", table, n)
		}
	}
	if got, err := e.s.GetKnowledgeConnection(); err != nil || got != conn {
		t.Fatalf("a conexão devia ficar: %+v, %v", got, err)
	}
	if _, _, ok, err := e.s.KnowledgeSource(); err != nil || ok {
		t.Fatalf("KnowledgeSource depois de apagar: ok = %v, %v", ok, err)
	}
}

func TestFTSInSyncAfterRemovals(t *testing.T) {
	e := newKEnv(t)
	eng := e.interest(nil, "espaco", "ENG")
	gone := func(word string) {
		t.Helper()
		if n := e.hits(word); n != 0 {
			t.Fatalf("o FTS ainda acha %q (%d)", word, n)
		}
	}

	// RemoveInterest
	only := e.interest(nil, "label", "rm")
	e.apply(e.input("1", 1, "Um", kBlocks("palavra rmint aqui", "outro bloco"), "base", only.ID), kNow, ApplyNovo)
	if _, err := e.s.RemoveInterest(only.ID, false); err != nil {
		t.Fatal(err)
	}
	e.checkFTSSync("RemoveInterest")
	gone("rmint")

	// DropUncovered
	drop := e.interest(nil, "label", "drop")
	d := e.apply(e.input("2", 1, "Dois", kBlocks("palavra dropw aqui"), "base", drop.ID), kNow, ApplyNovo)
	if _, err := e.s.UnlinkMissing(drop.ID, nil); err != nil {
		t.Fatal(err)
	}
	if n, err := e.s.DropUncovered([]int64{d}); err != nil || n != 1 {
		t.Fatalf("DropUncovered = %d, %v", n, err)
	}
	e.checkFTSSync("DropUncovered")
	gone("dropw")

	// PurgeKnowledge
	p := e.apply(e.input("3", 1, "Três", kBlocks("palavra purgew aqui"), "base", eng.ID), kNow, ApplyNovo)
	if err := e.s.MarkGone(p, domain.GoneNaoExiste, kNow); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.PurgeKnowledge(kNow.AddDate(0, 0, 31)); err != nil {
		t.Fatal(err)
	}
	e.checkFTSSync("PurgeKnowledge")
	gone("purgew")

	// tirar
	tr := e.apply(e.input("4", 1, "Quatro", kBlocks("palavra tirarw aqui"), "base", eng.ID), kNow, ApplyNovo)
	e.review(tr, "tirar")
	e.checkFTSSync("tirar")
	gone("tirarw")

	// recusar
	rc := e.apply(e.input("5", 1, "Cinco", kBlocks("palavra recusarw aqui"), "busca"), kNow, ApplyParaRevisar)
	e.review(rc, "recusar")
	e.checkFTSSync("recusar")
	gone("recusarw")

	// desfazer
	e.review(tr, "desfazer")
	e.checkFTSSync("desfazer")
	if e.count("knowledge_documents") != 1 {
		t.Fatalf("documentos = %d, quero 1 (a recusada)", e.count("knowledge_documents"))
	}

	// aceitar uma versão com blocos a menos
	v1 := v1Texts("velhow")
	ac := e.apply(e.input("6", 1, "Seis", kBlocks(v1...), "base", eng.ID), kNow, ApplyNovo)
	e.apply(e.input("6", 2, "Seis", kBlocks(kPara("novow", 300), kPara("maisw", 300)), "base", eng.ID), kNow, ApplyParaRevisar)
	e.review(ac, "aceitar")
	e.checkFTSSync("aceitar")
	gone("velhowa0")
	if _, cur, _ := e.doc(ac); len(cur) != 2 {
		t.Fatalf("blocos depois de aceitar = %d", len(cur))
	}
}

func TestListDocumentsScopes(t *testing.T) {
	e := newKEnv(t)
	p, _ := e.s.CreateProject("api", "/w/api")
	q, _ := e.s.CreateProject("web", "/w/web")
	g := e.interest(nil, "espaco", "ENG")
	ip := e.interest(&p.ID, "espaco", "OPS")
	iq := e.interest(&q.ID, "label", "web")
	dg := e.apply(e.input("1", 1, "Global", kBlocks("texto g"), "base", g.ID), kNow, ApplyNovo)
	dp := e.apply(e.input("2", 1, "Projeto api", kBlocks("texto p"), "base", ip.ID), kNow, ApplyNovo)
	dq := e.apply(e.input("3", 1, "Projeto web", kBlocks("texto q"), "base", iq.ID), kNow, ApplyNovo)
	db := e.apply(e.input("4", 1, "Busca", kBlocks("texto b"), "busca"), kNow, ApplyParaRevisar)

	list := func(f DocFilter) []int64 {
		t.Helper()
		ds, err := e.s.ListDocuments(f)
		if err != nil {
			t.Fatal(err)
		}
		return docIDs(ds)
	}
	sorted := func(xs ...int64) []int64 { slices.Sort(xs); return xs }
	if got := list(DocFilter{AllScopes: true}); !reflect.DeepEqual(got, sorted(dg, dp, dq, db)) {
		t.Errorf("AllScopes = %v", got)
	}
	if got := list(DocFilter{}); !reflect.DeepEqual(got, sorted(dg, db)) {
		t.Errorf("sem projeto = %v", got)
	}
	if got := list(DocFilter{ProjectIDs: []int64{p.ID}}); !reflect.DeepEqual(got, sorted(dg, dp, db)) {
		t.Errorf("[P] = %v", got)
	}
	if got := list(DocFilter{Status: domain.DocParaRevisar, AllScopes: true}); !reflect.DeepEqual(got, []int64{db}) {
		t.Errorf("para revisar = %v", got)
	}
	if got := list(DocFilter{Term: "projeto", AllScopes: true}); !reflect.DeepEqual(got, sorted(dp, dq)) {
		t.Errorf("termo = %v", got)
	}
	pages, toReview, err := e.s.KnowledgeCounts()
	if err != nil || pages != 4 || toReview != 1 {
		t.Fatalf("KnowledgeCounts = %d, %d, %v", pages, toReview, err)
	}
	d, _, _ := e.doc(dp)
	if d.Global || !reflect.DeepEqual(d.ProjectIDs, []int64{p.ID}) || !reflect.DeepEqual(d.Origins, []string{"espaço OPS"}) {
		t.Fatalf("doc de P = %+v", d)
	}
}

func TestApplySmallAfterBigReturnsVerified(t *testing.T) {
	e := newKEnv(t)
	eng := e.interest(nil, "espaco", "ENG")
	v1 := v1Texts("alfa")
	id := e.apply(e.input("100", 1, "Página", kBlocks(v1...), "base", eng.ID), kNow, ApplyNovo)
	_, cur1, _ := e.doc(id)
	e.apply(e.input("100", 2, "Página", kBlocks(v1Texts("omega")...), "base", eng.ID), kNow, ApplyParaRevisar)

	// A v3 volta perto da referência (v1): segue Verificada sem revisão.
	v3 := slices.Clone(v1)
	v3[1] = editWord(v3[1], "ajuste")
	e.apply(e.input("100", 3, "Página", kBlocks(v3...), "base", eng.ID), kNow, ApplyAtualizado)
	d, cur, pend := e.doc(id)
	if d.Status != domain.DocVerificado || d.ReviewReason != "" || d.PendingVersion != nil || len(pend) != 0 {
		t.Fatalf("doc = %+v, %d pendentes", d, len(pend))
	}
	if d.Version != 3 || d.RefVersion == nil || *d.RefVersion != 1 {
		t.Fatalf("versão = %d, ref = %v", d.Version, d.RefVersion)
	}
	if !reflect.DeepEqual(texts(cur), v3) || !reflect.DeepEqual(ids(cur), ids(cur1)) {
		t.Fatalf("blocos = %v, ids %v (v1 %v)", texts(cur), ids(cur), ids(cur1))
	}
	if st, _ := e.s.DocStates(e.src, []string{"100"}); st["100"].Version != 3 {
		t.Fatalf("DocStates = %+v", st)
	}
	e.checkFTSSync("pequena depois de grande")
}

func TestApplyGoneBackWithBigChangeToReview(t *testing.T) {
	e := newKEnv(t)
	eng := e.interest(nil, "espaco", "ENG")
	v1, v2 := v1Texts("alfa"), v1Texts("omega")
	id := e.apply(e.input("100", 1, "Página", kBlocks(v1...), "base", eng.ID), kNow, ApplyNovo)
	if err := e.s.MarkGone(id, domain.GoneNaoExiste, kNow); err != nil {
		t.Fatal(err)
	}
	e.apply(e.input("100", 2, "Página", kBlocks(v2...), "base", eng.ID), kNow, ApplyParaRevisar)
	d, cur, pend := e.doc(id)
	if d.Status != domain.DocParaRevisar || d.ReviewReason != domain.ReviewMudouMuito || d.GoneAt != nil || d.GoneReason != "" {
		t.Fatalf("doc = %+v", d)
	}
	if !reflect.DeepEqual(texts(cur), v1) || !reflect.DeepEqual(texts(pend), v2) {
		t.Fatalf("atuais = %v, pendentes = %v", texts(cur), texts(pend))
	}
}

func TestApplyRefusedLinksNewInterest(t *testing.T) {
	e := newKEnv(t)
	a := e.interest(nil, "espaco", "ENG")
	b := e.interest(nil, "label", "adr")
	id := e.apply(e.input("1", 1, "Página", kBlocks("texto"), "base", a.ID), kNow, ApplyNovo)
	e.review(id, "tirar")
	e.apply(e.input("1", 2, "Página", kBlocks("texto novo"), "base", a.ID, b.ID), kNow, ApplyRecusado)

	if n, err := e.s.RemoveInterest(a.ID, false); err != nil || n != 0 {
		t.Fatalf("RemoveInterest = %d, %v; quero 0", n, err)
	}
	d, cur, _ := e.doc(id)
	if d.Status != domain.DocRecusado || d.Version != 1 || len(cur) != 0 || !reflect.DeepEqual(d.Origins, []string{"label adr"}) {
		t.Fatalf("recusada = %+v, %d blocos", d, len(cur))
	}
	e.apply(e.input("1", 3, "Página", kBlocks("texto novo"), "base", b.ID), kNow, ApplyRecusado)
}

func TestReviewRemoveFromReviewAndGone(t *testing.T) {
	e := newKEnv(t)
	eng := e.interest(nil, "espaco", "ENG")
	big := e.apply(e.input("1", 1, "Grande", kBlocks(v1Texts("alfa")...), "base", eng.ID), kNow, ApplyNovo)
	e.apply(e.input("1", 2, "Grande", kBlocks(v1Texts("omega")...), "base", eng.ID), kNow, ApplyParaRevisar)
	gone := e.apply(e.input("2", 1, "Sumida", kBlocks("palavra sumidaw aqui"), "base", eng.ID), kNow, ApplyNovo)
	if err := e.s.MarkGone(gone, domain.GoneSemPermissao, kNow); err != nil {
		t.Fatal(err)
	}

	e.review(big, "tirar")
	d, cur, pend := e.doc(big)
	if d.Status != domain.DocRecusado || d.ReviewReason != "" || d.PendingVersion != nil || len(cur) != 0 || len(pend) != 0 {
		t.Fatalf("tirada em revisão: %+v, %d blocos, %d pendentes", d, len(cur), len(pend))
	}
	e.review(gone, "tirar")
	d, cur, _ = e.doc(gone)
	if d.Status != domain.DocRecusado || d.GoneAt != nil || d.GoneReason != "" || len(cur) != 0 {
		t.Fatalf("tirada sumida: %+v, %d blocos", d, len(cur))
	}
	if e.count("knowledge_fts") != 0 || e.hits("sumidaw") != 0 {
		t.Fatal("o FTS ainda tem blocos das tiradas")
	}
	e.checkFTSSync("tirar em revisão e sumida")
}

// Página que saiu de todos os itens sai da curadoria: apagar o projeto leva os
// itens dele por cascata, e a página que só eles cobriam sai junto, em
// qualquer estado (como no RemoveInterest), com os blocos e as linhas do FTS. A coberta também por um item global fica, e a da
// busca sem item segue o próprio ciclo.
func TestDeleteProjectDropsOrphanPages(t *testing.T) {
	e := newKEnv(t)
	p, err := e.s.CreateProject("solo", "/w/solo")
	if err != nil {
		t.Fatal(err)
	}
	only := e.interest(&p.ID, "espaco", "ENG")
	global := e.interest(nil, "label", "adr")
	orphan := e.apply(e.input("1", 1, "Só do projeto", kBlocks("zebraorfa texto do projeto"), "base", only.ID), kNow, ApplyNovo)
	shared := e.apply(e.input("2", 1, "Também global", kBlocks("girafacompartilhada texto"), "base", only.ID, global.ID), kNow, ApplyNovo)
	search := e.apply(e.input("3", 1, "Da busca", kBlocks("lontrabusca texto"), "busca"), kNow, ApplyParaRevisar)
	// A sumida e a recusada do projeto saem também, como no RemoveInterest.
	gone := e.apply(e.input("4", 1, "Sumida", kBlocks("texto sumido"), "base", only.ID), kNow, ApplyNovo)
	if err := e.s.MarkGone(gone, domain.GoneNaoExiste, kNow); err != nil {
		t.Fatal(err)
	}
	refused := e.apply(e.input("5", 1, "Recusada", kBlocks("texto recusado"), "base", only.ID), kNow, ApplyNovo)
	e.review(refused, "tirar")

	if err := e.s.DeleteProject(p.ID); err != nil {
		t.Fatal(err)
	}
	for name, id := range map[string]int64{"só do projeto": orphan, "sumida": gone, "recusada": refused} {
		if _, _, _, err := e.s.GetDocument(id); !errors.Is(err, ErrNotFound) {
			t.Errorf("a página %s ficou: %v", name, err)
		}
	}
	var n int
	if err := e.s.DB.QueryRow(`SELECT count(*) FROM knowledge_blocks WHERE document_id = ?`, orphan).Scan(&n); err != nil || n != 0 {
		t.Errorf("blocos da página apagada = %d, %v", n, err)
	}
	if e.hits("zebraorfa") != 0 {
		t.Error("o FTS ainda acha o texto da página apagada")
	}
	for _, id := range []int64{shared, search} {
		if _, _, _, err := e.s.GetDocument(id); err != nil {
			t.Errorf("documento %d saiu: %v", id, err)
		}
	}
	e.checkFTSSync("DeleteProject")
}

// DropOrphans é a rede de segurança: tira toda página verificada ou para
// revisar, fora da busca, que ficou sem item; a sumida, a recusada e a da
// busca ficam.
func TestDropOrphans(t *testing.T) {
	e := newKEnv(t)
	a := e.interest(nil, "espaco", "ENG")
	lost := e.apply(e.input("1", 1, "Perdida", kBlocks("castorperdido texto"), "base", a.ID), kNow, ApplyNovo)
	kept := e.apply(e.input("2", 1, "Ligada", kBlocks("texto ligado"), "base", a.ID), kNow, ApplyNovo)
	gone := e.apply(e.input("3", 1, "Sumida", kBlocks("texto sumido"), "base", a.ID), kNow, ApplyNovo)
	search := e.apply(e.input("4", 1, "Da busca", kBlocks("texto da busca"), "busca"), kNow, ApplyParaRevisar)
	if err := e.s.MarkGone(gone, domain.GoneNaoExiste, kNow); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.DB.Exec(`DELETE FROM knowledge_document_interests WHERE document_id IN (?, ?)`, lost, gone); err != nil {
		t.Fatal(err)
	}
	removed, err := e.s.DropOrphans()
	if err != nil || removed != 1 {
		t.Fatalf("DropOrphans = %d, %v; quero 1", removed, err)
	}
	if _, _, _, err := e.s.GetDocument(lost); !errors.Is(err, ErrNotFound) {
		t.Errorf("a página sem item ficou: %v", err)
	}
	for _, id := range []int64{kept, gone, search} {
		if _, _, _, err := e.s.GetDocument(id); err != nil {
			t.Errorf("documento %d saiu: %v", id, err)
		}
	}
	if e.hits("castorperdido") != 0 {
		t.Error("o FTS ainda acha o texto apagado")
	}
	e.checkFTSSync("DropOrphans")
}

// DocStates é da fonte dada: o mesmo id de página em outro site não conta.
func TestDocStatesPerSource(t *testing.T) {
	e := newKEnv(t)
	other, err := e.s.EnsureKnowledgeSource("https://outro.atlassian.net", kNow)
	if err != nil {
		t.Fatal(err)
	}
	a := e.interest(nil, "espaco", "ENG")
	mine := e.apply(e.input("100", 1, "Daqui", kBlocks("texto daqui"), "base", a.ID), kNow, ApplyNovo)
	in := e.input("100", 7, "De lá", kBlocks("texto de la"), "busca")
	in.SourceID = other
	theirs := e.apply(in, kNow, ApplyParaRevisar)
	st, err := e.s.DocStates(e.src, []string{"100"})
	if err != nil {
		t.Fatal(err)
	}
	if got := st["100"]; got.ID != mine || got.Version != 1 {
		t.Errorf("DocStates(fonte daqui) = %+v, quero o documento %d na versão 1", got, mine)
	}
	st, err = e.s.DocStates(other, []string{"100"})
	if err != nil {
		t.Fatal(err)
	}
	if got := st["100"]; got.ID != theirs || got.Version != 7 {
		t.Errorf("DocStates(outra fonte) = %+v, quero o documento %d na versão 7", got, theirs)
	}
}
