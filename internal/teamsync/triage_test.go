package teamsync

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/store"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

type stubSummarizer struct {
	gotDir  string
	gotTask syncproto.TriageTask
	summary string
	done    chan struct{}
}

func (s *stubSummarizer) Summarize(_ context.Context, dir string, task syncproto.TriageTask) (string, error) {
	s.gotDir = dir
	s.gotTask = task
	return s.summary, nil
}

func TestPullTriagesSummarizesAndReportsBack(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "cockpit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	repoPath := filepath.Join(t.TempDir(), "loja")
	proj, err := st.CreateProject("loja", repoPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.LinkTeamProject(store.TeamLink{
		ProjectID:       proj.ID,
		TeamProjectID:   7,
		TeamProjectName: "Loja",
		RepoURL:         "github.com/org/loja",
		LinkedAt:        time.Now(),
	}, false); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var updates []syncproto.TriageUpdate
	doneCh := make(chan struct{}, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/sync/v1/triages":
			_ = json.NewEncoder(w).Encode([]syncproto.TriageTask{{
				TriageID:        42,
				CardKey:         "PRD-10",
				ProjectID:       7,
				ProjectName:     "Loja",
				Title:           "Exportar CSV",
				Goal:            "Baixar pedidos",
				RequestedByName: "Ana",
			}})
		case "POST /api/sync/v1/triages/42":
			var u syncproto.TriageUpdate
			_ = json.NewDecoder(r.Body).Decode(&u)
			mu.Lock()
			updates = append(updates, u)
			isDone := u.Status == "done"
			mu.Unlock()
			if isDone {
				select {
				case doneCh <- struct{}{}:
				default:
				}
			}
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(srv.Close)

	sum := &stubSummarizer{summary: "Resumo técnico pronto."}
	s := &Syncer{
		St:         st,
		ConfigPath: filepath.Join(t.TempDir(), "team.json"),
		Now:        time.Now,
		Summarizer: sum,
	}
	cfg := &Config{URL: srv.URL, Token: "tok-1", DeviceID: 1}
	cl := s.client(cfg)

	s.pullTriages(context.Background(), cl, cfg)

	select {
	case <-doneCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout esperando envio do resumo para o servidor")
	}

	if sum.gotDir != repoPath {
		t.Fatalf("dir = %q, esperado %q", sum.gotDir, repoPath)
	}
	notifs, err := st.ListTeamNotifications(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(notifs) != 1 || notifs[0].Status != "done" || notifs[0].Summary != "Resumo técnico pronto." {
		t.Fatalf("notificações locais inesperadas: %+v", notifs)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(updates) < 2 || updates[0].Status != "summarizing" || updates[len(updates)-1].Status != "done" {
		t.Fatalf("updates enviados ao servidor: %+v", updates)
	}
}

type blockingSummarizer struct{}

func (blockingSummarizer) Summarize(ctx context.Context, _ string, _ syncproto.TriageTask) (string, error) {
	<-ctx.Done()
	return "", ctx.Err()
}

func TestRunTriageSummaryReportsTimeoutToServer(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "cockpit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	old := triageSummaryTimeout
	triageSummaryTimeout = 20 * time.Millisecond
	t.Cleanup(func() { triageSummaryTimeout = old })

	got := make(chan syncproto.TriageUpdate, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var u syncproto.TriageUpdate
		_ = json.NewDecoder(r.Body).Decode(&u)
		got <- u
	}))
	t.Cleanup(srv.Close)

	s := &Syncer{St: st, Now: time.Now, Summarizer: blockingSummarizer{}}
	s.runTriageSummary(&Client{URL: srv.URL, Token: "tok-1"}, "", syncproto.TriageTask{TriageID: 42, CardKey: "PRD-10"})

	select {
	case u := <-got:
		if u.Status != "error" {
			t.Fatalf("status = %q, esperado error", u.Status)
		}
	default:
		t.Fatal("o servidor do time não foi avisado do timeout")
	}
}
