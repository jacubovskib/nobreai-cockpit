package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

var (
	// ErrCompanyName indica nome de empresa vazio ou inválido.
	ErrCompanyName = errors.New("nome do espaço obrigatório")
	// ErrCompanyExists indica duplicidade de nome (case-insensitive).
	ErrCompanyExists = errors.New("já existe um espaço com esse nome")
	// ErrCompanyHasProjects indica tentativa de remover espaço com projetos ligados.
	ErrCompanyHasProjects = errors.New("o espaço ainda tem projetos; mova ou desligue-os antes de remover")
)

func encodeProviders(in []string) (string, error) {
	if len(in) == 0 {
		return "", nil
	}
	seen := make(map[string]bool, len(in))
	clean := make([]string, 0, len(in))
	for _, p := range in {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		clean = append(clean, p)
	}
	if len(clean) == 0 {
		return "", nil
	}
	b, err := json.Marshal(clean)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func decodeProviders(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

// normalizeAccounts devolve a lista de contas limpa (sem vazios nem repetidas) e a conta principal.
// Sem lista, a conta legada vira uma lista de um.
func normalizeAccounts(list []string, legacy string) ([]string, string) {
	if len(list) == 0 && strings.TrimSpace(legacy) != "" {
		list = []string{legacy}
	}
	seen := make(map[string]bool, len(list))
	out := make([]string, 0, len(list))
	for _, a := range list {
		a = strings.TrimSpace(a)
		if a == "" || seen[a] {
			continue
		}
		seen[a] = true
		out = append(out, a)
	}
	first := ""
	if len(out) > 0 {
		first = out[0]
	}
	return out, first
}

func encodeAccounts(list []string) (string, error) {
	b, err := json.Marshal(list)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func scanCompany(sc interface{ Scan(...any) error }) (domain.Company, error) {
	var c domain.Company
	var providersRaw, accountsRaw, created string
	if err := sc.Scan(&c.ID, &c.Name, &c.Color, &providersRaw, &c.ClaudeAccount, &accountsRaw, &created); err != nil {
		return c, err
	}
	c.AllowedProviders = decodeProviders(providersRaw)
	c.ClaudeAccounts, c.ClaudeAccount = normalizeAccounts(decodeProviders(accountsRaw), c.ClaudeAccount)
	if t, err := time.Parse(time.RFC3339Nano, created); err == nil {
		c.CreatedAt = t
	}
	return c, nil
}

func checkCompanyExistsTx(q querier, id int64) error {
	var ok int
	err := q.QueryRow(`SELECT 1 FROM companies WHERE id=?`, id).Scan(&ok)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func isUniqueErr(err error) bool {
	return err != nil && strings.Contains(strings.ToUpper(err.Error()), "UNIQUE")
}

// ListCompanies lista todas as empresas por id (a inicial Pessoal vem primeiro).
func (s *Store) ListCompanies() ([]domain.Company, error) {
	rows, err := s.DB.Query(`SELECT id, name, color, allowed_providers, claude_account, claude_accounts, created_at FROM companies ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Company{}
	for rows.Next() {
		c, err := scanCompany(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetCompany devolve a empresa pelo id.
func (s *Store) GetCompany(id int64) (domain.Company, error) {
	c, err := scanCompany(s.DB.QueryRow(`SELECT id, name, color, allowed_providers, claude_account, claude_accounts, created_at FROM companies WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

// CreateCompany cadastra uma empresa.
func (s *Store) CreateCompany(c domain.Company) (domain.Company, error) {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		return domain.Company{}, ErrCompanyName
	}
	c.Color = strings.TrimSpace(c.Color)
	c.ClaudeAccounts, c.ClaudeAccount = normalizeAccounts(c.ClaudeAccounts, c.ClaudeAccount)
	raw, err := encodeProviders(c.AllowedProviders)
	if err != nil {
		return domain.Company{}, err
	}
	accRaw, err := encodeAccounts(c.ClaudeAccounts)
	if err != nil {
		return domain.Company{}, err
	}
	now := fmtTime(time.Now())
	res, err := s.DB.Exec(`INSERT INTO companies(name, color, allowed_providers, claude_account, claude_accounts, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		c.Name, c.Color, raw, c.ClaudeAccount, accRaw, now)
	if err != nil {
		if isUniqueErr(err) {
			return domain.Company{}, ErrCompanyExists
		}
		return domain.Company{}, fmt.Errorf("criar empresa: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return domain.Company{}, err
	}
	return s.GetCompany(id)
}

// UpdateCompany atualiza nome, cor, providers permitidos e conta do Claude da empresa.
func (s *Store) UpdateCompany(c domain.Company) (domain.Company, error) {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		return domain.Company{}, ErrCompanyName
	}
	c.Color = strings.TrimSpace(c.Color)
	c.ClaudeAccounts, c.ClaudeAccount = normalizeAccounts(c.ClaudeAccounts, c.ClaudeAccount)
	raw, err := encodeProviders(c.AllowedProviders)
	if err != nil {
		return domain.Company{}, err
	}
	accRaw, err := encodeAccounts(c.ClaudeAccounts)
	if err != nil {
		return domain.Company{}, err
	}
	res, err := s.DB.Exec(`UPDATE companies SET name=?, color=?, allowed_providers=?, claude_account=?, claude_accounts=? WHERE id=?`,
		c.Name, c.Color, raw, c.ClaudeAccount, accRaw, c.ID)
	if err != nil {
		if isUniqueErr(err) {
			return domain.Company{}, ErrCompanyExists
		}
		return domain.Company{}, fmt.Errorf("atualizar empresa: %w", err)
	}
	if err := requireAffected(res); err != nil {
		return domain.Company{}, err
	}
	return s.GetCompany(c.ID)
}

// DeleteCompany remove a empresa; recusa se ainda houver projetos ligados.
func (s *Store) DeleteCompany(id int64) error {
	var n int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM projects WHERE company_id=?`, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrCompanyHasProjects
	}
	res, err := s.DB.Exec(`DELETE FROM companies WHERE id=?`, id)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// DeleteCompanyWithProjects remove o espaço (empresa) e, na mesma transação,
// desvincula os projetos (moveTo == nil) ou move-os para outro espaço (moveTo != nil).
func (s *Store) DeleteCompanyWithProjects(id int64, moveTo *int64) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := checkCompanyExistsTx(tx, id); err != nil {
		return err
	}
	if moveTo != nil {
		if *moveTo == id {
			return ErrCompanyName
		}
		if err := checkCompanyExistsTx(tx, *moveTo); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`UPDATE projects SET company_id=? WHERE company_id=?`, moveTo, id); err != nil {
		return err
	}
	res, err := tx.Exec(`DELETE FROM companies WHERE id=?`, id)
	if err != nil {
		return err
	}
	if err := requireAffected(res); err != nil {
		return err
	}
	return tx.Commit()
}

// SetProjectCompany liga o projeto raiz (e todos os seus sub-projetos) à empresa
// companyID (nil = sem empresa). Recusa em sub-projetos: eles seguem o pai.
func (s *Store) SetProjectCompany(projectID int64, companyID *int64) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	cur, err := getProjectTx(tx, projectID)
	if err != nil {
		return err
	}
	if cur.ParentID != nil {
		return familyErr("o espaço de um sub-projeto segue o do projeto principal")
	}
	if companyID != nil {
		if err := checkCompanyExistsTx(tx, *companyID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`UPDATE projects SET company_id=? WHERE id=? OR parent_id=?`, companyID, projectID, projectID); err != nil {
		return err
	}
	return tx.Commit()
}

// CompanyProjectIDs devolve todos os ids de projetos ligados à empresa companyID
// (ou sem empresa quando companyID é nil).
func (s *Store) CompanyProjectIDs(companyID *int64) ([]int64, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if companyID == nil {
		rows, err = s.DB.Query(`SELECT id FROM projects WHERE company_id IS NULL ORDER BY id`)
	} else {
		rows, err = s.DB.Query(`SELECT id FROM projects WHERE company_id=? ORDER BY id`, *companyID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ApplyClaudeAssignments grava, numa transação, a lista de contas do Claude de
// cada empresa do mapa (e a principal, a primeira da lista ou "") e a chave
// kvKey da tabela chave → valor. Se qualquer passo falhar, nada muda.
func (s *Store) ApplyClaudeAssignments(lists map[int64][]string, kvKey string, kvValue any) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for id, list := range lists {
		list, first := normalizeAccounts(list, "")
		accRaw, err := encodeAccounts(list)
		if err != nil {
			return err
		}
		res, err := tx.Exec(`UPDATE companies SET claude_account=?, claude_accounts=? WHERE id=?`, first, accRaw, id)
		if err != nil {
			return fmt.Errorf("atualizar empresa: %w", err)
		}
		if err := requireAffected(res); err != nil {
			return err
		}
	}
	b, err := json.Marshal(kvValue)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO settings(key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, kvKey, string(b)); err != nil {
		return err
	}
	return tx.Commit()
}
