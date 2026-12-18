package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/agentcore"
)

func TestTranslateNotification(t *testing.T) {
	e := newEnv(t)
	ev, err := e.a.Translate("", []byte(`{"hook_event_name":"Notification","session_id":"s1","notification_type":"permission_prompt","message":"Claude precisa da sua permissão"}`))
	if err != nil {
		t.Fatal(err)
	}
	if ev.Kind != agentcore.Attention || ev.Notice != "permission_prompt" || ev.ProviderSessionID != "s1" {
		t.Fatalf("evento = %+v", ev)
	}
	// Claude antigo não manda notification_type.
	ev, err = e.a.Translate("Notification", []byte(`{"session_id":"s1"}`))
	if err != nil || ev.Kind != agentcore.Attention || ev.Notice != "" {
		t.Fatalf("sem tipo: %+v %v", ev, err)
	}
}

func TestInstallIncluiNotification(t *testing.T) {
	p := writeSettings(t, `{"hooks":{"Notification":[{"hooks":[{"type":"command","command":"/x/notify-me"}]}]}}`)
	if _, err := InstallHooks(p, bin); err != nil {
		t.Fatal(err)
	}
	h := readHooks(t, p)["Notification"]
	if len(h) != 2 {
		t.Fatalf("Notification = %v", h)
	}
	if !strings.Contains(string(mustRead(t, p)), "/x/notify-me") {
		t.Fatal("perdeu o hook de terceiros")
	}
	if _, has := h[1]["matcher"]; has {
		t.Fatal("Notification não deve ter matcher")
	}
	hk := h[1]["hooks"].([]any)[0].(map[string]any)
	if hk["command"] != bin+" hook claude Notification" || hk["timeout"].(float64) != 10 {
		t.Fatalf("%v", hk)
	}
	first := mustRead(t, p)
	rep, err := InstallHooks(p, bin)
	if err != nil || len(rep.Changed) != 0 || string(mustRead(t, p)) != string(first) {
		t.Fatalf("reinstalar mudou algo: %+v %v", rep, err)
	}
}

func TestHealthPedeReinstalarSemNotification(t *testing.T) {
	e := newEnv(t)
	p := writeSettings(t, `{}`)
	nobre := filepath.Join(t.TempDir(), "nobre")
	if err := os.WriteFile(nobre, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallHooks(p, nobre); err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	json.Unmarshal(mustRead(t, p), &root)
	delete(root["hooks"].(map[string]any), "Notification") // os seis hooks antigos
	b, _ := json.Marshal(root)
	os.WriteFile(p, b, 0o600)
	cli := filepath.Join(t.TempDir(), "claude")
	os.WriteFile(cli, []byte("#!/bin/sh\n"), 0o755)
	e.a.SetPaths(Paths{SettingsPath: p, SkillsDir: t.TempDir(), NobreBin: nobre, ClaudeBin: cli,
		Version: func(string) string { return "2.1.0" }})
	hooks := func() (bool, string) {
		for _, c := range e.a.Detect().Checks {
			if c.Key == "hooks" {
				return c.OK, c.Detail
			}
		}
		t.Fatal("sem a checagem hooks")
		return false, ""
	}
	if ok, detail := hooks(); ok || !strings.Contains(detail, "Notification") {
		t.Fatalf("hooks ok=%v detail=%q", ok, detail)
	}
	if _, err := InstallHooks(p, nobre); err != nil {
		t.Fatal(err)
	}
	if ok, detail := hooks(); !ok {
		t.Fatalf("depois de instalar: %q", detail)
	}
}

func TestUninstallRemoveNotification(t *testing.T) {
	p := writeSettings(t, `{"hooks":{"Notification":[{"hooks":[{"type":"command","command":"/x/notify-me"}]}]}}`)
	if _, err := InstallHooks(p, bin); err != nil {
		t.Fatal(err)
	}
	if _, _, err := UninstallSettings(p, false); err != nil {
		t.Fatal(err)
	}
	h := readHooks(t, p)["Notification"]
	if len(h) != 1 || !strings.Contains(string(mustRead(t, p)), "/x/notify-me") || strings.Contains(string(mustRead(t, p)), "hook claude") {
		t.Fatalf("Notification = %v", h)
	}
}

func TestRenderNotificationVazio(t *testing.T) {
	e := newEnv(t)
	out, err := e.a.Render(agentcore.Event{Kind: agentcore.Attention}, agentcore.Reply{})
	if err != nil || out.Stdout != "" || out.Stderr != "" || out.Exit != 0 {
		t.Fatalf("resposta = %+v %v", out, err)
	}
}
