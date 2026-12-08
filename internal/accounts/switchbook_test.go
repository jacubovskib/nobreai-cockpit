package accounts

import (
	"strings"
	"sync"
	"testing"
	"time"
)

func newSw(session string) Switch {
	return Switch{SessionID: session, CardKey: "NAC-162", From: "bravonix", To: "nobretech", Window: "five_hour", Pct: 91, Platform: true}
}

func TestSwitchBookOfferTwice(t *testing.T) {
	b := NewSwitchBook()
	if !b.Offer(newSw("s1")) {
		t.Fatal("primeira oferta deveria criar")
	}
	if b.Offer(newSw("s1")) {
		t.Fatal("segunda oferta deveria ser ignorada")
	}
	sw, ok := b.Get("s1")
	if !ok || sw.State != "pending" || sw.CreatedAt.IsZero() {
		t.Fatalf("estado inesperado: %+v", sw)
	}
}

func TestSwitchBookCancelAndForce(t *testing.T) {
	b := NewSwitchBook()
	b.Offer(newSw("s1"))
	if !b.Cancel("s1") {
		t.Fatal("cancel deveria funcionar")
	}
	if sw, _ := b.Get("s1"); sw.State != "cancelled" {
		t.Fatalf("estado %s", sw.State)
	}
	if b.Cancel("s1") {
		t.Fatal("cancel de cancelada deve ser false")
	}
	re := newSw("s1")
	re.Pct = 95
	if b.Offer(re) {
		t.Fatal("95 não deve reabrir")
	}
	re.Pct = 100
	if !b.Offer(re) {
		t.Fatal("100 deve reabrir")
	}
	sw, _ := b.Get("s1")
	if sw.State != "pending" || !sw.Forced {
		t.Fatalf("esperava pending forçada: %+v", sw)
	}
}

func TestSwitchBookTurnEndNoSwitchOrNotPlatform(t *testing.T) {
	b := NewSwitchBook()
	if h, ok := b.TurnEnd("x", false, true); h != "" || ok {
		t.Fatal("sem troca")
	}
	sw := newSw("s1")
	sw.Platform = false
	b.Offer(sw)
	if h, ok := b.TurnEnd("s1", false, true); h != "" || ok {
		t.Fatal("não platform")
	}
}

func TestSwitchBookHoldText(t *testing.T) {
	b := NewSwitchBook()
	b.Offer(newSw("s1"))
	h, ok := b.TurnEnd("s1", false, true)
	want := `NobreAI Cockpit: a conta do Claude "bravonix" chegou a 91% do limite de 5h. Ao fim deste turno o card NAC-162 reabre na conta "nobretech". Registre agora onde parou com nobre note "<onde parei>" e encerre o turno sem começar outra tarefa.`
	if !ok || h != want {
		t.Fatalf("hold=%q ok=%v", h, ok)
	}
	if sw, _ := b.Get("s1"); sw.State != "held" {
		t.Fatalf("estado %s", sw.State)
	}
	sw := newSw("s2")
	sw.Window = "seven_day"
	sw.Pct = 99.6
	if got := HoldText(sw); !strings.Contains(got, "100% do limite semanal") {
		t.Fatalf("texto: %s", got)
	}
}

func TestSwitchBookHeldStopActiveRunsExecutorOnce(t *testing.T) {
	b := NewSwitchBook()
	ch := make(chan Switch, 4)
	b.SetExecutor(func(sw Switch) { ch <- sw })
	b.Offer(newSw("s1"))
	b.TurnEnd("s1", false, true)
	h, ok := b.TurnEnd("s1", true, true)
	if h != "" || !ok {
		t.Fatalf("h=%q ok=%v", h, ok)
	}
	select {
	case sw := <-ch:
		if sw.SessionID != "s1" {
			t.Fatal("sessão errada")
		}
	case <-time.After(time.Second):
		t.Fatal("executor não chamado")
	}
	if h, ok := b.TurnEnd("s1", true, true); h != "" || ok {
		t.Fatal("running não trata")
	}
	select {
	case <-ch:
		t.Fatal("executor chamado duas vezes")
	case <-time.After(50 * time.Millisecond):
	}
}

