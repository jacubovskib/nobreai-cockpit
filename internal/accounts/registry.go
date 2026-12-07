package accounts

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// RegistryKey é a chave do cadastro de contas na tabela chave → valor do
// store (sem migração: as contas são locais e pequenas).
const RegistryKey = "claude_accounts"

// Account é uma conta do Claude além da padrão: um nome e a pasta de
// configuração dela.
type Account struct {
	Name      string    `json:"name"`
	ConfigDir string    `json:"config_dir"`
	CreatedAt time.Time `json:"created_at"`
}

// Registry é o cadastro feito pela tela. DefaultName é o nome da conta do
// ~/.claude ("" = ainda nada cadastrado); Projects liga o id do projeto ao
// nome da conta (ausente = herda do pai; o nome da padrão fixa a padrão).
type Registry struct {
	DefaultName string            `json:"default_name"`
	Accounts    []Account         `json:"accounts"`
	Projects    map[string]string `json:"projects"`
}

// ProjectRef é o que o cadastro precisa de um projeto. CompanyAccount é a conta
// ativa da empresa do projeto ("" = sem conta específica na empresa) e
// CompanyAccounts, a lista inteira de contas da empresa.
type ProjectRef struct {
	ID              int64
	ParentID        *int64
	Path            string
	CompanyAccount  string
	CompanyAccounts []string
}

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

var (
	ErrName       = errors.New("nome inválido: use letras minúsculas, números e hífen (até 32)")
	ErrExists     = errors.New("já existe uma conta com esse nome, ou a pasta é a de outra conta (ou fica dentro dela)")
	ErrNoDefault  = errors.New("dê um nome à conta atual do ~/.claude antes de adicionar outra")
	ErrInUse      = errors.New("a conta está ligada a projetos; troque a conta deles antes de remover")
	ErrNotFound   = errors.New("conta não encontrada")
	ErrDefaultDir = errors.New("a pasta não pode ser a da conta padrão (~/.claude), nem ficar dentro dela ou contê-la")
)

// Managed diz se a tela já cadastrou contas (o contas.map passa a ser do
// Cockpit).
func (r Registry) Managed() bool { return r.DefaultName != "" }

// Find devolve a conta pelo nome (a padrão vem com ConfigDir vazio).
func (r Registry) Find(name string) (Account, bool) {
	if name != "" && name == r.DefaultName {
		return Account{Name: name}, true
	}
	for _, a := range r.Accounts {
		if a.Name == name {
			return a, true
		}
	}
	return Account{}, false
}

// SameDir diz se a e b apontam para a mesma pasta, resolvendo links simbólicos
// da parte do caminho que existe.
func SameDir(a, b string) bool {
	return resolveExisting(a) == resolveExisting(b)
}

// FindByDir devolve a conta cuja pasta corresponde a dir (vazio ou igual a
// defaultDir = conta padrão, devolvida com ConfigDir vazio).
func (r Registry) FindByDir(dir, defaultDir string) (Account, bool) {
	if dir == "" || (defaultDir != "" && SameDir(dir, defaultDir)) {
		if r.DefaultName == "" {
			return Account{}, false
		}
		return Account{Name: r.DefaultName}, true
	}
	for _, a := range r.Accounts {
		if a.ConfigDir != "" && SameDir(dir, a.ConfigDir) {
			return a, true
		}
	}
	return Account{}, false
}

// SetDefault dá nome à conta do ~/.claude (só na primeira vez).
func (r *Registry) SetDefault(name string) error {
	if !nameRe.MatchString(name) {
		return ErrName
	}
	if r.DefaultName != "" {
		return nil
	}
	r.DefaultName = name
	return nil
}

// Add cadastra a conta; dir já vem absoluto e limpo. defaultDir é o ~/.claude.
func (r *Registry) Add(a Account, defaultDir string) error {
	if r.DefaultName == "" {
		return ErrNoDefault
	}
	if !nameRe.MatchString(a.Name) {
		return ErrName
	}
	if Overlaps(a.ConfigDir, defaultDir) {
		return ErrDefaultDir
	}
	if a.Name == r.DefaultName {
		return ErrExists
	}
	for _, o := range r.Accounts {
		if o.Name == a.Name || Overlaps(o.ConfigDir, a.ConfigDir) {
			return ErrExists
		}
	}
	r.Accounts = append(r.Accounts, a)
	return nil
}

// Remove tira a conta do cadastro (a pasta fica); recusa se algum projeto a
// usa. A padrão não sai.
func (r *Registry) Remove(name string) (Account, error) {
	for _, acc := range r.Projects {
		if acc == name {
			return Account{}, ErrInUse
		}
	}
	for i, a := range r.Accounts {
		if a.Name == name {
			r.Accounts = append(r.Accounts[:i], r.Accounts[i+1:]...)
			return a, nil
		}
	}
	return Account{}, ErrNotFound
}

// Prune desliga os projetos que não existem mais (apagados); diz se mudou.
func (r *Registry) Prune(existing map[int64]bool) bool {
	changed := false
	for k := range r.Projects {
		id, err := strconv.ParseInt(k, 10, 64)
		if err != nil || !existing[id] {
			delete(r.Projects, k)
			changed = true
		}
	}
	return changed
}

