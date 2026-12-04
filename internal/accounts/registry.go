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

// ProjectRef é o que o cadastro precisa de um projeto.
type ProjectRef struct {
	ID       int64
	ParentID *int64
	Path     string
}

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

var (
	ErrName       = errors.New("nome inválido: use letras minúsculas, números e hífen (até 32)")
	ErrExists     = errors.New("já existe uma conta com esse nome ou essa pasta")
	ErrNoDefault  = errors.New("dê um nome à conta atual do ~/.claude antes de adicionar outra")
	ErrInUse      = errors.New("a conta está ligada a projetos; troque a conta deles antes de remover")
	ErrNotFound   = errors.New("conta não encontrada")
	ErrDefaultDir = errors.New("essa pasta é a da conta padrão (~/.claude)")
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
	if filepath.Clean(a.ConfigDir) == filepath.Clean(defaultDir) {
		return ErrDefaultDir
	}
	if a.Name == r.DefaultName {
		return ErrExists
	}
	for _, o := range r.Accounts {
		if o.Name == a.Name || filepath.Clean(o.ConfigDir) == filepath.Clean(a.ConfigDir) {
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
// mais próximo, senão a padrão.
func (r Registry) Effective(id int64, byID map[int64]ProjectRef) string {
	seen := map[int64]bool{}
	for cur := id; !seen[cur]; {
		seen[cur] = true
		if n, ok := r.Projects[strconv.FormatInt(cur, 10)]; ok {
			if _, found := r.Find(n); found {
				return n
			}
		}
		p, ok := byID[cur]
		if !ok || p.ParentID == nil {
			break
		}
		cur = *p.ParentID
	}
	return r.DefaultName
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
// mais rasa.
func WriteMap(path string, entries []MapEntry) error {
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