func TestSwitchBookStartIdempotentConcurrent(t *testing.T) {
	b := NewSwitchBook()
	var mu sync.Mutex
	n := 0
	done := make(chan struct{}, 16)
	b.SetExecutor(func(Switch) { mu.Lock(); n++; mu.Unlock(); done <- struct{}{} })
	b.Offer(newSw("s1"))
	var wg sync.WaitGroup
	var cm sync.Mutex
	trues := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if b.Start("s1") {
				cm.Lock()
				trues++
				cm.Unlock()
			}
		}()
	}
	wg.Wait()
	<-done
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if trues != 1 || n != 1 {
		t.Fatalf("trues=%d n=%d", trues, n)
	}
}

func TestSwitchBookStartWithoutExecutor(t *testing.T) {
	b := NewSwitchBook()
	b.Offer(newSw("s1"))
	if !b.Start("s1") {
		t.Fatal("deveria iniciar")
	}
	if sw, _ := b.Get("s1"); sw.State != "running" {
		t.Fatal("running")
	}
	if b.Start("nada") {
		t.Fatal("sem troca")
	}
}

func TestSwitchBookFinish(t *testing.T) {
	b := NewSwitchBook()
	b.Offer(newSw("s1"))
	b.Start("s1")
	b.Finish("s1", "t2", "")
	sw, _ := b.Get("s1")
	if sw.State != "done" || sw.NewTerminalID != "t2" {
		t.Fatalf("%+v", sw)
	}
	b.Offer(newSw("s2"))
	b.Start("s2")
	b.Finish("s2", "", "boom")
	sw, _ = b.Get("s2")
	if sw.State != "failed" || sw.Error != "boom" {
		t.Fatalf("%+v", sw)
	}
}

func TestSwitchBookSessionEnded(t *testing.T) {
	b := NewSwitchBook()
	b.Offer(newSw("p"))
	b.Offer(newSw("r"))
	b.Start("r")
	b.Offer(newSw("d"))
	b.Start("d")
	b.Finish("d", "t", "")
	b.Offer(newSw("c"))
	b.Cancel("c")
	b.Offer(newSw("x"))
	b.Claim("x")
	b.Refuse("x", "sem conta")
	for _, id := range []string{"p", "r", "d", "c", "x"} {
		b.SessionEnded(id)
	}
	if _, ok := b.Get("x"); ok {
		t.Fatal("recusada deveria sumir")
	}
	if _, ok := b.Get("p"); ok {
		t.Fatal("p deveria sumir")
	}
	if _, ok := b.Get("c"); ok {
		t.Fatal("c deveria sumir")
	}
	if _, ok := b.Get("r"); !ok {
		t.Fatal("r deveria ficar")
	}
	if _, ok := b.Get("d"); !ok {
		t.Fatal("d deveria ficar")
	}
	if len(b.List()) != 2 {
		t.Fatal("list")
	}
}

func TestSwitchBookClaimSemExecutor(t *testing.T) {
	b := NewSwitchBook()
	ran := make(chan Switch, 1)
	b.SetExecutor(func(sw Switch) { ran <- sw })
	if _, ok := b.Claim("s1"); ok {
		t.Fatal("claim sem troca deveria falhar")
	}
	for _, prep := range []func(){
		func() {},                 // pending
		func() { b.Cancel("s1") }, // cancelled
	} {
		b = NewSwitchBook()
		b.SetExecutor(func(sw Switch) { ran <- sw })
		b.Offer(newSw("s1"))
		prep()
		sw, ok := b.Claim("s1")
		if !ok || sw.State != SwitchRunning {
			t.Fatalf("claim: %+v %v", sw, ok)
		}
		if _, ok := b.Claim("s1"); ok {
			t.Fatal("claim de running deveria falhar")
		}
	}
	select {
	case <-ran:
		t.Fatal("claim não roda o executor")
	case <-time.After(50 * time.Millisecond):
	}
}

