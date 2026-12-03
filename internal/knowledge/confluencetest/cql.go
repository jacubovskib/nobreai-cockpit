package confluencetest

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// O CQL que o simulado entende é o que internal/knowledge/cql.go gera:
//
//	consulta := e [order by lastmodified desc]
//	e        := termo (AND termo)*
//	termo    := "(" termo (OR termo)* ")" | condição
//	condição := space = "X" | label = "X" | ancestor = N | id = N
//	          | id in (N, …) | lastmodified >= "yyyy-MM-dd HH:mm"
//	          | text ~ "palavras" | title ~ "trecho" | type = page
//
// OR só entre parênteses, como o cql.go gera. As palavras-chave não ligam
// para maiúsculas. O lastmodified é lido em UTC (o Confluence real usa o
// fuso da conta; a folga de um dia do agendador cobre a diferença). text ~
// exige todas as palavras no título ou no texto, sem ligar para
// maiúsculas; title ~ é um trecho do título, também sem ligar para
// maiúsculas. Nenhuma das duas regras foi conferida contra um site real.

type pred func(p *fakePage) bool

type token struct {
	kind string // word, num, str, op, punct
	val  string
}

func tokenize(s string) ([]token, error) {
	var out []token
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n':
			i++
		case c == '(' || c == ')' || c == ',':
			out = append(out, token{"punct", string(c)})
			i++
		case c == '=' || c == '~':
			out = append(out, token{"op", string(c)})
			i++
		case c == '>' && i+1 < len(s) && s[i+1] == '=':
			out = append(out, token{"op", ">="})
			i += 2
		case c == '"':
			var b strings.Builder
			j := i + 1
			for ; j < len(s) && s[j] != '"'; j++ {
				if s[j] == '\\' {
					j++
					if j >= len(s) {
						return nil, errors.New("barra no fim do texto")
					}
				}
				b.WriteByte(s[j])
			}
			if j >= len(s) {
				return nil, errors.New("aspas sem fechar")
			}
			out = append(out, token{"str", b.String()})
			i = j + 1
		case c >= '0' && c <= '9':
			j := i
			for j < len(s) && s[j] >= '0' && s[j] <= '9' {
				j++
			}
			out = append(out, token{"num", s[i:j]})
			i = j
		case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_':
			j := i
			for j < len(s) && (s[j] >= 'a' && s[j] <= 'z' || s[j] >= 'A' && s[j] <= 'Z' || s[j] == '_' || s[j] >= '0' && s[j] <= '9') {
				j++
			}
			out = append(out, token{"word", s[i:j]})
			i = j
		default:
			return nil, fmt.Errorf("caractere %q", c)
		}
	}
	return out, nil
}

type cqlParser struct {
	toks []token
	pos  int
}

func (p *cqlParser) peek() token {
	if p.pos < len(p.toks) {
		return p.toks[p.pos]
	}
	return token{}
}

func (p *cqlParser) next() token {
	t := p.peek()
	p.pos++
	return t
}

func (p *cqlParser) keyword(w string) bool {
	if t := p.peek(); t.kind == "word" && strings.EqualFold(t.val, w) {
		p.pos++
		return true
	}
	return false
}

func (p *cqlParser) expect(kind, val string) error {
	t := p.next()
	if t.kind != kind || (val != "" && t.val != val) {
		return fmt.Errorf("esperava %s %q, veio %q", kind, val, t.val)
	}
	return nil
}

// parseCQL devolve o filtro e se a ordem é por lastmodified desc.
func parseCQL(s string) (pred, bool, error) {
	toks, err := tokenize(s)
	if err != nil {
		return nil, false, err
	}
	p := &cqlParser{toks: toks}
	match, err := p.and()
	if err != nil {
		return nil, false, err
	}
	byModified := false
	if p.keyword("order") {
		if !p.keyword("by") || !p.keyword("lastmodified") || !p.keyword("desc") {
			return nil, false, errors.New("só order by lastmodified desc")
		}
		byModified = true
	}
	if p.pos != len(p.toks) {
		return nil, false, fmt.Errorf("sobrou %q", p.peek().val)
	}
	return match, byModified, nil
}

func (p *cqlParser) and() (pred, error) {
	first, err := p.term()
	if err != nil {
		return nil, err
	}
	all := []pred{first}
	for p.keyword("and") {
		t, err := p.term()
		if err != nil {
			return nil, err
		}
		all = append(all, t)
	}
	return func(pg *fakePage) bool {
		for _, m := range all {
			if !m(pg) {
				return false
			}
		}
		return true
	}, nil
}

