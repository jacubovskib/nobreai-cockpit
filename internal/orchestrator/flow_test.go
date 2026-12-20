package orchestrator

import (
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"testing"
)

func flowFixture(t *testing.T, level string) Flow {
	t.Helper()
	in := Input{Options: Options{Scope: "both", Level: level, Budget: 100}, Prices: map[string]domain.Price{"test": {Model: "test", InputPerM: 1, OutputPerM: 1}}}
	for i, role := range []string{"lead", "arch", "engineer", "qa"} {
		in.Team = append(in.Team, domain.Persona{ID: int64(i + 1), Active: true, PersonaProfile: domain.PersonaProfile{Name: role, Role: role, Routes: map[string][]domain.PersonaRoute{"main": {{Provider: "litellm", Model: "test"}}}}})
	}
	p, e := Build(in)
	if e != nil {
		t.Fatal(e)
	}
	return Flow{Plan: p, State: Ready}
}

func TestGateMatrix(t *testing.T) {
	for level, want := range map[string]int{"N1": 5, "N2": 4, "N3": 2} {
		f := flowFixture(t, level)
		count := 0
		for n := 0; f.State != Completed && n < 20; n++ {
			switch f.State {
			case Ready:
				if e := f.Begin(); e != nil {
					t.Fatal(e)
				}
				if e := f.Finish(Delivery{Summary: "ok", Outcome: "pass"}, "tree"); e != nil {
					t.Fatal(e)
				}
			case Waiting:
				if e := f.Decide("a", "outra", f.Digest, "approve", ""); e == nil {
					t.Fatal("papel inválido")
				}
				if e := f.Decide("a", f.Pending[0], "antigo", "approve", ""); e == nil {
					t.Fatal("hash antigo")
				}
				if e := f.Decide("a", f.Pending[0], f.Digest, "approve", ""); e != nil {
					t.Fatal(e)
				}
				count++
			default:
				t.Fatal(f.State)
			}
		}
		if f.State != Completed || count != want {
			t.Fatal(level, f.State, count)
		}
	}
}
func TestQALimit(t *testing.T) {
	f := flowFixture(t, "N3")
	for i := 0; i < 25 && f.State == Ready; i++ {
		if e := f.Begin(); e != nil {
			t.Fatal(e)
		}
		d := Delivery{Outcome: "pass", Summary: "ok"}
		if f.Current().ID == "qa" {
			d.Outcome = "fix"
			d.Target = "front"
		}
		if e := f.Finish(d, "tree"); e != nil {
			t.Fatal(e)
		}
	}
	if f.State != Paused || f.Failures != 3 || f.Current().ID != "front" {
		t.Fatal(f)
	}
}

func TestPauseResumeCancelAndAdjust(t *testing.T) {
	f := flowFixture(t, "N1")
	if e := f.Control("pause", "Dev"); e != nil {
		t.Fatal(e)
	}
	if e := f.Begin(); e == nil {
		t.Fatal("iniciou pausado")
	}
	if e := f.Control("resume", "Dev"); e != nil {
		t.Fatal(e)
	}
	if e := f.Begin(); e != nil {
		t.Fatal(e)
	}
	if e := f.Finish(Delivery{Summary: "ok", Outcome: "pass"}, "base"); e != nil {
		t.Fatal(e)
	}
	old := f.Digest
	if e := f.Decide("A", "Negócio", old, "approve", ""); e != nil {
		t.Fatal(e)
	}
	if e := f.Decide("B", "Produto", old, "adjust", "rever objetivo"); e != nil {
		t.Fatal(e)
	}
	if e := f.Begin(); e != nil {
		t.Fatal(e)
	}
	if e := f.Finish(Delivery{Summary: "ajustado", Outcome: "pass"}, "base"); e != nil {
		t.Fatal(e)
	}
	if len(f.Pending) != 2 || f.Digest == old {
		t.Fatal(f)
	}
	if e := f.Control("cancel", "Dev"); e != nil {
		t.Fatal(e)
	}
	if e := f.Control("resume", "Dev"); e == nil {
		t.Fatal("retomou após cancelar")
	}
}

func TestQABackendRetrySkipsFrontend(t *testing.T) {
	f := flowFixture(t, "N3")
	for _, step := range []string{"lead", "arch", "back", "front", "review", "qa", "back", "review"} {
		if f.Current().ID != step {
			t.Fatalf("esperava %s, veio %s", step, f.Current().ID)
		}
		if e := f.Begin(); e != nil {
			t.Fatal(e)
		}
		d := Delivery{Outcome: "pass", Summary: "ok"}
		if step == "qa" {
			d.Outcome = "fix"
			d.Target = "back"
		}
		if e := f.Finish(d, "tree"); e != nil {
			t.Fatal(e)
		}
	}
	if f.Current().ID != "qa" {
		t.Fatal(f.Current())
	}
}
