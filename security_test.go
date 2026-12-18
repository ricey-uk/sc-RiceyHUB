package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
}

func guardedRequest(h http.Handler, target, host, remote string, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, target, nil)
	req.Host = host
	req.RemoteAddr = remote
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func TestGuardLoopbackSameOrigin(t *testing.T) {
	h := newAccessGuard("secret-token-1234", "").Wrap(okHandler())
	rr := guardedRequest(h, "/api/command", "127.0.0.1:8080", "127.0.0.1:50000",
		map[string]string{"Origin": "http://127.0.0.1:8080"})
	if rr.Code != http.StatusOK {
		t.Fatalf("loopback same-origin: got %d", rr.Code)
	}
}

func TestGuardRejectsCrossSiteOrigin(t *testing.T) {
	h := newAccessGuard("secret-token-1234", "").Wrap(okHandler())
	rr := guardedRequest(h, "/api/command", "127.0.0.1:8080", "127.0.0.1:50000",
		map[string]string{"Origin": "https://evil.example"})
	if rr.Code != http.StatusForbidden {
		t.Fatalf("cross-site origin: got %d, want 403", rr.Code)
	}
}

func TestGuardRejectsRebindingHost(t *testing.T) {
	h := newAccessGuard("secret-token-1234", "").Wrap(okHandler())
	rr := guardedRequest(h, "/", "evil.example:8080", "127.0.0.1:50000", nil)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("unknown host: got %d, want 403", rr.Code)
	}
}

func TestGuardAllowHost(t *testing.T) {
	h := newAccessGuard("", "Cockpit.lan").Wrap(okHandler())
	rr := guardedRequest(h, "/", "cockpit.lan:8080", "192.168.1.20:40000", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("allowed host: got %d", rr.Code)
	}
}

func TestGuardLANNeedsToken(t *testing.T) {
	h := newAccessGuard("secret-token-1234", "").Wrap(okHandler())
	const host, remote = "192.168.1.5:8080", "192.168.1.20:40000"

	if rr := guardedRequest(h, "/api/command", host, remote, nil); rr.Code != http.StatusUnauthorized {
		t.Fatalf("no token: got %d, want 401", rr.Code)
	}
	if rr := guardedRequest(h, "/api/command", host, remote, map[string]string{tokenHeader: "wrong"}); rr.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token: got %d, want 401", rr.Code)
	}
	if rr := guardedRequest(h, "/api/command", host, remote, map[string]string{tokenHeader: "secret-token-1234"}); rr.Code != http.StatusOK {
		t.Fatalf("header token: got %d, want 200", rr.Code)
	}
	if rr := guardedRequest(h, "/api/command", host, remote, map[string]string{"Authorization": "Bearer secret-token-1234"}); rr.Code != http.StatusOK {
		t.Fatalf("bearer token: got %d, want 200", rr.Code)
	}
	if rr := guardedRequest(h, "/api/command", host, remote, map[string]string{"Cookie": tokenCookie + "=secret-token-1234"}); rr.Code != http.StatusOK {
		t.Fatalf("cookie token: got %d, want 200", rr.Code)
	}
}

func TestGuardTokenQuerySetsCookieAndRedirects(t *testing.T) {
	h := newAccessGuard("secret-token-1234", "").Wrap(okHandler())
	rr := guardedRequest(h, "/mfd.html?hand=left&token=secret-token-1234", "192.168.1.5:8080", "192.168.1.20:40000", nil)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("got %d, want 303", rr.Code)
	}
	if loc := rr.Header().Get("Location"); loc != "/mfd.html?hand=left" {
		t.Fatalf("redirect should drop the token, got %q", loc)
	}
	if !strings.Contains(rr.Header().Get("Set-Cookie"), tokenCookie+"=secret-token-1234") {
		t.Fatalf("missing token cookie: %q", rr.Header().Get("Set-Cookie"))
	}
}

func TestGuardNoTokenConfigured(t *testing.T) {
	h := newAccessGuard("", "").Wrap(okHandler())
	rr := guardedRequest(h, "/", "192.168.1.5:8080", "192.168.1.20:40000", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("token check disabled: got %d", rr.Code)
	}
}

func TestLoadOrCreateToken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "token.local.json")
	first, err := loadOrCreateToken(path)
	if err != nil || len(first) < 16 {
		t.Fatalf("create: token=%q err=%v", first, err)
	}
	second, err := loadOrCreateToken(path)
	if err != nil || second != first {
		t.Fatalf("reload: token=%q err=%v, want %q", second, err, first)
	}
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("token file should be 0600, got %v (err %v)", st.Mode().Perm(), err)
	}
}

func TestResolveExportDir(t *testing.T) {
	root := t.TempDir()
	good := filepath.Join(root, "USER", "Client", "0", "Controls", "Mappings")
	if err := os.MkdirAll(good, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := resolveExportDir(good); err != nil || got != good {
		t.Fatalf("valid dir: got %q err %v", got, err)
	}

	other := filepath.Join(root, "somewhere")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, in := range map[string]string{
		"wrong folder":   other,
		"missing folder": filepath.Join(root, "Controls", "Mappings"),
		"relative path":  "Controls/Mappings",
		"empty":          "",
	} {
		if _, err := resolveExportDir(in); err == nil {
			t.Errorf("%s: expected an error for %q", name, in)
		}
	}
}