func TestSwitchBookSetTarget(t *testing.T) {
	b := NewSwitchBook()
	b.Offer(newSw("s1"))
	b.SetTarget("s1", "outra", "t-1") // pending: ignora
	if sw, _ := b.Get("s1"); sw.To != "nobretech" || sw.OldTerminalID != "" {
		t.Fatalf("mudou fora de running: %+v", sw)
	}
	b.Claim("s1")
	b.SetTarget("s1", "outra", "t-1")
	if sw, _ := b.Get("s1"); sw.To != "outra" || sw.OldTerminalID != "t-1" {
		t.Fatalf("SetTarget: %+v", sw)
	}
	b.SetTarget("nada", "x", "y") // sem troca: sem pânico
}

// Drop tira só a troca running (falha antes de qualquer efeito): a sessão
// pode receber uma oferta nova.
func TestSwitchBookDrop(t *testing.T) {
	b := NewSwitchBook()
	b.Offer(newSw("s1"))
	b.Drop("s1") // pending: fica
	if sw, ok := b.Get("s1"); !ok || sw.State != SwitchPending {
		t.Fatalf("drop de pendente mexeu: %+v %v", sw, ok)
	}
	if _, ok := b.Claim("s1"); !ok {
		t.Fatal("claim recusou")
	}
	b.Drop("s1")
	if _, ok := b.Get("s1"); ok {
		t.Fatal("drop de running deveria tirar a troca")
	}
	if !b.Offer(newSw("s1")) {
		t.Fatal("depois do drop a oferta nova deveria valer")
	}
	b.Claim("s1")
	b.Finish("s1", "t9", "")
	b.Drop("s1") // done: fica
	if sw, ok := b.Get("s1"); !ok || sw.State != SwitchDone {
		t.Fatalf("drop de concluída mexeu: %+v %v", sw, ok)
	}
}

// Refuse só vale para running: a troca fica visível com o motivo, sem o
// terminal antigo (nada foi fechado).
func TestSwitchBookRefuse(t *testing.T) {
	b := NewSwitchBook()
	b.Offer(newSw("s1"))
	b.Refuse("s1", "sem conta") // pending: fica
	if sw, _ := b.Get("s1"); sw.State != SwitchPending || sw.Error != "" {
		t.Fatalf("refuse de pendente mexeu: %+v", sw)
	}
	b.Claim("s1")
	b.SetTarget("s1", "nobretech", "t1")
	b.Refuse("s1", "sem conta")
	sw, ok := b.Get("s1")
	if !ok || sw.State != SwitchRefused || sw.Error != "sem conta" || sw.OldTerminalID != "" {
		t.Fatalf("recusada: %+v %v", sw, ok)
	}
	b.Refuse("nada", "x") // sem troca: sem pânico
}

// Offer numa recusada não duplica; em 100% volta a pendente forçada, como a cancelada.
func TestSwitchBookOfferRefused(t *testing.T) {
	b := NewSwitchBook()
	b.Offer(newSw("s1"))
	b.Claim("s1")
	b.Refuse("s1", "sem conta")
	if b.Offer(newSw("s1")) {
		t.Fatal("oferta repetida não deveria valer")
	}
	if sw, _ := b.Get("s1"); sw.State != SwitchRefused || sw.Error != "sem conta" {
		t.Fatalf("mudou: %+v", sw)
	}
	re := newSw("s1")
	re.Pct = 100
	if !b.Offer(re) {
		t.Fatal("100 deve reabrir")
	}
	if sw, _ := b.Get("s1"); sw.State != SwitchPending || !sw.Forced || sw.Error != "" || sw.Pct != 100 {
		t.Fatalf("esperava pendente forçada: %+v", sw)
	}
	// já forçada e recusada de novo: não força outra vez
	b.Claim("s1")
	b.Refuse("s1", "limite de terminais")
	if b.Offer(re) {
		t.Fatal("recusada já forçada não deveria voltar a pendente")
	}
	if sw, _ := b.Get("s1"); sw.State != SwitchRefused || sw.Error != "limite de terminais" {
		t.Fatalf("mudou: %+v", sw)
	}
}

