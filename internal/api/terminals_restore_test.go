package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/adapter/agy"
	"github.com/nobretech/nobreai-cockpit/internal/adapter/claude"
	"github.com/nobretech/nobreai-cockpit/internal/adapter/kiro"
	"github.com/nobretech/nobreai-cockpit/internal/agents"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/pty"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

func openRestoreTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "cockpit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// resumerAdapter é um adaptador de teste que implementa adapter.Resumer.
type resumerAdapter struct {
	binAdapter
}

func (a resumerAdapter) ResumeCommand(bin, sessionID string) []string {
	if sessionID == "" {
		return []string{bin}
	}
	return []string{bin, "--resume", sessionID}
}

func TestAdaptersResumeCommand(t *testing.T) {
	cl := claude.New(nil, adapter.Deps{})
	if got := adapter.ResumeCommand(cl, "/b/claude", "s-1"); !slices.Equal(got, []string{"/b/claude", "--resume", "s-1"}) {
		t.Fatalf("claude resume = %q", got)
	}
	if got := adapter.ResumeCommand(cl, "/b/claude", ""); !slices.Equal(got, []string{"/b/claude"}) {
		t.Fatalf("claude empty = %q", got)
	}

	kr := kiro.New(nil, adapter.Deps{})
	if got := adapter.ResumeCommand(kr, "/b/kiro-cli", "s-2"); !slices.Equal(got, []string{"/b/kiro-cli", "chat", "--v3", "--resume-id", "s-2"}) {
		t.Fatalf("kiro resume = %q", got)
	}
	if got := adapter.ResumeCommand(kr, "/b/kiro-cli", ""); !slices.Equal(got, []string{"/b/kiro-cli", "chat", "--v3"}) {
		t.Fatalf("kiro empty = %q", got)
	}

	ag := agy.New(nil, adapter.Deps{})
	if got := adapter.ResumeCommand(ag, "/b/agy", "s-3"); !slices.Equal(got, []string{"/b/agy", "--resume", "s-3"}) {
		t.Fatalf("agy resume = %q", got)
	}
	if got := adapter.ResumeCommand(ag, "/b/agy", ""); !slices.Equal(got, []string{"/b/agy"}) {
		t.Fatalf("agy empty = %q", got)
	}
}

