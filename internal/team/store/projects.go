package store

import "time"

// Project é um repositório acompanhado pelo time.
type Project struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	RepoURL   string    `json:"repo_url"`
	CreatedAt time.Time `json:"created_at"`
}

func scanProject(sc interface{ Scan(...any) error }) (Project, error) {
	var p Project
	var created string
	if err := sc.Scan(&p.ID, &p.Name, &p.RepoURL, &created); err != nil {
		return Project{}, mapErr(err)
	}
	p.CreatedAt = parseTime(created)
	return p, nil
}

// CreateProject cria um projeto; repoURL já vem normalizada. Duplicada → ErrConflict.
func (s *Store) CreateProject(name, repoURL string, at time.Time) (Project, error) {
	if err := checkProject(name, repoURL); err != nil {
		return Project{}, err
	}
	res, err := s.DB.Exec(`INSERT INTO projects(name, repo_url, created_at) VALUES (?,?,?)`,
		name, repoURL, fmtTime(at))
	if err != nil {
		return Project{}, mapErr(err)
	}
	id, _ := res.LastInsertId()
	return scanProject(s.DB.QueryRow(`SELECT id, name, repo_url, created_at FROM projects WHERE id = ?`, id))
}

// UpdateProject troca nome e repositório.
func (s *Store) UpdateProject(id int64, name, repoURL string) (Project, error) {
	if err := checkProject(name, repoURL); err != nil {
		return Project{}, err
	}
	res, err := s.DB.Exec(`UPDATE projects SET name = ?, repo_url = ? WHERE id = ?`, name, repoURL, id)
	if err != nil {
		return Project{}, mapErr(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Project{}, ErrNotFound
	}
	return scanProject(s.DB.QueryRow(`SELECT id, name, repo_url, created_at FROM projects WHERE id = ?`, id))
}

// ListProjects lista os projetos por id.
func (s *Store) ListProjects() ([]Project, error) {
	rows, err := s.DB.Query(`SELECT id, name, repo_url, created_at FROM projects ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