func TestSwitchBookCancelRefused(t *testing.T) {
	b := NewSwitchBook()
	b.Offer(newSw("s1"))
	b.Claim("s1")
	b.Refuse("s1", "sem conta")
	if !b.Cancel("s1") {
		t.Fatal("cancel de recusada deveria valer")
	}
	if sw, _ := b.Get("s1"); sw.State != SwitchCancelled {
		t.Fatalf("estado %s", sw.State)
	}
}

// Retry só devolve a recusada a pendente, sem o motivo: não inicia a troca
// (da plataforma, quem chama decide pelo turno). Uma que foi segurada antes de
// recusada volta a ser segurada uma vez no próximo fim de turno.
func TestSwitchBookRetry(t *testing.T) {
	b := NewSwitchBook()
	ran := make(chan Switch, 2)
	b.SetExecutor(func(sw Switch) { ran <- sw })
	if b.Retry("nada") {
		t.Fatal("retry sem troca")
	}
	sys := newSw("sys")
	sys.Platform = false
	b.Offer(sys)
	if b.Retry("sys") {
		t.Fatal("retry de pendente deveria ser false")
	}
	b.Claim("sys")
	b.Refuse("sys", "sem conta")
	if !b.Retry("sys") {
		t.Fatal("retry de recusada do sistema recusou")
	}
	if sw, _ := b.Get("sys"); sw.State != SwitchPending || sw.Error != "" {
		t.Fatalf("sistema: %+v", sw)
	}
	b.Offer(newSw("plat"))
	if h, ok := b.TurnEnd("plat", false, true); h == "" || !ok {
		t.Fatal("primeiro fim de turno deveria segurar")
	}
	if h, ok := b.TurnEnd("plat", false, true); h != "" || !ok {
		t.Fatal("segundo fim de turno deveria iniciar")
	}
	<-ran
	b.Refuse("plat", "sem conta")
	if !b.Retry("plat") {
		t.Fatal("retry de recusada da plataforma recusou")
	}
	if sw, _ := b.Get("plat"); sw.State != SwitchPending || sw.Error != "" {
		t.Fatalf("plataforma: %+v", sw)
	}
	select {
	case sw := <-ran:
		t.Fatalf("retry iniciou a troca: %+v", sw)
	case <-time.After(50 * time.Millisecond):
	}
	// retenção de novo, uma vez: o fim de turno segura e só o seguinte inicia
	if h, ok := b.TurnEnd("plat", false, true); h == "" || !ok {
		t.Fatal("depois do retry, o fim de turno deveria segurar de novo")
	}
	if sw, _ := b.Get("plat"); sw.State != SwitchHeld {
		t.Fatalf("plataforma: %+v", sw)
	}
	if h, ok := b.TurnEnd("plat", false, true); h != "" || !ok {
		t.Fatal("o fim de turno seguinte deveria iniciar")
	}
	select {
	case sw := <-ran:
		if sw.SessionID != "plat" {
			t.Fatalf("executor rodou %s", sw.SessionID)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("executor não rodou")
	}
}

func TestSwitchBookDismiss(t *testing.T) {
	b := NewSwitchBook()
	if b.Dismiss("nada") {
		t.Fatal("dismiss sem troca")
	}
	b.Offer(newSw("s1"))
	if b.Dismiss("s1") {
		t.Fatal("dismiss de pendente deveria ser false")
	}
	b.Claim("s1")
	if b.Dismiss("s1") {
		t.Fatal("dismiss de running deveria ser false")
	}
	for name, end := range map[string]func(id string){
		"cancelada": func(id string) { b.Cancel(id) },
		"falhou":    func(id string) { b.Claim(id); b.Finish(id, "", "falhou") },
		"concluída": func(id string) { b.Claim(id); b.Finish(id, "t9", "") },
	} {
		b.Offer(newSw(name))
		end(name)
		if !b.Dismiss(name) {
			t.Fatalf("dismiss de %s recusou", name)
		}
		if _, ok := b.Get(name); ok {
			t.Fatalf("%s ficou no livro", name)
		}
	}
}

// Dispensar uma recusada a esconde (cancelada) sem tirá-la do livro: nova
// leitura abaixo de 100% não oferece de novo; em 100% vale a regra da
// cancelada (pendente forçada), e a regra "força só uma vez" impede o ciclo.
func TestSwitchBookDismissRefused(t *testing.T) {
	b := NewSwitchBook()
	b.Offer(newSw("s1"))
	b.Claim("s1")
	b.Refuse("s1", "sem conta")
	if !b.Dismiss("s1") {
		t.Fatal("dismiss de recusada recusou")
	}
	sw, ok := b.Get("s1")
	if !ok || sw.State != SwitchCancelled {
		t.Fatalf("esperava cancelada no livro: %+v %v", sw, ok)
	}
	if b.Offer(newSw("s1")) {
		t.Fatal("oferta abaixo de 100% não deveria valer depois de dispensar")
	}
	re := newSw("s1")
	re.Pct = 100
	if !b.Offer(re) {
		t.Fatal("100 deve forçar a dispensada")
	}
	if sw, _ := b.Get("s1"); sw.State != SwitchPending || !sw.Forced {
		t.Fatalf("esperava pendente forçada: %+v", sw)
	}
	// forçada, recusada de novo e dispensada: não volta mais
	b.Claim("s1")
	b.Refuse("s1", "limite de terminais")
	if !b.Dismiss("s1") {
		t.Fatal("dismiss da recusada forçada recusou")
	}
	if b.Offer(re) {
		t.Fatal("dispensada já forçada não deveria voltar a pendente")
	}
	if sw, _ := b.Get("s1"); sw.State != SwitchCancelled {
		t.Fatalf("mudou: %+v", sw)
	}
}

// DropBelowLimit tira do livro a recusada e a cancelada (a origem voltou abaixo
// do limite); as outras ficam.
func TestSwitchBookDropBelowLimit(t *testing.T) {
	b := NewSwitchBook()
	if b.DropBelowLimit("nada") {
		t.Fatal("sem troca")
	}
	b.Offer(newSw("p"))
	b.Offer(newSw("c"))
	b.Cancel("c")
	b.Offer(newSw("r"))
	b.Claim("r")
	b.Refuse("r", "x")
	b.Offer(newSw("run"))
	b.Claim("run")
	if b.DropBelowLimit("p") || b.DropBelowLimit("run") {
		t.Fatal("pendente e running não saem")
	}
	if !b.DropBelowLimit("r") || !b.DropBelowLimit("c") {
		t.Fatal("recusada e cancelada deveriam sair")
	}
	if _, ok := b.Get("r"); ok {
		t.Fatal("r ficou no livro")
	}
	if _, ok := b.Get("c"); ok {
		t.Fatal("c ficou no livro")
	}
	if len(b.List()) != 2 {
		t.Fatal("list")
	}
	if !b.Offer(newSw("c")) {
		t.Fatal("nova oferta deveria valer depois de sair")
	}
}

// DropWaiting tira do livro tudo o que ainda não rodou (pendente,
// segurada, recusada, cancelada); a running e as terminadas ficam.
func TestDropWaiting(t *testing.T) {
	b := NewSwitchBook()
	offer := func(id string) { b.Offer(Switch{SessionID: id, From: "a", To: "b", Platform: true}) }
	offer("pend")
	offer("held")
	b.TurnEnd("held", false, true)
	offer("ref")
	b.Claim("ref")
	b.Refuse("ref", "x")
	offer("canc")
	b.Cancel("canc")
	offer("run")
	b.Claim("run")
	offer("done")
	b.Claim("done")
	b.Finish("done", "t2", "")
	if sw, _ := b.Get("held"); sw.State != SwitchHeld {
		t.Fatalf("held: %+v", sw)
	}
	for _, id := range []string{"pend", "held", "ref", "canc"} {
		if !b.DropWaiting(id) {
			t.Fatalf("%s não saiu", id)
		}
		if _, ok := b.Get(id); ok {
			t.Fatalf("%s ficou no livro", id)
		}
	}
	for _, id := range []string{"run", "done", "nenhuma"} {
		if b.DropWaiting(id) {
			t.Fatalf("%s saiu", id)
		}
	}
	if _, ok := b.Get("run"); !ok {
		t.Fatal("a running saiu")
	}
}