func TestSaveAndRestoreTerminalsSnapshot(t *testing.T) {
	st := openRestoreTestStore(t)
	now := time.Date(2026, 12, 4, 21, 0, 0, 0, time.UTC)

	dirCard := t.TempDir()
	dirNoCard := t.TempDir()
	proj, err := st.CreateProject("app", dirCard)
	if err != nil {
		t.Fatal(err)
	}
	card, err := st.CreateCard(domain.Card{ProjectID: proj.ID, Title: "Tarefa A", Column: domain.EmAndamento})
	if err != nil {
		t.Fatal(err)
	}

	// Script que imprime os argumentos e NOBRE_RESUME recebidos e fica aberto.
	bin := writeFakeAgent(t, `echo "ARGS=$* RESUME=$NOBRE_RESUME"; sleep 30`)
	ad := &resumerAdapter{binAdapter: binAdapter{bin: bin}}
	reg := agents.New(ad)

	mgr1 := pty.NewManager(pty.Options{})
	t.Cleanup(mgr1.Close)

	// 1. Terminal da plataforma com sessão viva ligada ao card (título automático).
	tmPlat, err := mgr1.Start(pty.StartSpec{
		Argv: []string{bin}, Dir: dirCard, Agent: "claude", Origin: termOriginPlatform, Cols: 110, Rows: 32,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.StartSession(domain.Session{
		ID: "claude:conv-card", Agent: "claude", ProviderSessionID: "conv-card",
		CardID: &card.ID, ProjectID: &proj.ID, PID: tmPlat.Info().PID, Cwd: dirCard,
		StartedAt: now, LastEventAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	// 2. Terminal da plataforma sem card, com título customizado e sessão viva.
	tmNoCard, err := mgr1.Start(pty.StartSpec{
		Argv: []string{bin}, Dir: dirNoCard, Agent: "claude", Origin: termOriginPlatform, Title: "Meu terminal", Cols: 90, Rows: 28,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.StartSession(domain.Session{
		ID: "claude:conv-livre", Agent: "claude", ProviderSessionID: "conv-livre",
		PID: tmNoCard.Info().PID, Cwd: dirNoCard, StartedAt: now, LastEventAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	// 3. Terminal `nobre run` COM CLI conectado: não entra no snapshot, mas recebe ResumeHint.
	tmRunAttached, err := mgr1.Start(pty.StartSpec{
		Argv: []string{bin}, Dir: dirCard, Agent: "claude", Origin: termOriginRun,
	})
	if err != nil {
		t.Fatal(err)
	}
	releaseCLI := tmRunAttached.AttachCLI()
	defer releaseCLI()
	if err := st.StartSession(domain.Session{
		ID: "claude:conv-run", Agent: "claude", ProviderSessionID: "conv-run",
		CardID: &card.ID, ProjectID: &proj.ID, PID: tmRunAttached.Info().PID, Cwd: dirCard,
		StartedAt: now, LastEventAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	// 4. Terminal `nobre run` SOLTO (Ctrl+]): entra no snapshot como plataforma.
	tmRunDetached, err := mgr1.Start(pty.StartSpec{
		Argv: []string{bin}, Dir: dirCard, CardKey: card.Key, Agent: "claude", Origin: termOriginRun,
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = tmRunDetached

	snapPath := filepath.Join(t.TempDir(), "terminals-restore.json")
	if err := SaveTerminalsSnapshot(st, mgr1, snapPath, now); err != nil {
		t.Fatalf("SaveTerminalsSnapshot: %v", err)
	}

	// Confere o ResumeHint no terminal `nobre run` conectado.
	ck, sid := tmRunAttached.ResumeHint()
	if ck != card.Key || sid != "conv-run" {
		t.Fatalf("ResumeHint = (%q, %q), quero (%q, %q)", ck, sid, card.Key, "conv-run")
	}

	// Fecha o manager antigo (simula shutdown do nobred).
	mgr1.Close()

	// Novo manager (simula startup do nobred 5 segundos depois).
	mgr2 := pty.NewManager(pty.Options{})
	t.Cleanup(mgr2.Close)
	deps := Deps{
		Agents:    reg,
		Terminals: mgr2,
		Hub:       NewHub(),
		Now:       func() time.Time { return now.Add(5 * time.Second) },
	}
	n := RestoreTerminalsSnapshot(st, deps, snapPath, DefaultRestoreMaxAge, t.Logf)
	if n != 3 {
		t.Fatalf("restored = %d, quero 3", n)
	}
	// Consumo único: arquivo removido e segunda chamada restaura 0.
	if _, err := os.Stat(snapPath); !os.IsNotExist(err) {
		t.Fatalf("arquivo de snapshot deveria ter sido removido: %v", err)
	}
	if n2 := RestoreTerminalsSnapshot(st, deps, snapPath, DefaultRestoreMaxAge, t.Logf); n2 != 0 {
		t.Fatalf("segunda restauração = %d, quero 0", n2)
	}

	list := mgr2.List()
	if len(list) != 3 {
		t.Fatalf("terminais restaurados = %d, quero 3", len(list))
	}
	// Confere metadados e saída real do processo restaurado.
	var sawCard, sawFree bool
	for _, info := range list {
		tm, ok := mgr2.Get(info.ID)
		if !ok {
			t.Fatalf("terminal %s não encontrado", info.ID)
		}
		out := readTermUntil(t, tm, "ARGS=")
		if info.Dir == dirCard && info.Cols == 110 && info.Rows == 32 {
			sawCard = true
			if info.CardKey != card.Key || info.Title != card.Key {
				t.Fatalf("terminal com card: CardKey=%q Title=%q (quero %q)", info.CardKey, info.Title, card.Key)
			}
			if !strings.Contains(out, "ARGS=--resume conv-card RESUME="+card.Key) {
				t.Fatalf("saída terminal com card = %q", out)
			}
		}
		if info.Dir == dirNoCard {
			sawFree = true
			if info.CardKey != "" || info.Title != "Meu terminal" {
				t.Fatalf("terminal livre: CardKey=%q Title=%q", info.CardKey, info.Title)
			}
			if !strings.Contains(out, "ARGS=--resume conv-livre RESUME=") {
				t.Fatalf("saída terminal livre = %q", out)
			}
		}
	}
	if !sawCard || !sawFree {
		t.Fatalf("faltou terminal esperado: sawCard=%v sawFree=%v", sawCard, sawFree)
	}
}

func TestRestoreTerminalsSnapshotExpired(t *testing.T) {
	st := openRestoreTestStore(t)
	now := time.Date(2026, 12, 4, 21, 0, 0, 0, time.UTC)
	snapPath := filepath.Join(t.TempDir(), "terminals-restore.json")
	b, _ := json.Marshal(TerminalSnapshot{
		SavedAt:   now.Add(-5 * time.Minute),
		Terminals: []SavedTerminal{{Agent: "claude", Dir: t.TempDir()}},
	})
	if err := os.WriteFile(snapPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
	mgr := pty.NewManager(pty.Options{})
	t.Cleanup(mgr.Close)
	deps := Deps{
		Agents:    agents.New(&resumerAdapter{binAdapter: binAdapter{bin: "/bin/true"}}),
		Terminals: mgr,
		Now:       func() time.Time { return now },
	}
	if n := RestoreTerminalsSnapshot(st, deps, snapPath, DefaultRestoreMaxAge, t.Logf); n != 0 {
		t.Fatalf("snapshot expirado restaurou %d, quero 0", n)
	}
	if _, err := os.Stat(snapPath); !os.IsNotExist(err) {
		t.Fatalf("snapshot expirado deveria ter sido apagado")
	}
}

func TestCreateTerminalWithResumeSessionID(t *testing.T) {
	st := openRestoreTestStore(t)
	bin := writeFakeAgent(t, `echo "ARGS=$* RESUME=$NOBRE_RESUME"; sleep 10`)
	mgr := pty.NewManager(pty.Options{})
	t.Cleanup(mgr.Close)
	h := New(st, Deps{
		Agents:    agents.New(&resumerAdapter{binAdapter: binAdapter{bin: bin}}),
		Terminals: mgr,
	})
	body, _ := json.Marshal(map[string]any{
		"agent":             "claude",
		"dir":               t.TempDir(),
		"resume_key":        "NAC-99",
		"resume_session_id": "sess-xyz",
		"args":              []string{"--ignored"},
	})
	req := httptest.NewRequest("POST", "http://127.0.0.1:7420/api/terminals", bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var info pty.Info
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	tm, ok := mgr.Get(info.ID)
	if !ok {
		t.Fatal("terminal não encontrado")
	}
	out := readTermUntil(t, tm, "ARGS=")
	if !strings.Contains(out, "ARGS=--resume sess-xyz RESUME=NAC-99") {
		t.Fatalf("saída = %q", out)
	}
}

func writeFakeAgent(t *testing.T, script string) string {
	t.Helper()
	if fakeExes { // todos os usos imprimem os argumentos e o NOBRE_RESUME e esperam
		return installFake(t, "", fakeSpec{Mode: "args"})
	}
	p := filepath.Join(t.TempDir(), "fake-agent")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func readTermUntil(t *testing.T, tm *pty.Terminal, needle string) string {
	t.Helper()
	snap, out, unsub := tm.Subscribe()
	defer unsub()
	var buf bytes.Buffer
	buf.Write(snap)
	if strings.Contains(buf.String(), needle) {
		return buf.String()
	}
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	for {
		select {
		case chunk, ok := <-out:
			if !ok {
				return buf.String()
			}
			buf.Write(chunk)
			if strings.Contains(buf.String(), needle) {
				return buf.String()
			}
		case <-timer.C:
			t.Fatalf("timeout esperando %q; saída até agora: %q", needle, buf.String())
		}
	}
}

func TestRestoreReabreNaContaDoTerminal(t *testing.T) {
	e := newRotEnv(t)
	if err := os.MkdirAll(e.projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Mapa diz nobretech, mas o terminal salvo estava em bravonix
	if err := accounts.WriteMap(e.mapPath, []accounts.MapEntry{{ProjectDir: e.projDir, ConfigDir: e.nobre}}); err != nil {
		t.Fatal(err)
	}

	bin := writeFakeAgent(t, `sleep 30`)
	ad := &resumerAdapter{binAdapter: binAdapter{bin: bin}}
	reg := agents.New(ad)

	mgr1 := pty.NewManager(pty.Options{})
	t.Cleanup(mgr1.Close)
	_, err := mgr1.Start(pty.StartSpec{
		Argv: []string{bin}, Dir: e.projDir, Agent: "claude", Origin: termOriginPlatform, Account: "bravonix",
	})
	if err != nil {
		t.Fatal(err)
	}

	snapPath := filepath.Join(t.TempDir(), "terminals-restore.json")
	if err := SaveTerminalsSnapshot(e.st, mgr1, snapPath, e.now); err != nil {
		t.Fatalf("SaveTerminalsSnapshot: %v", err)
	}
	mgr1.Close()

	mgr2 := pty.NewManager(pty.Options{})
	t.Cleanup(mgr2.Close)
	deps := e.s.deps
	deps.Agents = reg
	deps.Terminals = mgr2
	deps.Now = func() time.Time { return e.now.Add(5 * time.Second) }

	n := RestoreTerminalsSnapshot(e.st, deps, snapPath, DefaultRestoreMaxAge, t.Logf)
	if n != 1 {
		t.Fatalf("restored = %d, quero 1", n)
	}
	list := mgr2.List()
	if len(list) != 1 || list[0].Account != "bravonix" {
		t.Fatalf("terminais restaurados = %+v, quero Account=bravonix", list)
	}
}
