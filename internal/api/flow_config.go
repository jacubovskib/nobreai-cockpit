package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/orchestrator"
	"github.com/nobretech/nobreai-cockpit/internal/orchestrator/runner"
)

type signer struct {
	Name string `json:"name"`
	Role string `json:"role"`
	Hash string `json:"sha256"`
}
type pilot struct {
	Checks   []orchestrator.Check `json:"checks,omitempty"`
	Routes   []runner.Binding     `json:"routes,omitempty"`
	Project  string               `json:"project"`
	Endpoint string               `json:"endpoint"`
	Model    string               `json:"model"`
	Files    runner.Scope         `json:"files"`
	Signers  []signer             `json:"signers"`
}

func (cfg pilot) authenticate(header string) (signer, bool) {
	key, ok := strings.CutPrefix(header, "Bearer ")
	if !ok || len(key) < 32 {
		return signer{}, false
	}
	digest := sha256.Sum256([]byte(key))
	for _, s := range cfg.Signers {
		expected, e := hex.DecodeString(s.Hash)
		if e == nil && subtle.ConstantTimeCompare(expected, digest[:]) == 1 {
			return s, true
		}
	}
	return signer{}, false
}

// Configuração exclusivamente no diretório de dados do daemon, fora do código do projeto.
func (s *server) pilot(p domain.Project) (pilot, bool) {
	var cfg pilot
	if s.deps.DataDir == "" || p.IsGroup() || p.Path == "" {
		return cfg, false
	}
	data, e := os.ReadFile(filepath.Join(s.deps.DataDir, "orchestration", fmt.Sprintf("%d.json", p.ID)))
	if e != nil || json.Unmarshal(data, &cfg) != nil || cfg.Project != p.Path || !cfg.Files.Valid() || !runner.ValidChecks(cfg.Files, cfg.Checks) {
		return cfg, false
	}
	link, e := s.st.TeamLinkFor(p.ID)
	if e != nil || link != nil {
		return cfg, false
	}
	if len(cfg.Routes) == 0 {
		u, e := url.Parse(cfg.Endpoint)
		if e != nil || u.Scheme != "http" || !net.ParseIP(u.Hostname()).IsLoopback() || u.Path != "/v1/chat/completions" {
			return cfg, false
		}
		cfg.Routes = []runner.Binding{{Provider: "litellm", Endpoint: cfg.Endpoint, Model: cfg.Model}}
	}
	ids := map[string]bool{}
	for _, r := range cfg.Routes {
		if !r.Valid() || ids[r.Key()] {
			return cfg, false
		}
		ids[r.Key()] = true
	}
	seen := map[string]bool{}
	for _, a := range cfg.Signers {
		digest, e := hex.DecodeString(a.Hash)
		if a.Name == "" || len(digest) != 32 || e != nil || seen[string(digest)] {
			return cfg, false
		}
		seen[string(digest)] = true
		switch a.Role {
		case "Negócio", "Produto", "Tecnologia":
		default:
			return cfg, false
		}
	}
	return cfg, true
}
func (cfg pilot) policyHash() string {
	cfg.Signers = nil // autenticação e revogações sempre usam a lista atual.
	b, _ := json.Marshal(cfg)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
func (cfg pilot) available(input orchestrator.Input, plan orchestrator.Plan) bool {
	if input.Scenario != "" || input.Budget <= 0 || input.Budget > 100000000 || plan.OverBudget || len(input.Base) < 40 || input.Policy != cfg.policyHash() {
		return false
	}
	roles := map[string]bool{}
	for _, a := range cfg.Signers {
		roles[a.Role] = true
	}
	for _, step := range plan.Steps {
		price := input.Prices[step.Model]
		if len(step.Candidates) == 0 || price.InputPerM <= 0 || price.OutputPerM <= 0 {
			return false
		}
		for _, gate := range step.Gates {
			if !roles[gate] {
				return false
			}
		}
		if step.ID == "back" || step.ID == "front" {
			found := false
			for _, area := range cfg.Files {
				if area == step.ID {
					found = true
				}
			}
			if !found {
				return false
			}
		}
	}
	return true
}

func (cfg pilot) route(r domain.PersonaRoute) (runner.Binding, bool) {
	for _, b := range cfg.Routes {
		if b.Matches(r) {
			return b, true
		}
	}
	return runner.Binding{}, false
}
