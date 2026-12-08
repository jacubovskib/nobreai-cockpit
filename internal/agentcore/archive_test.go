package agentcore

import (
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// NOBRE_RESUME de um card arquivado não derruba o início da sessão: ela segue
// sem card e o agente é avisado, com ou sem captura completa.
func TestStartResumeArchivedCard(t *testing.T) {
	for name, cwd := range map[string]string{"projeto": "", "fora do projeto": "/w/outro"} {
		t.Run(name, func(t *testing.T) {
			e, d := newFull(t)
			p := e.project(t)
			c, err := e.st.CreateCard(domain.Card{ProjectID: p.ID, Title: "Migrar OAuth2"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := e.st.ArchiveCard(c.Key, time.Now()); err != nil {
				t.Fatal(err)
			}
			e.handle(t, &d.fakeDriver, Event{Kind: Started, Source: "startup", Cwd: cwd, Env: map[string]string{"NOBRE_RESUME": c.Key}})
			ctx := lastReply(t, &d.fakeDriver).Context
			want := "O card " + c.Key + " está arquivado; a sessão segue sem card. Restaure-o na web antes de retomar."
			if len(ctx) != 1 || !strings.Contains(ctx[0], want) || strings.Contains(ctx[0], "foi ligada ao card") {
				t.Fatalf("contexto = %q", ctx)
			}
			var linked int
			if err := e.st.DB.QueryRow(`SELECT count(*) FROM sessions WHERE card_id IS NOT NULL`).Scan(&linked); err != nil || linked != 0 {
				t.Fatalf("sessões com card = %d (%v)", linked, err)
			}
		})
	}
}
