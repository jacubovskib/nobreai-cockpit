package codex

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"log"
	"math"
	"os"
	"runtime/debug"
	"sync"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/agentcore"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

var _ agentcore.Ingester = (*Adapter)(nil)

// Janelas do plano no histórico, pela duração (window_minutes), não pela
// posição primary/secondary.
const (
	planFiveHourMinutes = 300
	planSevenDayMinutes = 10080
)

// rolloutRate é uma janela de rate_limits na linha token_count.
type rolloutRate struct {
	UsedPercent *float64 `json:"used_percent"`
	// WindowMinutes é número JSON qualquer: 300 e 300.0 valem o mesmo.
	WindowMinutes float64  `json:"window_minutes"`
	ResetsAt      *float64 `json:"resets_at"` // segundos Unix
}

// rolloutPlanLine é o que interessa de uma linha do histórico do Codex
// (rollout-*.jsonl) para as janelas do plano.
type rolloutPlanLine struct {
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Payload   struct {
		Type       string `json:"type"`
		RateLimits *struct {
			Primary   *rolloutRate `json:"primary"`
			Secondary *rolloutRate `json:"secondary"`
		} `json:"rate_limits"`
	} `json:"payload"`
}

var tokenCountMark = []byte(`"token_count"`)

// parsePlan lê as linhas completas de r (terminadas em "\n") e devolve a
// leitura da última linha event_msg/token_count com alguma janela conhecida.
// consumed para no fim da última linha completa: a linha cortada (ainda sendo
// gravada) fica para a próxima leitura. At é o horário da linha (zero se a
// linha não tiver); SessionID fica para quem chama.
func parsePlan(r io.Reader) (reading domain.PlanReading, found bool, consumed int64) {
	br := bufio.NewReaderSize(r, 1<<16)
	for {
		// ReadBytes, não Scanner: as linhas do histórico passam de 64 KB.
		line, err := br.ReadBytes('\n')
		if err != nil {
			// Sem "\n" no fim (EOF ou erro de leitura): linha incompleta.
			return reading, found, consumed
		}
		consumed += int64(len(line))
		if !bytes.Contains(line, tokenCountMark) {
			continue
		}
		if rd, ok := planFromLine(line); ok {
			reading, found = rd, true
		}
	}
}

// planFromLine traduz uma linha token_count; ok é false para outra linha,
// formato desconhecido ou nenhuma janela de 5 h ou 7 dias.
func planFromLine(line []byte) (domain.PlanReading, bool) {
	var l rolloutPlanLine
	if json.Unmarshal(line, &l) != nil || l.Type != "event_msg" || l.Payload.Type != "token_count" || l.Payload.RateLimits == nil {
		return domain.PlanReading{}, false
	}
	rd := domain.PlanReading{Agent: "codex"}
	if t, err := time.Parse(time.RFC3339Nano, l.Timestamp); err == nil {
		rd.At = t
	}
	for _, w := range []*rolloutRate{l.Payload.RateLimits.Primary, l.Payload.RateLimits.Secondary} {
		if w == nil || w.UsedPercent == nil {
			continue
		}
		pw := &domain.PlanWindow{UsedPct: *w.UsedPercent}
		if w.ResetsAt != nil {
			t := time.Unix(int64(*w.ResetsAt), 0)
			pw.ResetsAt = &t
		}
		switch int64(math.Round(w.WindowMinutes)) {
		case planFiveHourMinutes:
			rd.FiveHour = pw
		case planSevenDayMinutes:
			rd.SevenDay = pw
		}
	}
	return rd, rd.FiveHour != nil || rd.SevenDay != nil
}

// planPath é o histórico da sessão principal: o do evento, se veio, senão o
// guardado na sessão.
func planPath(sess domain.Session, ev agentcore.Event) string {
	if ev.TranscriptPath != "" && ev.SubagentID == "" {
		return ev.TranscriptPath
	}
	return sess.TranscriptPath
}

// Ingest lê as janelas do plano do histórico em segundo plano no fim de turno
// e no fim da sessão (agentcore.Ingester). A linha token_count do turno é
// gravada antes do gancho Stop, então não há releituras agendadas.
func (a *Adapter) Ingest(sess domain.Session, ev agentcore.Event) {
	a.readPlanAsync(sess, planPath(sess, ev), ev.Kind == agentcore.Ended)
}

// readPlanAsync lê as janelas em segundo plano; depois do Wait (banco
// fechando) não faz nada. ended: a sessão acabou e a trava dela sai depois
// da leitura.
func (a *Adapter) readPlanAsync(sess domain.Session, path string, ended bool) {
	if a.st == nil {
		return
	}
	if path == "" {
		if ended {
			a.planRead.Delete(sess.ID)
		}
		return
	}
	now := a.now()
	a.goBackground(func() {
		changed, err := a.readPlanLocked(sess, path, now, ended)
		if err != nil {
			log.Printf("hook codex: janelas do plano da sessão %s: %v", sess.ID, err)
		}
		if changed && a.publish != nil {
			a.publish("plan")
		}
	})
}

// readPlanLocked serializa a leitura por sessão; pânico vai para o log. Com
// ended, a trava da sessão sai do mapa ainda presa, depois da leitura.
func (a *Adapter) readPlanLocked(sess domain.Session, path string, now time.Time, ended bool) (changed bool, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("hook codex: pânico ao ler as janelas do plano da sessão %s: %v\n%s", sess.ID, r, debug.Stack())
			changed, err = false, nil
		}
	}()
	mu, _ := a.planRead.LoadOrStore(sess.ID, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	defer mu.(*sync.Mutex).Unlock()
	if ended {
		// Uma leitura de TurnEnd atrasada pode recriar a entrada logo depois;
		// fica uma trava pequena órfã até o daemon reiniciar (aceito).
		defer a.planRead.Delete(sess.ID)
	}
	return a.readPlan(sess, path, now)
}

// readPlan lê o trecho novo do histórico e grava a última leitura das janelas.
// O cursor é o offset de uso do arquivo (FileOffset/SetFileOffset, coluna
// offset de transcript_offsets): o tool_offset e os turnos de contexto, que
// são do Observe, não são tocados. Arquivo menor que o offset (trocado ou
// truncado) é relido do começo. Se a gravação falhar, o offset não avança.
func (a *Adapter) readPlan(sess domain.Session, path string, now time.Time) (bool, error) {
	off, err := a.st.FileOffset(sess.ID, path)
	if err != nil {
		return false, err
	}
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return false, err
	}
	if off > info.Size() {
		off = 0
	}
	if off == info.Size() {
		return false, nil
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return false, err
	}
	rd, found, consumed := parsePlan(f)
	changed := false
	if found {
		rd.SessionID = sess.ID
		if rd.At.IsZero() {
			rd.At = now
		}
		if changed, err = a.st.RecordPlanLimits(rd); err != nil {
			return false, err
		}
	}
	if consumed > 0 {
		if err := a.st.SetFileOffset(sess.ID, path, off+consumed); err != nil {
			return changed, err
		}
	}
	return changed, nil
}
