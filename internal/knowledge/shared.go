package knowledge

import "sync"

// SharedSource é a fonte única do daemon: um cliente só por credencial,
// dividido entre o Sweeper e o Service (Tarefa 10), para que a regra de uma
// requisição por vez, com o intervalo mínimo, valha para tudo o que vai ao
// Confluence.
//
// Get relê confluence.json a cada chamada e só monta um cliente novo
// (NewSource) quando a credencial mudou. Assim o login grava o arquivo e o
// próximo Get já usa a conta nova; o logout apaga o arquivo e o Get passa a
// dar ErrNoCreds, sem ninguém precisar avisar. O Sweeper recebe o método
// (Sweeper.Source = shared.Get), e o Service da Tarefa 10 usa o mesmo
// *SharedSource.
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
