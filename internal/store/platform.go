package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// ErrDuplicate indica que já existe uma conta com o mesmo provider e nome.
var ErrDuplicate = errors.New("já existe uma conta com esse nome")

const platformCols = `id, provider, name, login, hint, storage, checked_at, check_error, created_at`

func scanPlatformAccount(r rowScanner) (domain.PlatformAccount, error) {
	var a domain.PlatformAccount
	var checked sql.NullString
	var created string
	if err := r.Scan(&a.ID, &a.Provider, &a.Name, &a.Login, &a.Hint, &a.Storage, &checked, &a.CheckError, &created); err != nil {
		return a, err
	}
	if checked.Valid && checked.String != "" {
		t, err := time.Parse(time.RFC3339Nano, checked.String)
		if err != nil {
			return a, err
		}
		a.CheckedAt = &t
	}
	t, err := time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return a, err
	}
	a.CreatedAt = t
	a.Companies = []int64{}
	a.Projects = []int64{}
	return a, nil
}

// CreatePlatformAccount cria uma conta de plataforma (ErrDuplicate se provider+nome já existe).
func (s *Store) CreatePlatformAccount(a domain.PlatformAccount) (domain.PlatformAccount, error) {
	a.Name = strings.TrimSpace(a.Name)
	res, err := s.DB.Exec(`INSERT INTO platform_accounts(provider, name, login, hint, storage, checked_at, check_error, created_at) VALUES (?, ?, ?, ?, ?, NULL, '', ?)`,
		a.Provider, a.Name, a.Login, a.Hint, a.Storage, fmtTime(time.Now()))
	if err != nil {
		if isUniqueErr(err) {
			return domain.PlatformAccount{}, ErrDuplicate
		}
		return domain.PlatformAccount{}, fmt.Errorf("criar conta de plataforma: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return domain.PlatformAccount{}, err
	}
	return s.GetPlatformAccount(id)
}

// loadPlatformLinks preenche Companies e Projects das contas (já inicializados como vazios).
func (s *Store) loadPlatformLinks(accs []domain.PlatformAccount) error {
	idx := make(map[int64]int, len(accs))
	for i, a := range accs {
		idx[a.ID] = i
	}
	rows, err := s.DB.Query(`SELECT account_id, company_id, project_id FROM platform_account_links ORDER BY company_id, project_id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var acc int64
		var co, pr sql.NullInt64
		if err := rows.Scan(&acc, &co, &pr); err != nil {
			return err
		}
		i, ok := idx[acc]
		if !ok {
			continue
		}
		if co.Valid {
			accs[i].Companies = append(accs[i].Companies, co.Int64)
		}
		if pr.Valid {
			accs[i].Projects = append(accs[i].Projects, pr.Int64)
		}
	}
	return rows.Err()
}

// ListPlatformAccounts lista as contas por provider e nome, com as atribuições.
func (s *Store) ListPlatformAccounts() ([]domain.PlatformAccount, error) {
	rows, err := s.DB.Query(`SELECT ` + platformCols + ` FROM platform_accounts ORDER BY provider, name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.PlatformAccount{}
	for rows.Next() {
		a, err := scanPlatformAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if err := s.loadPlatformLinks(out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetPlatformAccount busca uma conta pelo id (ErrNotFound se não existir).
func (s *Store) GetPlatformAccount(id int64) (domain.PlatformAccount, error) {
	a, err := scanPlatformAccount(s.DB.QueryRow(`SELECT `+platformCols+` FROM platform_accounts WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	if err != nil {
		return a, err
	}
	accs := []domain.PlatformAccount{a}
	if err := s.loadPlatformLinks(accs); err != nil {
		return a, err
	}
	return accs[0], nil
}

// UpdatePlatformCheck grava o resultado da validação do token (login, dica, onde ficou guardado).
func (s *Store) UpdatePlatformCheck(id int64, login, hint, storage string, checkedAt *time.Time, checkErr string) error {
	var at any
	if checkedAt != nil {
		at = fmtTime(*checkedAt)
	}
	res, err := s.DB.Exec(`UPDATE platform_accounts SET login = ?, hint = ?, storage = ?, checked_at = ?, check_error = ? WHERE id = ?`,
		login, hint, storage, at, checkErr, id)
	if err != nil {
		return fmt.Errorf("atualizar validação da conta: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetPlatformLinks substitui, numa transação, as empresas e projetos atribuídos à conta.
func (s *Store) SetPlatformLinks(id int64, companies, projects []int64) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM platform_accounts WHERE id = ?`, id).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	if _, err := tx.Exec(`DELETE FROM platform_account_links WHERE account_id = ?`, id); err != nil {
		return err
	}
	seen := map[int64]bool{}
	for _, c := range companies {
		if seen[c] {
			continue
		}
		seen[c] = true
		if _, err := tx.Exec(`INSERT INTO platform_account_links(account_id, company_id) VALUES (?, ?)`, id, c); err != nil {
			return fmt.Errorf("atribuir empresa %d: %w", c, err)
		}
	}
	seen = map[int64]bool{}
	for _, p := range projects {
		if seen[p] {
			continue
		}
		seen[p] = true
		if _, err := tx.Exec(`INSERT INTO platform_account_links(account_id, project_id) VALUES (?, ?)`, id, p); err != nil {
			return fmt.Errorf("atribuir projeto %d: %w", p, err)
		}
	}
	return tx.Commit()
}

// DeletePlatformAccount apaga a conta e, em cascata, as atribuições (ErrNotFound se não existir).
func (s *Store) DeletePlatformAccount(id int64) error {
	res, err := s.DB.Exec(`DELETE FROM platform_accounts WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// RecordPlatformCheck grava só o resultado da conferência, sem tocar na dica
// nem no lugar do segredo (uma troca de token pode ter mudado os dois durante
// a conferência). Sucesso (checkErr vazio) grava login e checked_at e limpa
// check_error; falha grava só check_error e mantém login e checked_at.
func (s *Store) RecordPlatformCheck(id int64, login string, checkedAt *time.Time, checkErr string) error {
	var res sql.Result
	var err error
	if checkErr != "" {
		res, err = s.DB.Exec(`UPDATE platform_accounts SET check_error = ? WHERE id = ?`, checkErr, id)
	} else {
		var at any
		if checkedAt != nil {
			at = fmtTime(*checkedAt)
		}
		res, err = s.DB.Exec(`UPDATE platform_accounts SET login = ?, checked_at = ?, check_error = '' WHERE id = ?`, login, at, id)
	}
	if err != nil {
		return fmt.Errorf("gravar conferência da conta: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// PlatformAccountAllowed diz se a conta está atribuída ao projeto, à empresa
// dele, ao projeto-pai ou à empresa do pai (sub-projetos herdam, como nos
// demais lugares).
func (s *Store) PlatformAccountAllowed(accountID, projectID int64) (bool, error) {
	var n int
	err := s.DB.QueryRow(`
		SELECT COUNT(*) FROM platform_account_links l
		WHERE l.account_id = ?1 AND (
		  l.project_id IN (SELECT id FROM projects WHERE id = ?2
		                   UNION SELECT parent_id FROM projects WHERE id = ?2 AND parent_id IS NOT NULL)
		  OR l.company_id IN (SELECT company_id FROM projects WHERE id = ?2 AND company_id IS NOT NULL
		                      UNION SELECT c.company_id FROM projects p JOIN projects c ON c.id = p.parent_id
		                            WHERE p.id = ?2 AND c.company_id IS NOT NULL))`,
		accountID, projectID).Scan(&n)
	return n > 0, err
}
