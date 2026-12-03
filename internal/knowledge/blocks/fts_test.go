package blocks

import (
	"regexp"
	"testing"
)

func TestFTSQuery(t *testing.T) {
	if got := FTSQuery("Qual o limite da API?"); got != `"api"* OR "limite"* OR "qual"*` {
		t.Errorf("FTSQuery = %s", got)
	}
	if got := FTSQuery("Ação ação"); got != `"acao"*` {
		t.Errorf("FTSQuery com repetição = %s", got)
	}
}

func TestFTSQuerySyntaxOnly(t *testing.T) {
	safe := regexp.MustCompile(`^"[\p{L}\p{N}]+"\*( OR "[\p{L}\p{N}]+"\*)*$`)
	cases := map[string]string{
		"*":       "",
		"NOT -x:": `"not"* OR "x"*`,
		"NEAR(":   `"near"*`,
		`""`:      "",
		"de a o":  `"a"* OR "de"* OR "o"*`,
	}
	for in, w := range cases {
		got := FTSQuery(in)
		if got != w {
			t.Errorf("FTSQuery(%q) = %s, quer %s", in, got, w)
		}
		if got != "" && !safe.MatchString(got) {
			t.Errorf("FTSQuery(%q) = %s tem sintaxe fora de \"palavra\"*", in, got)
		}
	}
}
