package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const (
	tokenCookie = "sc_hub_token"
	tokenHeader = "X-Hub-Token"

	// Largest WebSocket frame accepted from any client. Real messages are a few hundred bytes.
	wsReadLimit = 64 << 10
)

// accessGuard protects the HTTP and WebSocket API.
//
// Browsers are kept out with Host and Origin checks, which stop other websites
// (CSRF, cross-site WebSockets, DNS rebinding) from driving the cockpit. Machines on
// the LAN need the shared token; loopback clients are trusted.
type accessGuard struct {
	token        string // empty disables the LAN token check
	allowedHosts map[string]bool
}

func newAccessGuard(token, extraHosts string) *accessGuard {
	g := &accessGuard{token: token, allowedHosts: map[string]bool{}}
	for _, h := range strings.Split(extraHosts, ",") {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			g.allowedHosts[h] = true
		}
	}
	return g
}

// loadOrCreateToken reads the saved LAN token, or generates and saves a new one.
func loadOrCreateToken(path string) (string, error) {
	type tokenFile struct {
		Token string `json:"token"`
	}
	if b, err := os.ReadFile(path); err == nil {
		var tf tokenFile
		if json.Unmarshal(b, &tf) == nil && len(tf.Token) >= 16 {
			return tf.Token, nil
		}
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(raw)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	b, err := json.Marshal(tokenFile{Token: tok})
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return "", err
	}
	return tok, nil
}

func hostOnly(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return strings.ToLower(h)
	}
	return strings.ToLower(strings.Trim(hostport, "[]"))
}

// hostAllowed accepts IP literals, localhost and any -allow-host names. Anything else
// is how a DNS-rebinding page would reach us.
func (g *accessGuard) hostAllowed(hostport string) bool {
	h := hostOnly(hostport)
	return h == "localhost" || net.ParseIP(h) != nil || g.allowedHosts[h]
}

func sameOrigin(origin, host string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, host)
}

// originAllowed lets through requests with no Origin header (non-browser clients and
// same-origin GETs) and requests whose Origin is the host they were sent to.
func originAllowed(r *http.Request) bool {
	o := r.Header.Get("Origin")
	return o == "" || sameOrigin(o, r.Host)
}

func isLoopbackAddr(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (g *accessGuard) tokenOK(s string) bool {
	return g.token != "" && subtle.ConstantTimeCompare([]byte(s), []byte(g.token)) == 1
}

func presentedToken(r *http.Request) string {
	if t := r.Header.Get(tokenHeader); t != "" {
		return t
	}
	if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Bearer ") {
		return strings.TrimPrefix(a, "Bearer ")
	}
	if c, err := r.Cookie(tokenCookie); err == nil {
		return c.Value
	}
	return ""
}

// Wrap applies the guard to every request.
func (g *accessGuard) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !g.hostAllowed(r.Host) {
			http.Error(w, "host not allowed (add it with -allow-host)", http.StatusForbidden)
			return
		}
		if !originAllowed(r) {
			http.Error(w, "cross-origin request refused", http.StatusForbidden)
			return
		}
		if g.token != "" && !isLoopbackAddr(r.RemoteAddr) {
			// Visiting any page with ?token=... stores the token in a cookie so the
			// UI's own fetch/WebSocket calls are authorised from then on.
			if q := r.URL.Query().Get("token"); g.tokenOK(q) {
				http.SetCookie(w, &http.Cookie{
					Name:     tokenCookie,
					Value:    q,
					Path:     "/",
					HttpOnly: true,
					SameSite: http.SameSiteStrictMode,
					MaxAge:   365 * 24 * 3600,
				})
				clean := *r.URL
				qs := clean.Query()
				qs.Del("token")
				clean.RawQuery = qs.Encode()
				http.Redirect(w, r, clean.RequestURI(), http.StatusSeeOther)
				return
			}
			if !g.tokenOK(presentedToken(r)) {
				http.Error(w, "unauthorised: open the URL printed at startup (it ends in ?token=...)", http.StatusUnauthorized)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// resolveExportDir checks the folder the HOSAS XML export is allowed to write to. The
// filename is already fixed by SCExportFilename, so the folder is the only thing the
// caller controls: it must be an existing Star Citizen Controls/Mappings directory.
func resolveExportDir(raw string) (string, error) {
	dir := strings.TrimSpace(raw)
	if strings.HasPrefix(dir, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", errors.New("cannot determine home directory")
		}
		dir = filepath.Join(home, dir[2:])
	}
	dir = filepath.Clean(dir)
	if !filepath.IsAbs(dir) {
		return "", errors.New("path must be absolute or start with ~/")
	}
	if !strings.EqualFold(filepath.Base(dir), "Mappings") ||
		!strings.EqualFold(filepath.Base(filepath.Dir(dir)), "Controls") {
		return "", errors.New("folder must be Star Citizen's .../Controls/Mappings directory")
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return "", errors.New("folder does not exist: " + dir)
	}
	return dir, nil
}
