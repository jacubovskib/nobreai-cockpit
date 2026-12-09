package activity

import (
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

var t0 = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

func TestMarkRetornaMudanca(t *testing.T) {
	tr := New()
	if !tr.Mark(10, domain.ActivityWorking, t0) {
		t.Fatal("primeira marca devia mudar")
	}
	if tr.Mark(10, domain.ActivityWorking, t0.Add(time.Minute)) {
		t.Fatal("mesmo estado não muda")
	}
	st, at, ok := tr.Get(10)
	if !ok || st != domain.ActivityWorking || !at.Equal(t0) {
		t.Fatalf("Get = %q %v %v; a hora não pode andar sem mudança", st, at, ok)
	}
	if !tr.Mark(10, domain.ActivityDone, t0.Add(2*time.Minute)) {
		t.Fatal("troca de estado devia mudar")
	}
	if st, at, _ := tr.Get(10); st != domain.ActivityDone || !at.Equal(t0.Add(2*time.Minute)) {
		t.Fatalf("Get = %q %v", st, at)
	}
}

func TestPidZeroIgnorado(t *testing.T) {
	tr := New()
	if tr.Mark(0, domain.ActivityWorking, t0) || tr.Mark(-1, domain.ActivityWorking, t0) || tr.Mark(5, "", t0) {
		t.Fatal("pid <= 0 ou estado vazio não marca")
	}
	if _, _, ok := tr.Get(0); ok {
		t.Fatal("Get(0) devia ser ok=false")
	}
}

func TestForgetEsquece(t *testing.T) {
	tr := New()
	tr.Mark(7, domain.ActivityWaiting, t0)
	tr.Forget(7)
	if _, _, ok := tr.Get(7); ok {
		t.Fatal("esquecido")
	}
	if !tr.Mark(7, domain.ActivityWaiting, t0) {
		t.Fatal("depois de esquecer, marcar de novo é mudança")
	}
}
