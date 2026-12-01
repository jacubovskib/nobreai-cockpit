package auth

import (
	"net/netip"
	"sync"
	"time"
)

// Limite por IP do cliente, somando todos os e-mails, conferido antes da vaga
// de bcrypt: um cliente sozinho não enche a fila do semáforo. Baldes de fichas
// em dois níveis:
//   - por chave (chaveIP: IPv4 por endereço, IPv6 por /64): rajada de 10, uma
//     ficha a cada 6 s (10 por minuto sustentado);
//   - só para IPv6, por /48: rajada de 40, uma ficha a cada 1,5 s (40 por
//     minuto). Quem tem um /48 tem 65.536 /64; sem esse balde passaria ~10.900
//     tentativas/s e tomaria as 4 vagas de bcrypt de todo mundo.
//
// Acima deles há um balde global, de todas as origens (regraGlobal: rajada de
// 300, cinco fichas por segundo): quem tem um /32 IPv6 usa muitos /48 e
// passaria pelos baldes por IP. Com o global vazio só entra o par (e-mail, IP)
// conhecido (login certo, convite ou redefinição desse IP), sem gastar ficha;
// o par desconhecido é recusado e a ficha do IP fica gasta, para sondar pares
// custar o mesmo que tentar senha. O esvaziamento sai no log (no máximo um
// aviso por avisoGlobalCada).
//
// Cada login que chega ao bcrypt gasta uma ficha de cada balde; o login certo
// as devolve, então quem tem a senha não é limitado pelos baldes.
//
// O início do login de dispositivo (POST /api/device/start) usa o mesmo
// esquema em baldes próprios (Auth.porIPDispositivo, via tiraCom): rajada de
// 10 por chave com uma ficha por minuto (10 a cada 10 min) e, no IPv6, 40 por
// /48 com uma ficha a cada 15 s. Esses não devolvem fichas.
const (
	ipBurst     = 10
	ipRefill    = 6 * time.Second
	blocoBurst  = 40
	blocoRefill = 1500 * time.Millisecond

	// Limite global, somando todas as origens: rajada de 300, cinco fichas por
	// segundo (300 por minuto). Quem tem um /32 IPv6 tem 65.536 /48 e passaria
	// pelos baldes por IP. 5 bcrypts/s ficam abaixo de 1/3 das 4 vagas (custo
	// 12, ~16/s), então sobram vagas para quem entra de IP conhecido; e
	// esvaziar o global de forma sustentada exige ~30 IPv4 (10/min cada) ou ~8
	// /48, não um punhado, porque com ele vazio todo par ainda desconhecido
	// (celular novo, CGNAT, prefixo IPv6 rotativo) fica de fora. A rajada passa
	// da do /48 (40) para um bloco sozinho não esvaziar o global.
	globalBurst  = 300
	globalRefill = 200 * time.Millisecond

	// Intervalo mínimo entre dois avisos de global vazio no log: o aviso serve
	// para o admin saber do ataque, não para encher o disco durante ele.
	avisoGlobalCada = time.Minute

	// Poda: a cada minuto saem os baldes cheios (parados há rajada*recarga),
	// que equivalem a balde novo. Com ipMaxKeys chaves mesmo depois da poda, o
	// mapa recomeça vazio: falha aberta, o semáforo ainda segura a CPU.
	ipPruneEvery = time.Minute
	ipMaxKeys    = 100_000
)

// regra é a rajada e a recarga de um nível de balde.
type regra struct {
	rajada  float64
	recarga time.Duration
}

var (
	regraIP     = regra{ipBurst, ipRefill}
	regraBloco  = regra{blocoBurst, blocoRefill}
	regraGlobal = regra{globalBurst, globalRefill}
)

// chaveGlobal é a chave única do balde global (Auth.global).
const chaveGlobal = "*"

type balde struct {
	fichas float64
	em     time.Time
}

// baldes guarda um balde por chave; o valor zero funciona.
type baldes struct {
	mu     sync.Mutex
	m      map[string]*balde
	podado time.Time
}

