package api

import (
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/gitinfo"
)

const sharedMemoryKVKey = "claude_shared_memory"

type sharedMemoryEntry struct {
	ProjectID int64             `json:"project_id"`
	Accounts  []string          `json:"accounts"`
	Dirs      map[string]string `json:"dirs,omitempty"`
}

var memShareMu sync.Mutex

func (s *server) configDirForAccount(reg accounts.Registry, name string) string {
	if name == "" {
		return ""
	}
	if name == reg.DefaultName {
		return s.defaultConfigDir()
	}
	if acc, ok := reg.Find(name); ok {
		return acc.ConfigDir
	}
	return ""
}

// shareMemory compartilha a pasta de memória do projeto (pelo repositório
// principal) entre as contas que já participaram de trocas nele, incluindo from
// e to. Nunca impede a troca: em erro ou sem DataDir devolve aviso.
func (s *server) shareMemory(projectID int64, cwd, from, to string) string {
	if s.deps.DataDir == "" {
		return "Memória do projeto não compartilhada (pasta de dados não configurada)."
	}
	mainDir := cwd
	if wr, ok := s.deps.Git.(gitinfo.WorktreeReader); ok && cwd != "" {
		if loc := wr.Locate(cwd); loc.Main != "" {
			mainDir = loc.Main
		}
	}
	slug, ok := accounts.ProjectSlug(mainDir)
	if !ok {
		return "Memória do projeto não compartilhada (caminho do projeto inválido ou longo demais)."
	}

	memShareMu.Lock()
	defer memShareMu.Unlock()

	reg, err := s.loadRegistry()
	if err != nil || !reg.Managed() {
		return "Memória do projeto não compartilhada (cadastro de contas indisponível)."
	}

	all := make(map[string]sharedMemoryEntry)
	if _, err := s.st.GetKV(sharedMemoryKVKey, &all); err != nil {
		return "Não consegui ler o estado da memória compartilhada: " + err.Error()
	}

	entry := all[slug]
	if projectID > 0 {
		entry.ProjectID = projectID
	}
	if entry.Dirs == nil {
		entry.Dirs = make(map[string]string)
	}
	for _, acc := range []string{from, to} {
		if acc != "" && !slices.Contains(entry.Accounts, acc) {
			entry.Accounts = append(entry.Accounts, acc)
		}
	}

	members := make([]accounts.MemoryDir, 0, len(entry.Accounts))
	for _, acc := range entry.Accounts {
		cfg := s.configDirForAccount(reg, acc)
		if cfg == "" {
			continue
		}
		dir := filepath.Join(cfg, "projects", slug, "memory")
		entry.Dirs[acc] = dir
		members = append(members, accounts.MemoryDir{Account: acc, Dir: dir})
	}
	if len(members) == 0 {
		return ""
	}

	canonical := filepath.Join(s.deps.DataDir, "memoria-contas", slug)
	backupDir := filepath.Join(s.deps.DataDir, "memoria-contas", "backup", slug)

	rep, err := accounts.ShareMemory(canonical, backupDir, members, os.Symlink, s.now())
	if err != nil {
		return "Não consegui compartilhar a memória do projeto: " + err.Error()
	}

	all[slug] = entry
	if err := s.st.PutKV(sharedMemoryKVKey, all); err != nil {
		log.Printf("memória compartilhada: gravar KV: %v", err)
	}

	if len(rep.Skipped) > 0 {
		return "A pasta de memória de " + strings.Join(rep.Skipped, ", ") + " já aponta para outro lugar e não foi alterada."
	}
	return ""
}

// pruneSharedMemory solta (troca a ligação simbólica por cópia) toda conta que
// não está mais na lista da empresa do projeto ou saiu do cadastro.
func (s *server) pruneSharedMemory() {
	if s.deps.DataDir == "" {
		return
	}
	memShareMu.Lock()
	defer memShareMu.Unlock()

	all := make(map[string]sharedMemoryEntry)
	if ok, err := s.st.GetKV(sharedMemoryKVKey, &all); err != nil || !ok || len(all) == 0 {
		return
	}

	reg, err := s.loadRegistry()
	if err != nil {
		return
	}
	ps, err := s.st.ListProjects()
	if err != nil {
		return
	}
	refs := s.projectAccountRefs(ps)
	byID := make(map[int64]accounts.ProjectRef, len(refs))
	for _, r := range refs {
		byID[r.ID] = r
	}

	changed := false
	for slug, entry := range all {
		canonical := filepath.Join(s.deps.DataDir, "memoria-contas", slug)
		var allowed []string
		if entry.ProjectID > 0 {
			allowed = accounts.CompanyAccountsOf(entry.ProjectID, byID)
		}

		kept := make([]string, 0, len(entry.Accounts))
		for _, acc := range entry.Accounts {
			inReg := reg.Managed() && s.configDirForAccount(reg, acc) != ""
			inCompany := entry.ProjectID == 0 || slices.Contains(allowed, acc)
			if inReg && inCompany {
				kept = append(kept, acc)
				continue
			}

			dir := entry.Dirs[acc]
			if dir == "" {
				if cfg := s.configDirForAccount(reg, acc); cfg != "" {
					dir = filepath.Join(cfg, "projects", slug, "memory")
				}
			}
			if dir != "" {
				if err := accounts.DetachMemory(canonical, dir); err != nil {
					log.Printf("memória compartilhada: soltar %s (%s): %v", acc, slug, err)
					kept = append(kept, acc)
					continue
				}
			}
			delete(entry.Dirs, acc)
			changed = true
		}

		if len(kept) == 0 {
			delete(all, slug)
			changed = true
		} else if len(kept) != len(entry.Accounts) {
			entry.Accounts = kept
			all[slug] = entry
		}
	}

	if changed {
		if err := s.st.PutKV(sharedMemoryKVKey, all); err != nil {
			log.Printf("memória compartilhada: atualizar KV: %v", err)
		}
	}
}
