package auth

import (
	"net/netip"
	"sync"
	"time"
)

// Limite por IP do cliente, somando todos os e-mails, conferido antes da vaga
// de bcrypt: um cliente sozinho não enche a fila do semáforo. Balde de fichas
// com rajada de 10 e uma ficha nova a cada 6 s (10 por minuto sustentado).
// Cada login que chega ao bcrypt gasta uma ficha; o login certo a devolve, então
// quem tem a senha não é limitado pelo balde.
const (
	ipBurst  = 10
	ipRefill = 6 * time.Second

	// Poda: a cada minuto saem os baldes cheios (parados há ipBurst*ipRefill),
	// que equivalem a balde novo. Com ipMaxKeys chaves mesmo depois da poda, o
	// mapa recomeça vazio: falha aberta, o semáforo ainda segura a CPU.
	ipPruneEvery = time.Minute
	ipMaxKeys    = 100_000
)

type balde struct {
	fichas float64
	em     time.Time
}

// baldes guarda um balde por chave de IP; o valor zero funciona.
type baldes struct {
	mu     sync.Mutex
	m      map[string]*balde
	podado time.Time
}

// enche atualiza as fichas de b até now.
func (b *balde) enche(now time.Time) {
	if d := now.Sub(b.em); d > 0 {
		b.fichas += float64(d) / float64(ipRefill)
		if b.fichas > ipBurst {
			b.fichas = ipBurst
		}
		b.em = now
	}
}

// tira gasta uma ficha da chave; false se o balde está vazio.
func (bs *baldes) tira(chave string, now time.Time) bool {
	bs.mu.Lock()
	defer bs.mu.Unlock()
	if bs.m == nil {
		bs.m = make(map[string]*balde)
	}
	if now.Sub(bs.podado) >= ipPruneEvery || len(bs.m) >= ipMaxKeys {
		bs.poda(now)
	}
	b := bs.m[chave]
	if b == nil {
		b = &balde{fichas: ipBurst, em: now}
		bs.m[chave] = b
	}
	b.enche(now)
	if b.fichas < 1 {
		return false
	}
	b.fichas--
	return true
}

// devolve repõe uma ficha da chave (login certo, ou recusado sem bcrypt).
func (bs *baldes) devolve(chave string, now time.Time) {
	bs.mu.Lock()
	defer bs.mu.Unlock()
	if b := bs.m[chave]; b != nil {
		b.enche(now)
		if b.fichas++; b.fichas > ipBurst {
			b.fichas = ipBurst
		}
	}
}

func (bs *baldes) poda(now time.Time) {
	bs.podado = now
	for k, b := range bs.m {
		if now.Sub(b.em) >= ipBurst*ipRefill {
			delete(bs.m, k)
		}
	}
	if len(bs.m) >= ipMaxKeys {
		bs.m = make(map[string]*balde)
	}
}

// chaveIP é a chave do IP do cliente nos limites de login: IPv4 por endereço,
// IPv6 pelo bloco /64 (um cliente costuma ter o /64 inteiro). Texto que não é
// IP fica como veio.
func chaveIP(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	a = a.Unmap().WithZone("")
	if a.Is4() {
		return a.String()
	}
	p, err := a.Prefix(64)
	if err != nil {
		return a.String()
	}
	return p.String()
}