// enche atualiza as fichas de b até now.
func (b *balde) enche(r regra, now time.Time) {
	if d := now.Sub(b.em); d > 0 {
		b.fichas += float64(d) / float64(r.recarga)
		if b.fichas > r.rajada {
			b.fichas = r.rajada
		}
		b.em = now
	}
}

// tira gasta uma ficha da chave; false se o balde está vazio.
func (bs *baldes) tira(r regra, chave string, now time.Time) bool {
	bs.mu.Lock()
	defer bs.mu.Unlock()
	if bs.m == nil {
		bs.m = make(map[string]*balde)
	}
	if now.Sub(bs.podado) >= ipPruneEvery || len(bs.m) >= ipMaxKeys {
		bs.poda(r, now)
	}
	b := bs.m[chave]
	if b == nil {
		b = &balde{fichas: r.rajada, em: now}
		bs.m[chave] = b
	}
	b.enche(r, now)
	if b.fichas < 1 {
		return false
	}
	b.fichas--
	return true
}

// devolve repõe uma ficha da chave.
func (bs *baldes) devolve(r regra, chave string, now time.Time) {
	bs.mu.Lock()
	defer bs.mu.Unlock()
	if b := bs.m[chave]; b != nil {
		b.enche(r, now)
		if b.fichas++; b.fichas > r.rajada {
			b.fichas = r.rajada
		}
	}
}

func (bs *baldes) poda(r regra, now time.Time) {
	bs.podado = now
	cheio := time.Duration(r.rajada) * r.recarga
	for k, b := range bs.m {
		if now.Sub(b.em) >= cheio {
			delete(bs.m, k)
		}
	}
	if len(bs.m) >= ipMaxKeys {
		bs.m = make(map[string]*balde)
	}
}

// limiteIP junta os dois níveis; o valor zero funciona.
type limiteIP struct {
	porChave baldes // chaveIP
	porBloco baldes // blocoIP (só IPv6)
}

// tira gasta uma ficha do balde da chave e, no IPv6, uma do /48; se o /48
// está vazio, devolve a da chave. ip é o IP do cliente como veio.
func (l *limiteIP) tira(ip string, now time.Time) bool {
	return l.tiraCom(regraIP, regraBloco, ip, now)
}

// tiraCom é tira com regras próprias (rc por chave, rb por /48).
func (l *limiteIP) tiraCom(rc, rb regra, ip string, now time.Time) bool {
	chave, bloco := chaveIP(ip), blocoIP(ip)
	if !l.porChave.tira(rc, chave, now) {
		return false
	}
	if bloco != "" && !l.porBloco.tira(rb, bloco, now) {
		l.porChave.devolve(rc, chave, now)
		return false
	}
	return true
}

// devolve repõe as fichas que tira gastou (login certo, ou recusado sem bcrypt).
func (l *limiteIP) devolve(ip string, now time.Time) {
	l.porChave.devolve(regraIP, chaveIP(ip), now)
	if bloco := blocoIP(ip); bloco != "" {
		l.porBloco.devolve(regraBloco, bloco, now)
	}
}

// ipNormal lê o IP sem zona e com IPv4 mapeado desembrulhado.
func ipNormal(ip string) (netip.Addr, bool) {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return netip.Addr{}, false
	}
	return a.Unmap().WithZone(""), true
}

// chaveIP é a chave do IP do cliente nos limites de login: IPv4 por endereço,
// IPv6 pelo bloco /64 (um cliente costuma ter o /64 inteiro). Texto que não é
// IP fica como veio.
func chaveIP(ip string) string {
	a, ok := ipNormal(ip)
	if !ok {
		return ip
	}
	if a.Is4() {
		return a.String()
	}
	p, err := a.Prefix(64)
	if err != nil {
		return a.String()
	}
	return p.String()
}

// blocoIP é o /48 de um IPv6 (o bloco que um provedor costuma dar a um
// cliente); "" para IPv4 ou texto que não é IP.
func blocoIP(ip string) string {
	a, ok := ipNormal(ip)
	if !ok || a.Is4() {
		return ""
	}
	p, err := a.Prefix(48)
	if err != nil {
		return ""
	}
	return p.String()
}
