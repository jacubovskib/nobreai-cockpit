package syncproto

import "testing"

func TestCheckServerURL(t *testing.T) {
	for _, ok := range []string{"https://time.x.com", "http://127.0.0.1:7430", "http://localhost:7430", "http://[::1]:7430"} {
		if err := CheckServerURL(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, ruim := range []string{"http://time.x.com", "http://localhost.evil.com", "ftp://x", "ftp://localhost", "", "https://"} {
		if err := CheckServerURL(ruim); err == nil {
			t.Errorf("%q deveria ser recusada", ruim)
		}
	}
}
