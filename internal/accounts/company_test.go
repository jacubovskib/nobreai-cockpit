package accounts

import "testing"

func TestEffectiveInheritsCompanyAccountWithProjectOverride(t *testing.T) {
	reg := Registry{
		DefaultName: "pessoal",
		Accounts: []Account{
			{Name: "empresa", ConfigDir: "/c/empresa"},
			{Name: "extra", ConfigDir: "/c/extra"},
		},
		Projects: map[string]string{
			"3": "extra",
		},
	}
	parentID := int64(1)
	byID := map[int64]ProjectRef{
		1: {ID: 1, Path: "/w/grupo", CompanyAccount: "empresa"},
		2: {ID: 2, ParentID: &parentID, Path: "/w/grupo/app1", CompanyAccount: "empresa"},
		3: {ID: 3, ParentID: &parentID, Path: "/w/grupo/app2", CompanyAccount: "empresa"},
		4: {ID: 4, Path: "/w/solto"},
	}
	if got := reg.Effective(1, byID); got != "empresa" {
		t.Fatalf("raiz deveria herdar empresa, veio %q", got)
	}
	if got := reg.Effective(2, byID); got != "empresa" {
		t.Fatalf("filho sem override deveria herdar empresa, veio %q", got)
	}
	if got := reg.Effective(3, byID); got != "extra" {
		t.Fatalf("filho com override deveria usar extra, veio %q", got)
	}
	if got := reg.Effective(4, byID); got != "pessoal" {
		t.Fatalf("projeto sem conta na empresa deveria usar padrão, veio %q", got)
	}
}
