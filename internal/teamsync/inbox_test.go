package teamsync

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/store"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

// fakeInbox fala o contrato do servidor: GET inbox?after=<seq> e POST inbox/{id}/read.
type fakeInbox struct {
	mu      sync.Mutex
	items   []syncproto.InboxItem
	afters  []int64
	reads   []int64
	readErr int // status devolvido no POST (0 = 204)
	getCode int // status do GET (0 = 200)
}

func (f *fakeInbox) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/sync/v1/inbox":
			if f.getCode != 0 {
				w.WriteHeader(f.getCode)
				return
			}
			after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
			f.afters = append(f.afters, after)
			out := []syncproto.InboxItem{}
			for _, it := range f.items {
				if it.Seq > after {
					out = append(out, it)
				}
			}
			_ = json.NewEncoder(w).Encode(out)
		case r.Method == "POST" && len(r.URL.Path) > len("/api/sync/v1/inbox/"):
			if f.readErr != 0 {
				w.WriteHeader(f.readErr)
				return
			}
			id, _ := strconv.ParseInt(r.URL.Path[len("/api/sync/v1/inbox/"):len(r.URL.Path)-len("/read")], 10, 64)
			f.reads = append(f.reads, id)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	})
}

func newInboxSyncer(t *testing.T, f *fakeInbox) (*Syncer, *store.Store, *Client, *Config, *int) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "cockpit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv := httptest.NewServer(f.handler())
	t.Cleanup(srv.Close)
	changes := 0
	s := &Syncer{
		St:         st,
		ConfigPath: filepath.Join(t.TempDir(), "team.json"),
		Now:        time.Now,
		OnChange: func(kinds ...string) {
			if len(kinds) == 2 && kinds[0] == "team" && kinds[1] == "notifications" {
				changes++
			}
		},
	}
	cfg := &Config{URL: srv.URL, Token: "tok", DeviceID: 1}
	return s, st, s.client(cfg), cfg, &changes
}

func item(id, seq int64, kind, title string) syncproto.InboxItem {
	return syncproto.InboxItem{ID: id, Seq: seq, Kind: kind, CardKey: "PRD-3", Title: title, CreatedAt: time.Now()}
}

func TestPullInbox_GravaDeduplicaEAvisaUI(t *testing.T) {
	f := &fakeInbox{items: []syncproto.InboxItem{item(1, 1, "card_assigned", "Ana atribuiu PRD-3")}}
	s, st, cl, cfg, changes := newInboxSyncer(t, f)

	s.pullInbox(context.Background(), cl, cfg)
	s.pullInbox(context.Background(), cl, cfg)

	ns, _ := st.ListTeamNotifications(10)
	if len(ns) != 1 || ns[0].Kind != "card_assigned" || ns[0].Title != "Ana atribuiu PRD-3" {
		t.Fatalf("%+v", ns)
	}
	if *changes != 1 {
		t.Fatalf("changed(team,notifications) = %d, esperava 1", *changes)
	}
}

func TestPullInbox_NaoGravaTriagem(t *testing.T) {
	f := &fakeInbox{items: []syncproto.InboxItem{item(1, 1, "triage_done", "x"), item(2, 2, "triage_error", "y"), item(3, 3, "question_answered", "z")}}
	s, st, cl, cfg, _ := newInboxSyncer(t, f)
	s.pullInbox(context.Background(), cl, cfg)
	ns, _ := st.ListTeamNotifications(10)
	if len(ns) != 1 || ns[0].Kind != "question_answered" {
		t.Fatalf("%+v", ns)
	}
}

func TestPullInbox_404DoServidorAntigoNaoFalha(t *testing.T) {
	f := &fakeInbox{getCode: http.StatusNotFound}
	s, st, cl, cfg, changes := newInboxSyncer(t, f)
	s.pullInbox(context.Background(), cl, cfg)
	if ns, _ := st.ListTeamNotifications(10); len(ns) != 0 || *changes != 0 {
		t.Fatalf("nada deveria mudar: %+v", ns)
	}
	if s.lastError != "" {
		t.Fatalf("404 não é falha: %q", s.lastError)
	}
}

func TestPullInbox_RetomaPeloCursorDepoisDeOffline(t *testing.T) {
	f := &fakeInbox{items: []syncproto.InboxItem{item(1, 1, "card_assigned", "a"), item(2, 2, "card_assigned", "b")}}
	s, st, cl, cfg, _ := newInboxSyncer(t, f)
	s.pullInbox(context.Background(), cl, cfg)

	// servidor teve avisos novos e uma leitura feita na web (id 1, seq 4) enquanto o nobred estava fora
	r := time.Now()
	f.mu.Lock()
	lido := item(1, 4, "card_assigned", "a")
	lido.ReadAt = &r
	f.items = []syncproto.InboxItem{item(2, 2, "card_assigned", "b"), item(3, 3, "block", "c"), lido}
	f.mu.Unlock()

	// "reinício": novo Syncer sobre o mesmo banco
	s2 := &Syncer{St: st, Now: time.Now}
	s2.pullInbox(context.Background(), cl, cfg)

	f.mu.Lock()
	last := f.afters[len(f.afters)-1]
	f.mu.Unlock()
	if last != 2 {
		t.Fatalf("after = %d, esperava o cursor 2", last)
	}
	ns, _ := st.ListTeamNotifications(10)
	if len(ns) != 3 {
		t.Fatalf("esperava 3 linhas, veio %d", len(ns))
	}
	for _, n := range ns {
		if n.Title == "a" && n.ReadAt == nil {
			t.Fatalf("leitura da web não voltou: %+v", n)
		}
	}
	if c, _ := st.InboxCursor(); c != 4 {
		t.Fatalf("cursor = %d", c)
	}
}

func readLocally(t *testing.T, st *store.Store, title string) {
	t.Helper()
	ns, _ := st.ListTeamNotifications(10)
	for _, n := range ns {
		if n.Title == title {
			if err := st.MarkTeamNotificationRead(n.ID, time.Now()); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("sem aviso %q", title)
}

func TestPushInboxReads_EnviaEMarcaEnviado(t *testing.T) {
	f := &fakeInbox{items: []syncproto.InboxItem{item(11, 1, "card_assigned", "a")}}
	s, st, cl, cfg, _ := newInboxSyncer(t, f)
	s.pullInbox(context.Background(), cl, cfg)
	readLocally(t, st, "a")

	s.pushInboxReads(context.Background(), cl)
	s.pushInboxReads(context.Background(), cl)

	if len(f.reads) != 1 || f.reads[0] != 11 {
		t.Fatalf("envios = %v", f.reads)
	}
	if p, _ := st.PendingInboxReads(); len(p) != 0 {
		t.Fatalf("pendentes = %v", p)
	}
}

func TestPushInboxReads_FalhaMantemPendente(t *testing.T) {
	f := &fakeInbox{items: []syncproto.InboxItem{item(11, 1, "card_assigned", "a")}, readErr: http.StatusBadGateway}
	s, st, cl, cfg, _ := newInboxSyncer(t, f)
	s.pullInbox(context.Background(), cl, cfg)
	readLocally(t, st, "a")

	s.pushInboxReads(context.Background(), cl)
	if p, _ := st.PendingInboxReads(); len(p) != 1 {
		t.Fatalf("deveria seguir pendente: %v", p)
	}
	f.mu.Lock()
	f.readErr = 0
	f.mu.Unlock()
	s.pushInboxReads(context.Background(), cl)
	if p, _ := st.PendingInboxReads(); len(p) != 0 {
		t.Fatalf("deveria ter enviado: %v", p)
	}
}