// Overlaps diz se as pastas a e b são a mesma ou uma está dentro da outra,
// depois de resolver links simbólicos (até onde o caminho existe).
func Overlaps(a, b string) bool {
	a, b = resolveExisting(a), resolveExisting(b)
	return underDir(a, b) || underDir(b, a)
}

// resolveExisting resolve links simbólicos da parte do caminho que existe.
func resolveExisting(p string) string {
	p = filepath.Clean(p)
	rest := ""
	for cur := p; ; cur = filepath.Dir(cur) {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(r, rest)
		}
		if cur == filepath.Dir(cur) {
			return p
		}
		rest = filepath.Join(filepath.Base(cur), rest)
	}
}

// Link liga o projeto à conta ("" = herdar).
func (r *Registry) Link(projectID int64, name string) error {
	if name != "" {
		if _, ok := r.Find(name); !ok {
			return ErrNotFound
		}
	}
	if r.Projects == nil {
		r.Projects = map[string]string{}
	}
	key := strconv.FormatInt(projectID, 10)
	if name == "" {
		delete(r.Projects, key)
	} else {
		r.Projects[key] = name
	}
	return nil
}

// Effective é o nome da conta que vale para o projeto: a dele, senão a do pai
// mais próximo, senão a da empresa do projeto, senão a padrão.
func (r Registry) Effective(id int64, byID map[int64]ProjectRef) string {
	name, _ := r.EffectiveFrom(id, byID)
	return name
}

// EffectiveFrom é Effective e diz se a conta veio da empresa (e não de uma
// ligação própria do projeto ou de um ancestral, nem da padrão).
func (r Registry) EffectiveFrom(id int64, byID map[int64]ProjectRef) (name string, fromCompany bool) {
	seen := map[int64]bool{}
	companyAcc := ""
	for cur := id; !seen[cur]; {
		seen[cur] = true
		if n, ok := r.Projects[strconv.FormatInt(cur, 10)]; ok {
			if _, found := r.Find(n); found {
				return n, false
			}
		}
		p, ok := byID[cur]
		if !ok {
			break
		}
		if companyAcc == "" && p.CompanyAccount != "" {
			companyAcc = p.CompanyAccount
		}
		if p.ParentID == nil {
			break
		}
		cur = *p.ParentID
	}
	if companyAcc != "" {
		if _, found := r.Find(companyAcc); found {
			return companyAcc, true
		}
	}
	return r.DefaultName, false
}

// CompanyAccountsOf é a lista de contas da empresa que vale para o projeto (a
// do projeto mais próximo, subindo pelos pais, que tem conta de empresa).
func CompanyAccountsOf(id int64, byID map[int64]ProjectRef) []string {
	seen := map[int64]bool{}
	for cur := id; !seen[cur]; {
		seen[cur] = true
		p, ok := byID[cur]
		if !ok {
			break
		}
		if p.CompanyAccount != "" {
			return p.CompanyAccounts
		}
		if p.ParentID == nil {
			break
		}
		cur = *p.ParentID
	}
	return nil
}

// Entries monta o contas.map: uma entrada por projeto com pasta, com a pasta
// da conta efetiva (vazia na padrão).
func (r Registry) Entries(projects []ProjectRef) []MapEntry {
	byID := make(map[int64]ProjectRef, len(projects))
	for _, p := range projects {
		byID[p.ID] = p
	}
	var out []MapEntry
	for _, p := range projects {
		if p.Path == "" {
			continue
		}
		a, _ := r.Find(r.Effective(p.ID, byID))
		out = append(out, MapEntry{ProjectDir: filepath.Clean(p.Path), ConfigDir: a.ConfigDir})
	}
	return out
}

const mapHeader = "# Gerado pelo NobreAI Cockpit (Configuração › Contas do Claude). Edite pela tela:\n# mudanças feitas aqui à mão são substituídas na próxima alteração.\n"

// WriteMap grava o mapa (0600, escrita atômica), da pasta mais funda para a
// mais rasa. Um mapa escrito à mão (sem o cabeçalho) vai antes para
// <mapa>.manual-<data>.bak.
func WriteMap(path string, entries []MapEntry) error {
	if old, err := os.ReadFile(path); err == nil && !strings.HasPrefix(string(old), mapHeader) {
		bak := path + ".manual-" + time.Now().Format("20060102-150405") + ".bak"
		if err := os.WriteFile(bak, old, 0o600); err != nil {
			return err
		}
	}
	sorted := append([]MapEntry(nil), entries...)
	sort.SliceStable(sorted, func(i, j int) bool { return len(sorted[i].ProjectDir) > len(sorted[j].ProjectDir) })
	var b strings.Builder
	b.WriteString(mapHeader)
	for _, e := range sorted {
		fmt.Fprintf(&b, "%s\t%s\n", e.ProjectDir, e.ConfigDir)
	}
	return writeAtomic(path, []byte(b.String()), 0o600)
}

// writeAtomic grava num temporário ao lado e renomeia.
func writeAtomic(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
