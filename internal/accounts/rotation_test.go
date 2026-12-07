package accounts

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

var rotNow = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

// win cria uma janela com uso e reset em `resets` (zero = sem reset conhecido).
func win(pct float64, resets time.Time) domain.PlanWindowState {
	w := domain.PlanWindowState{UsedPct: pct, ReceivedAt: rotNow}
	if !resets.IsZero() {
		r := resets
		w.ResetsAt = &r
	}
	return w
}

var (
	futuro  = rotNow.Add(2 * time.Hour)
	passado = rotNow.Add(-time.Hour)
)

func TestUsedPct(t *testing.T) {
	tests := []struct {
		nome  string
		usage Usage
		want  float64
	}{
		{"maior janela vence", Usage{"five_hour": win(91, futuro), "seven_day": win(40, futuro)}, 91},
		{"janela vencida é ignorada", Usage{"five_hour": win(95, passado), "seven_day": win(40, futuro)}, 40},
		{"sem leitura é zero", nil, 0},
		{"sem reset conhecido conta", Usage{"seven_day": win(33, time.Time{})}, 33},
	}
	for _, tc := range tests {
		t.Run(tc.nome, func(t *testing.T) {
			if got := tc.usage.UsedPct(rotNow); got != tc.want {
				t.Fatalf("UsedPct = %v, quer %v", got, tc.want)
			}
		})
	}
}

func TestActive(t *testing.T) {
	todos := func(string) bool { return true }
	tests := []struct {
		nome     string
		list     []string
		usage    map[string]Usage
		loggedIn func(string) bool
		want     string
	}{
		{
			nome:  "principal disponível",
			list:  []string{"a", "b"},
			usage: map[string]Usage{"a": {"five_hour": win(20, futuro)}},
			want:  "a",
		},
		{
			nome:  "principal no limite cede para a próxima",
			list:  []string{"a", "b"},
			usage: map[string]Usage{"a": {"five_hour": win(91, futuro)}},
			want:  "b",
		},
		{
			nome:  "principal volta quando o reset vence",
			list:  []string{"a", "b"},
			usage: map[string]Usage{"a": {"five_hour": win(91, passado)}},
			want:  "a",
		},
		{
			nome: "nenhuma disponível devolve a principal",
			list: []string{"a", "b"},
			usage: map[string]Usage{
				"a": {"five_hour": win(91, futuro)},
				"b": {"five_hour": win(95, futuro)},
			},
			want: "a",
		},
		{
			nome:  "reserva sem leitura é disponível",
			list:  []string{"a", "b"},
			usage: map[string]Usage{"a": {"five_hour": win(91, futuro)}},
			want:  "b",
		},
		{
			nome:     "reserva sem login é pulada",
			list:     []string{"a", "b"},
			usage:    map[string]Usage{"a": {"five_hour": win(91, futuro)}},
			loggedIn: func(n string) bool { return n == "a" },
			want:     "a",
		},
		{
			nome:  "lista de uma conta no limite devolve ela",
			list:  []string{"a"},
			usage: map[string]Usage{"a": {"five_hour": win(99, futuro)}},
			want:  "a",
		},
		{
			nome: "lista vazia devolve vazio",
			list: nil,
			want: "",
		},
	}
	for _, tc := range tests {
		t.Run(tc.nome, func(t *testing.T) {
			lg := tc.loggedIn
			if lg == nil {
				lg = todos
			}
			got := Active(tc.list, tc.usage, lg, 90, rotNow)
			if got != tc.want {
				t.Fatalf("Active = %q, quer %q", got, tc.want)
			}
		})
	}
}

func TestNext(t *testing.T) {
	tests := []struct {
		nome   string
		list   []string
		from   string
		usage  map[string]Usage
		want   string
		wantOK bool
	}{
		{
			nome:   "vai para a primeira disponível além de from",
			list:   []string{"a", "b", "c"},
			from:   "a",
			usage:  map[string]Usage{"a": {"five_hour": win(91, futuro)}, "b": {"five_hour": win(95, futuro)}, "c": {"five_hour": win(10, futuro)}},
			want:   "c",
			wantOK: true,
		},
		{
			nome:   "nenhuma além de from disponível",
			list:   []string{"a", "b", "c"},
			from:   "a",
			usage:  map[string]Usage{"a": {"five_hour": win(91, futuro)}, "b": {"five_hour": win(95, futuro)}, "c": {"five_hour": win(95, futuro)}},
			want:   "",
			wantOK: false,
		},
		{
			nome:   "lista de uma conta não tem para onde ir",
			list:   []string{"a"},
			from:   "a",
			want:   "",
			wantOK: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.nome, func(t *testing.T) {
			got, ok := Next(tc.list, tc.from, tc.usage, func(string) bool { return true }, 90, rotNow)
			if got != tc.want || ok != tc.wantOK {
				t.Fatalf("Next = (%q, %v), quer (%q, %v)", got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestLoggedIn(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("LoggedIn depende de .credentials.json (Linux)")
	}
	com := t.TempDir()
	if err := os.WriteFile(filepath.Join(com, ".credentials.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !LoggedIn(com) {
		t.Fatal("LoggedIn = false com .credentials.json, quer true")
	}
	sem := t.TempDir()
	if LoggedIn(sem) {
		t.Fatal("LoggedIn = true sem .credentials.json, quer false")
	}
}

// Sem leitura (nenhuma janela vigente) não é o mesmo que 0%: a limpeza das
// trocas precisa distinguir.
func TestHasReading(t *testing.T) {
	tests := []struct {
		nome  string
		usage Usage
		want  bool
	}{
		{"sem leitura", nil, false},
		{"mapa vazio", Usage{}, false},
		{"só janela vencida", Usage{"five_hour": win(95, passado)}, false},
		{"janela vigente", Usage{"five_hour": win(0, futuro)}, true},
		{"sem reset conhecido conta", Usage{"seven_day": win(33, time.Time{})}, true},
	}
	for _, tc := range tests {
		t.Run(tc.nome, func(t *testing.T) {
			if got := tc.usage.HasReading(rotNow); got != tc.want {
				t.Fatalf("HasReading = %v, quer %v", got, tc.want)
			}
		})
	}
}

func TestWindowReset(t *testing.T) {
	u := Usage{"five_hour": win(95, passado), "seven_day": win(40, futuro)}
	if !u.WindowReset("five_hour", rotNow) {
		t.Fatal("five_hour com resets_at no passado deveria ter reiniciado")
	}
	if u.WindowReset("seven_day", rotNow) {
		t.Fatal("seven_day com resets_at no futuro não reiniciou")
	}
	if (Usage{}).WindowReset("five_hour", rotNow) {
		t.Fatal("sem leitura não há reset conhecido")
	}
	if (Usage{"five_hour": win(95, time.Time{})}).WindowReset("five_hour", rotNow) {
		t.Fatal("sem resets_at não há reset conhecido")
	}
}
