package agy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os/exec"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

const (
	quotaTimeout  = 15 * time.Second
	quotaCooldown = 30 * time.Second
)

// QuotaGroup representa um grupo de cota retornado por `agy usage --json`
// (ex.: "Gemini Models", "Claude and GPT models").
type QuotaGroup struct {
	Name     string
	FiveHour *domain.PlanWindow
	SevenDay *domain.PlanWindow
}

// ParseUsageJSON interpreta a saída de `agy usage --json` e devolve os grupos
// de cota com percentuais usados (0–100) e horário de reinício.
// `reset_time` na época Unix (1970-01-01T00:00:00Z) significa janela ainda não
// iniciada e vira ResetsAt = nil.
func ParseUsageJSON(raw []byte) ([]QuotaGroup, error) {
	var resp struct {
		Status  string `json:"status"`
		Command struct {
			Name string `json:"name"`
			Data struct {
				Groups []struct {
					Name    string `json:"name"`
					Buckets []struct {
						ID                string   `json:"id"`
						Window            string   `json:"window"`
						RemainingFraction *float64 `json:"remaining_fraction"`
						ResetTime         string   `json:"reset_time"`
					} `json:"buckets"`
				} `json:"groups"`
			} `json:"data"`
		} `json:"command"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("JSON de agy usage inválido: %w", err)
	}
	if resp.Status != "" && resp.Status != "SUCCESS" {
		return nil, fmt.Errorf("agy usage retornou status %q", resp.Status)
	}
	var out []QuotaGroup
	for _, g := range resp.Command.Data.Groups {
		name := strings.TrimSpace(g.Name)
		if name == "" {
			continue
		}
		var qg QuotaGroup
		qg.Name = name
		for _, b := range g.Buckets {
			if b.RemainingFraction == nil {
				continue
			}
			rem := *b.RemainingFraction
			if math.IsNaN(rem) || math.IsInf(rem, 0) {
				continue
			}
			used := math.Max(0, math.Min(100, (1-rem)*100))
			// Arredonda para 2 casas decimais para evitar ruído binário no banco.
			used = math.Round(used*100) / 100
			w := &domain.PlanWindow{UsedPct: used}
			if b.ResetTime != "" {
				if t, err := time.Parse(time.RFC3339, b.ResetTime); err == nil && t.Year() > 1970 {
					u := t.UTC()
					w.ResetsAt = &u
				}
			}
			switch strings.ToLower(strings.TrimSpace(b.Window)) {
			case "5h", "five_hour":
				qg.FiveHour = w
			case "weekly", "7d", "seven_day":
				qg.SevenDay = w
			}
		}
		if qg.FiveHour != nil || qg.SevenDay != nil {
			out = append(out, qg)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("agy usage não retornou nenhum grupo de cota")
	}
	return out, nil
}

func execUsageJSON(ctx context.Context, bin string) ([]byte, error) {
	cctx, cancel := context.WithTimeout(ctx, quotaTimeout)
	defer cancel()
	return exec.CommandContext(cctx, bin, "usage", "--json").Output()
}

// FetchQuota executa `agy usage --json`, grava as leituras por grupo em
// plan_limits e publica "plan" quando algo muda. Devolve (false, nil) quando o
// binário `agy` não está instalado.
func (a *Adapter) FetchQuota(ctx context.Context) (bool, error) {
	if a.st == nil {
		return false, nil
	}
	a.quotaMu.Lock()
	defer a.quotaMu.Unlock()

	runner := a.runUsage
	bin := ""
	if runner == nil {
		bin = a.Binary()
		if bin == "" {
			return false, nil
		}
		runner = execUsageJSON
	}
	raw, err := runner(ctx, bin)
	if err != nil {
		return false, err
	}
	groups, err := ParseUsageJSON(raw)
	if err != nil {
		return false, err
	}
	now := a.now()
	a.lastQuotaAt = now
	anyChanged := false
	for _, g := range groups {
		changed, err := a.st.RecordPlanLimits(domain.PlanReading{
			Agent:    "agy",
			Group:    g.Name,
			At:       now,
			FiveHour: g.FiveHour,
			SevenDay: g.SevenDay,
		})
		if err != nil {
			return anyChanged, err
		}
		if changed {
			anyChanged = true
		}
	}
	if anyChanged && a.publish != nil {
		a.publish("plan")
	}
	return anyChanged, nil
}

// TriggerQuotaRefresh agenda uma coleta de cota em segundo plano se o poller
// estiver ativo e o cooldown desde a última leitura já tiver passado. Nunca
// bloqueia o hook.
func (a *Adapter) TriggerQuotaRefresh() {
	if a.st == nil {
		return
	}
	a.quotaMu.Lock()
	if !a.quotaActive || (!a.lastQuotaAt.IsZero() && a.now().Sub(a.lastQuotaAt) < quotaCooldown) {
		a.quotaMu.Unlock()
		return
	}
	a.quotaMu.Unlock()

	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), quotaTimeout)
		defer cancel()
		select {
		case <-a.quit:
			return
		default:
		}
		if _, err := a.FetchQuota(ctx); err != nil {
			log.Printf("agy quota: %v", err)
		}
	}()
}

// RunQuotaPoller coleta a cota do Antigravity na partida e a cada `interval`
// até ctx ser cancelado.
func (a *Adapter) RunQuotaPoller(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	a.quotaMu.Lock()
	a.quotaActive = true
	a.quotaMu.Unlock()
	defer func() {
		a.quotaMu.Lock()
		a.quotaActive = false
		a.quotaMu.Unlock()
	}()
	if _, err := a.FetchQuota(ctx); err != nil && ctx.Err() == nil {
		log.Printf("agy quota inicial: %v", err)
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if _, err := a.FetchQuota(ctx); err != nil && ctx.Err() == nil {
				log.Printf("agy quota: %v", err)
			}
		}
	}
}
