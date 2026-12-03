package knowledge

import "testing"

func TestValidSite(t *testing.T) {
	ok := []struct {
		raw      string
		loopback bool
		want     string
	}{
		{"https://exemplo.atlassian.net/", false, "https://exemplo.atlassian.net"},
		{"https://exemplo.atlassian.net", false, "https://exemplo.atlassian.net"},
		{"  exemplo.atlassian.net  ", false, "https://exemplo.atlassian.net"},
		{"https://Exemplo.Atlassian.net/wiki/spaces/ENG", false, "https://exemplo.atlassian.net"},
		{"https://exemplo.atlassian.net/wiki?x=1#y", false, "https://exemplo.atlassian.net"},
		{"http://127.0.0.1:9", true, "http://127.0.0.1:9"},
		{"http://localhost:7592/", true, "http://localhost:7592"},
		// A porta padrão do esquema e o ponto final do host saem: o site
		// guardado é o mesmo host que o Confluence põe nos links.
		{"https://exemplo.atlassian.net:443/", false, "https://exemplo.atlassian.net"},
		{"exemplo.atlassian.net.", false, "https://exemplo.atlassian.net"},
		{"https://Exemplo.atlassian.net.:443/wiki", false, "https://exemplo.atlassian.net"},
		{"http://localhost:80", true, "http://localhost"},
		{"http://127.0.0.1:443", true, "http://127.0.0.1:443"}, // 443 não é a porta do http
		{"https://exemplo.atlassian.net:8443", false, "https://exemplo.atlassian.net:8443"},
	}
	for _, c := range ok {
		got, err := ValidSite(c.raw, c.loopback)
		if err != nil || got != c.want {
			t.Errorf("ValidSite(%q, %v) = %q, %v; quer %q", c.raw, c.loopback, got, err, c.want)
		}
	}
	bad := []struct {
		raw      string
		loopback bool
	}{
		{"http://exemplo.atlassian.net", false},
		{"http://exemplo.atlassian.net", true}, // a opção vale só para o próprio computador
		{"http://127.0.0.1:9", false},
		{"http://localhost:9", false},
		{"", false},
		{"https://", false},
		{"ftp://exemplo.atlassian.net", false},
		{"https://pessoa:senha@exemplo.atlassian.net", false},
		{"https://exemplo atlassian.net", false},
	}
	for _, c := range bad {
		if got, err := ValidSite(c.raw, c.loopback); err == nil {
			t.Errorf("ValidSite(%q, %v) = %q, quer erro", c.raw, c.loopback, got)
		}
	}
}

func TestParsePageLink(t *testing.T) {
	const site = "https://exemplo.atlassian.net"
	id, short, err := ParsePageLink("https://exemplo.atlassian.net/wiki/spaces/ENG/pages/12/Guia+de+deploy", site)
	if err != nil || id != "12" || short {
		t.Errorf("longo: %q %v %v", id, short, err)
	}
	id, short, err = ParsePageLink("https://exemplo.atlassian.net/wiki/spaces/ENG/pages/12", site)
	if err != nil || id != "12" || short {
		t.Errorf("longo sem título: %q %v %v", id, short, err)
	}
	id, short, err = ParsePageLink("  https://EXEMPLO.atlassian.net/wiki/spaces/ENG/pages/12/Guia#Passos  ", site)
	if err != nil || id != "12" || short {
		t.Errorf("longo com âncora e host em maiúsculas: %q %v %v", id, short, err)
	}
	id, short, err = ParsePageLink("https://exemplo.atlassian.net/wiki/x/DAAAAA", site)
	if err != nil || !short || id != "" {
		t.Errorf("curto: %q %v %v", id, short, err)
	}

	// O link com a porta padrão ou o ponto final no host é do mesmo site.
	for _, raw := range []string{
		"https://exemplo.atlassian.net:443/wiki/spaces/ENG/pages/12/Guia",
		"https://exemplo.atlassian.net./wiki/spaces/ENG/pages/12",
	} {
		if id, _, err := ParsePageLink(raw, site); err != nil || id != "12" {
			t.Errorf("ParsePageLink(%q) = %q, %v; quer 12", raw, id, err)
		}
	}

	want := "o link precisa ser uma página de exemplo.atlassian.net"
	for _, raw := range []string{
		"https://outro.atlassian.net/wiki/spaces/ENG/pages/12/Guia",
		"http://exemplo.atlassian.net/wiki/spaces/ENG/pages/12/Guia",
		"https://exemplo.atlassian.net/wiki/spaces/ENG/overview",
		"https://exemplo.atlassian.net/wiki/spaces/ENG/pages/abc/Guia",
		"https://exemplo.atlassian.net/wiki/x/",
		"https://exemplo.atlassian.net/wiki/x/DAAAAA/mais",
		"https://exemplo.atlassian.net:8443/wiki/spaces/ENG/pages/12",
		"exemplo.atlassian.net/wiki/spaces/ENG/pages/12",
		"",
	} {
		_, _, err := ParsePageLink(raw, site)
		if err == nil || err.Error() != want {
			t.Errorf("ParsePageLink(%q): %v, quer %q", raw, err, want)
		}
	}

	// O site do Confluence simulado (http no próprio computador) vale para
	// os links dele.
	id, _, err = ParsePageLink("http://127.0.0.1:7592/wiki/spaces/ENG/pages/7/X", "http://127.0.0.1:7592")
	if err != nil || id != "7" {
		t.Errorf("loopback: %q %v", id, err)
	}
}