func (p *cqlParser) term() (pred, error) {
	if t := p.peek(); t.kind == "punct" && t.val == "(" {
		p.pos++
		first, err := p.term()
		if err != nil {
			return nil, err
		}
		alts := []pred{first}
		for p.keyword("or") {
			t, err := p.term()
			if err != nil {
				return nil, err
			}
			alts = append(alts, t)
		}
		if err := p.expect("punct", ")"); err != nil {
			return nil, err
		}
		return func(pg *fakePage) bool {
			for _, m := range alts {
				if m(pg) {
					return true
				}
			}
			return false
		}, nil
	}
	return p.cond()
}

func (p *cqlParser) value(kind string) (string, error) {
	t := p.next()
	if t.kind != kind {
		return "", fmt.Errorf("esperava %s, veio %q", kind, t.val)
	}
	return t.val, nil
}

func (p *cqlParser) cond() (pred, error) {
	field := p.next()
	if field.kind != "word" {
		return nil, fmt.Errorf("esperava um campo, veio %q", field.val)
	}
	name := strings.ToLower(field.val)
	if name == "id" && p.keyword("in") {
		if err := p.expect("punct", "("); err != nil {
			return nil, err
		}
		ids := map[string]bool{}
		for {
			id, err := p.value("num")
			if err != nil {
				return nil, err
			}
			ids[id] = true
			if t := p.next(); t.kind == "punct" && t.val == ")" {
				break
			} else if t.kind != "punct" || t.val != "," {
				return nil, fmt.Errorf("esperava , ou ), veio %q", t.val)
			}
		}
		return func(pg *fakePage) bool { return ids[pg.ID] }, nil
	}
	op := p.next()
	if op.kind != "op" {
		return nil, fmt.Errorf("esperava um operador depois de %s", name)
	}
	switch name + " " + op.val {
	case "space =":
		v, err := p.value("str")
		return func(pg *fakePage) bool { return strings.EqualFold(pg.SpaceKey, v) }, err
	case "label =":
		v, err := p.value("str")
		return func(pg *fakePage) bool {
			for _, l := range pg.Labels {
				if strings.EqualFold(l, v) {
					return true
				}
			}
			return false
		}, err
	case "ancestor =":
		v, err := p.value("num")
		return func(pg *fakePage) bool {
			for _, a := range pg.Ancestors {
				if a == v {
					return true
				}
			}
			return false
		}, err
	case "id =":
		v, err := p.value("num")
		return func(pg *fakePage) bool { return pg.ID == v }, err
	case "type =":
		v, err := p.value("word")
		if err == nil && v != "page" {
			err = fmt.Errorf("só type = page, veio %q", v)
		}
		return func(*fakePage) bool { return true }, err
	case "lastmodified >=":
		v, err := p.value("str")
		if err != nil {
			return nil, err
		}
		at, err := time.Parse("2006-01-02 15:04", v)
		if err != nil {
			if at, err = time.Parse("2006-01-02", v); err != nil {
				return nil, fmt.Errorf("data %q fora do formato yyyy-MM-dd HH:mm", v)
			}
		}
		return func(pg *fakePage) bool { return !pg.Modified.Before(at) }, nil
	case "text ~":
		v, err := p.value("str")
		words := strings.Fields(strings.ToLower(v))
		if err == nil && len(words) == 0 {
			err = errors.New("text ~ sem palavras")
		}
		return func(pg *fakePage) bool {
			hay := strings.ToLower(pg.Title + " " + adfText(pg.ADF))
			for _, w := range words {
				if !strings.Contains(hay, w) {
					return false
				}
			}
			return true
		}, err
	case "title ~":
		v, err := p.value("str")
		v = strings.ToLower(v)
		return func(pg *fakePage) bool { return strings.Contains(strings.ToLower(pg.Title), v) }, err
	}
	return nil, fmt.Errorf("%s %s", name, op.val)
}

// adfText junta todos os "text" do ADF.
func adfText(adf []byte) string {
	var doc any
	if json.Unmarshal(adf, &doc) != nil {
		return ""
	}
	var b strings.Builder
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if s, ok := x["text"].(string); ok {
				b.WriteString(s)
				b.WriteByte(' ')
			}
			for _, c := range x {
				walk(c)
			}
		case []any:
			for _, c := range x {
				walk(c)
			}
		}
	}
	walk(doc)
	return b.String()
}
