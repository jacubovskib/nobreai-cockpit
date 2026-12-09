package store

import (
	"reflect"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

func TestKVRoundTripDoesNotLeakIntoSettings(t *testing.T) {
	s := newTestStore(t)
	var got map[string][]string
	if ok, err := s.GetKV("subproject_dismissed", &got); err != nil || ok {
		t.Fatalf("ausente: ok=%v err=%v", ok, err)
	}
	if err := s.PutKV("subproject_dismissed", map[string][]string{"1": {"apps/web"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutKV("subproject_dismissed", map[string][]string{"1": {"apps/web", "apps/api"}}); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.GetKV("subproject_dismissed", &got); err != nil || !ok || len(got["1"]) != 2 {
		t.Fatalf("got=%v ok=%v err=%v", got, ok, err)
	}
	st, err := s.GetSettings()
	if err != nil || !reflect.DeepEqual(st, domain.DefaultSettings()) {
		t.Fatalf("settings = %+v err=%v", st, err)
	}
}

// Banco de antes do som: só chaves antigas. Os padrões do som valem sem migração.
func TestGetSettingsSemCamposDeSomUsaPadrao(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.DB.Exec(`INSERT INTO settings(key, value) VALUES ('currency', '"BRL"'), ('grace_min', '7')`); err != nil {
		t.Fatal(err)
	}
	st, err := s.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if st.Currency != "BRL" || st.GraceMin != 7 {
		t.Fatalf("chaves antigas = %+v", st)
	}
	if !st.TerminalSound || st.TerminalSoundVolume != 60 || st.TerminalSoundWorking || !st.TerminalSoundWaiting || !st.TerminalSoundDone {
		t.Fatalf("padrões do som = %+v", st)
	}
}
