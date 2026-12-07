package main

import (
	"errors"
	"reflect"
	"testing"
)

func TestOpenURLCommand(t *testing.T) {
	url := "http://127.0.0.1:7420"
	has := func(bins ...string) func(string) (string, error) {
		set := map[string]bool{}
		for _, b := range bins {
			set[b] = true
		}
		return func(name string) (string, error) {
			if set[name] {
				return "/bin/" + name, nil
			}
			return "", errors.New("not found")
		}
	}

	cases := []struct {
		name string
		goos string
		wsl  bool
		bins []string
		want []string
	}{
		{"macos", "darwin", false, nil, []string{"open", url}},
		{"windows", "windows", false, nil, []string{"rundll32", "url.dll,FileProtocolHandler", url}},
		{"linux", "linux", false, []string{"cmd.exe"}, []string{"xdg-open", url}},
		{"wsl com wslview", "linux", true, []string{"wslview", "cmd.exe"}, []string{"wslview", url}},
		{"wsl com cmd.exe", "linux", true, []string{"cmd.exe", "powershell.exe"}, []string{"cmd.exe", "/c", "start", "", url}},
		{"wsl com powershell.exe", "linux", true, []string{"powershell.exe"}, []string{"powershell.exe", "-NoProfile", "-Command", "Start-Process", url}},
		{"wsl sem interop", "linux", true, nil, []string{"xdg-open", url}},
	}
	for _, tc := range cases {
		got := openURLCommand(tc.goos, tc.wsl, has(tc.bins...), url)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
