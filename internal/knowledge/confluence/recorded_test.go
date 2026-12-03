package confluence

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/knowledge/confluencetest"
)

func recorded(t *testing.T, name string) []byte {
	t.Helper()
	b, err := confluencetest.Recorded.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("lendo %s: %v", name, err)
	}
	return b
}

// Cada caminho que o decodificador e a conferência ao vivo usam existe nas
// respostas gravadas. Um erro de digitação numa lista de caminhos aparece
// aqui, e não só quando alguém roda a conferência contra um site real.
func TestRecordedHaveEveryPath(t *testing.T) {
	cases := []struct {
		file  string
		paths []string
	}{
		{"page.json", PagePaths},
		{"page_v2.json", PagePaths},
		{"search.json", SearchPaths},
		{"search.json", SearchNextPaths},
		{"search_page2.json", SearchPaths},
		{"account.json", AccountPaths},
		{"spaces.json", SpacesPaths},
	}
	for _, c := range cases {
		b := recorded(t, c.file)
		if diff := ShapeDiff(b, b, c.paths); diff != nil {
			t.Errorf("%s: %v", c.file, diff)
		}
	}
}

func TestRecordedPageBodyIsADF(t *testing.T) {
	for _, name := range []string{"page.json", "page_v2.json"} {
		var p struct {
			Body struct {
				ADF struct {
					Representation string `json:"representation"`
					Value          string `json:"value"`
				} `json:"atlas_doc_format"`
			} `json:"body"`
		}
		if err := json.Unmarshal(recorded(t, name), &p); err != nil {
			t.Fatal(err)
		}
		if p.Body.ADF.Representation != "atlas_doc_format" {
			t.Errorf("%s: representation = %q", name, p.Body.ADF.Representation)
		}
		doc := []byte(p.Body.ADF.Value)
		if diff := ShapeDiff(doc, doc, ADFPaths); diff != nil {
			t.Errorf("%s: o ADF dentro do texto não tem %v", name, diff)
		}
		var d struct {
			Type    string `json:"type"`
			Version int    `json:"version"`
		}
		if err := json.Unmarshal(doc, &d); err != nil || d.Type != "doc" || d.Version != 1 {
			t.Errorf("%s: ADF inválido (type=%q version=%d err=%v)", name, d.Type, d.Version, err)
		}
	}
}

// As respostas contam a mesma história: a página 12 está no espaço ENG
// (id 1), aparece na busca e sobe de versão em page_v2.json.
func TestRecordedAreConsistent(t *testing.T) {
	type pg struct {
		ID      string `json:"id"`
		SpaceID string `json:"spaceId"`
		Version struct {
			Number int `json:"number"`
		} `json:"version"`
	}
	var v1, v2 pg
	if err := json.Unmarshal(recorded(t, "page.json"), &v1); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(recorded(t, "page_v2.json"), &v2); err != nil {
		t.Fatal(err)
	}
	if v1.ID != v2.ID || v2.Version.Number <= v1.Version.Number {
		t.Errorf("page_v2 precisa ser a mesma página numa versão maior: %+v %+v", v1, v2)
	}

	var spaces struct {
		Results []struct{ ID, Key string } `json:"results"`
	}
	if err := json.Unmarshal(recorded(t, "spaces.json"), &spaces); err != nil {
		t.Fatal(err)
	}
	key := ""
	for _, s := range spaces.Results {
		if s.ID == v1.SpaceID {
			key = s.Key
		}
	}
	if key != "ENG" {
		t.Errorf("o spaceId %q da página não dá o espaço ENG em spaces.json", v1.SpaceID)
	}

	type search struct {
		Results []struct {
			ID      string               `json:"id"`
			Space   struct{ Key string } `json:"space"`
			Version struct {
				Number int `json:"number"`
			} `json:"version"`
		} `json:"results"`
		Links map[string]any `json:"_links"`
	}
	var s1, s2 search
	if err := json.Unmarshal(recorded(t, "search.json"), &s1); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(recorded(t, "search_page2.json"), &s2); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range s1.Results {
		if r.ID == v1.ID && r.Space.Key == "ENG" && r.Version.Number == v1.Version.Number {
			found = true
		}
	}
	if !found {
		t.Error("a página 12 na versão de page.json não está em search.json")
	}
	next, _ := s1.Links["next"].(string)
	if !strings.Contains(next, "cursor=") {
		t.Errorf("search.json: _links.next sem cursor: %q", next)
	}
	if _, ok := s2.Links["next"]; ok {
		t.Error("search_page2.json é a última página e não deve ter _links.next")
	}
}

func TestRecorded429HasRetryAfter(t *testing.T) {
	txt := string(recorded(t, "429.txt"))
	if !strings.HasPrefix(txt, "HTTP/1.1 429 ") || !strings.Contains(txt, "\nRetry-After: ") {
		t.Errorf("429.txt fora do formato:\n%s", txt)
	}
}
