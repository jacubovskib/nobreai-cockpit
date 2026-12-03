package knowledge

import "sync"

// SharedSource é a fonte única do daemon: um cliente só por credencial,
// dividido entre o Sweeper e o Service, para que a regra de uma requisição
// por vez, com o intervalo mínimo, valha para tudo o que vai ao Confluence.
//
// Get relê confluence.json a cada chamada e só monta um cliente novo
// (NewSource) quando a credencial mudou. O login (Save) e o logout (Delete)
// passam por aqui, e o Get seguinte já vê a mudança. O Sweeper recebe os
// métodos (Sweeper.Source = shared.Get, Sweeper.IfCurrent =
// shared.IfCurrent), e o Service usa o mesmo *SharedSource.
//
// A trava também ordena as escritas do estado da conexão: o login grava o
// arquivo e a conexão ok de uma vez (Save), e a varredura só grava o estado
// dela se a credencial com que começou ainda é a do arquivo (IfCurrent).
// Assim uma varredura com o token velho nunca apaga o ok de um login novo.
type SharedSource struct {
	CredsPath string
	NewSource func(Creds) Source

	mu    sync.Mutex
	creds Creds
	src   Source
}

// Get devolve a fonte e a credencial em uso. Sem login dá ErrNoCreds; um
// arquivo com permissão aberta ou ilegível dá o erro do LoadCreds, que nunca
// mostra o conteúdo.
func (s *SharedSource) Get() (Source, Creds, error) {
	// Ler e trocar com a trava: duas chamadas durante um login nunca montam
	// dois clientes.
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := LoadCreds(s.CredsPath)
	if err != nil {
		s.src, s.creds = nil, Creds{}
		return nil, Creds{}, err
	}
	if s.src == nil || s.creds != c {
		s.src, s.creds = s.NewSource(c), c
	}
	return s.src, c, nil
}

// Save grava a credencial do login, passa a usar src (o cliente com que o
// login a validou) e roda after (a conexão ok), tudo com a trava. Se a
// gravação falha, after não roda.
func (s *SharedSource) Save(c Creds, src Source, after func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := SaveCreds(s.CredsPath, c); err != nil {
		return err
	}
	s.src, s.creds = src, c
	return after()
}

// Delete apaga a credencial e roda after (a conexão sem_credencial), com a
// trava.
func (s *SharedSource) Delete(after func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := DeleteCreds(s.CredsPath); err != nil {
		return err
	}
	s.src, s.creds = nil, Creds{}
	return after()
}

// IfCurrent roda write, com a trava, só se cr ainda é o login de
// confluence.json (mesmo site, e-mail e token), e diz se rodou. Arquivo
// ausente ou ilegível conta como Creds{}: a varredura que começou sem login
// só grava se continua sem login.
func (s *SharedSource) IfCurrent(cr Creds, write func()) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := LoadCreds(s.CredsPath)
	if err != nil {
		cur = Creds{}
	}
	if cur.Site != cr.Site || cur.Email != cr.Email || cur.Token != cr.Token {
		return false
	}
	write()
	return true
}
