package server

import (
	"bytes"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/RealDtx/maxwell-irc/config"
)

func TestForeignHostGetsNetworkAdmin(t *testing.T) {
	_, store, done := newTestServerWithEngine(t)
	defer done()
	a, err := NewAuth(config.AuthConfig{TrustedNetworks: []string{"127.0.0.0/8"}, TrustedRole: "admin"}, store, "")
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/api/servers", nil)
	r.RemoteAddr = "127.0.0.1:5000"
	r.Host = "attacker.example"
	if p := a.principal(r); p.IsAdmin() {
		t.Errorf("Host attacker.example resolves to %+v", *p)
	}
}

func TestLocalHost(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1": true, "127.0.0.1:8085": true, "192.168.1.5:8085": true,
		"[::1]": true, "[::1]:8085": true, "[2001:db8::7]:8085": true,
		"localhost": true, "LOCALHOST": true, "localhost.": true, "localhost.:8085": true,
		"nas": true, "NAS:8085": true,
		"maxwell.local": true, "Maxwell.LOCAL.:8085": true, "x.localhost": true,
		"pi.lan": true, "svc.internal": true, "pi.home.arpa": true,

		"": false, ":8085": false, ".": false,
		"example.com": false, "example.com:8085": false, "EXAMPLE.COM.": false,
		"local.example.com": false, "localhost.attacker.example": false,
		"LOCALHOST.ATTACKER.EXAMPLE:8085": false, "maxwell.local.attacker.example": false,
		"127.0.0.1.attacker.example": false, "evillocalhost.com": false,
	}
	for host, want := range cases {
		if got := localHost(host); got != want {
			t.Errorf("localHost(%q) = %v, want %v", host, got, want)
		}
	}
}

// doHost is do() with a chosen Host header (Header.Set can't set it).
func doHost(srv *Server, method, path, remote, host string, hdr map[string]string, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr, r.Host = remote, host
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, r)
	return w
}

func TestDockerHostRuleNeedsLocalHost(t *testing.T) {
	srv, _ := newAuthTestServer(t, config.AuthConfig{})
	srv.auth.hostNets = dockerHostNets("127.0.0.1", "eth0\t00000000\t010012AC\t0003\n")
	if w := doHost(srv, "GET", "/api/users", "172.18.0.1:5000", "localhost:8085", nil, ""); w.Code != http.StatusOK {
		t.Errorf("localhost: got %d want 200", w.Code)
	}
	if w := doHost(srv, "GET", "/api/users", "172.18.0.1:5000", "attacker.example", nil, ""); w.Code != http.StatusUnauthorized {
		t.Errorf("foreign host: got %d want 401", w.Code)
	}
}

func TestPasswordLoginWorksUnderAnyHost(t *testing.T) {
	srv, store := newAuthTestServer(t, config.AuthConfig{})
	if err := CreateOrResetAdmin(store, "bob", "changeme"); err != nil {
		t.Fatal(err)
	}
	json := map[string]string{"Content-Type": "application/json"}
	w := doHost(srv, "POST", "/api/auth/login", "203.0.113.9:1", "xirc.example.org", json, `{"username":"bob","password":"changeme"}`)
	if w.Code != http.StatusOK || len(w.Result().Cookies()) != 1 {
		t.Fatalf("login: %d %s", w.Code, w.Body.String())
	}
	c := w.Result().Cookies()[0]
	hdr := map[string]string{"Cookie": c.Name + "=" + c.Value}
	if w := doHost(srv, "GET", "/api/downloads", "203.0.113.9:1", "xirc.example.org", hdr, ""); w.Code != http.StatusOK {
		t.Errorf("session under foreign host: %d", w.Code)
	}
}

// lanPolicy trusts 192.168.0.0/16 and the given host names.
func lanPolicy(hosts ...string) config.AuthConfig {
	return config.AuthConfig{TrustedNetworks: []string{"192.168.0.0/16"}, TrustedRole: "user", AllowedHosts: hosts}
}

func lanRequest(host string) *http.Request {
	r := httptest.NewRequest("GET", "/api/downloads", nil)
	r.RemoteAddr, r.Host = "192.168.1.5:1234", host
	return r
}

func TestAllowedHostsGrantNetworkLogin(t *testing.T) {
	a, err := NewAuth(lanPolicy("xirc.example.org", " Other.Example.COM. "), nil, "")
	if err != nil {
		t.Fatal(err)
	}
	for host, want := range map[string]bool{
		"xirc.example.org": true, "XIRC.Example.ORG:8085": true, "xirc.example.org.": true,
		"other.example.com": true, "nas": true, "[::1]:8085": true,
		"": false, "attacker.example": false, "example.org": false,
		"sub.xirc.example.org": false, "xirc.example.org.attacker.example": false,
	} {
		if got := a.networkPrincipal(lanRequest(host)) != nil; got != want {
			t.Errorf("host %q: trusted = %v, want %v", host, got, want)
		}
	}
	if err := a.Update(lanPolicy()); err != nil {
		t.Fatal(err)
	}
	if p := a.networkPrincipal(lanRequest("xirc.example.org")); p != nil {
		t.Errorf("after removing the name: %+v", p)
	}
}

func TestAllowedHostsValidation(t *testing.T) {
	for _, bad := range []string{"", " ", ".", "http://xirc.example.org", "xirc.example.org:8085",
		"xirc.example.org/xirc", "*.example.org", "a b", "a..b"} {
		err := ParseAuthPolicy(lanPolicy(bad))
		if err == nil || !strings.Contains(err.Error(), "auth.allowed_hosts") {
			t.Errorf("%q: got %v, want an auth.allowed_hosts error", bad, err)
		}
	}
	if err := ParseAuthPolicy(lanPolicy("xirc.example.org", "my_nas.example.org", "xn--bcher-kva.example")); err != nil {
		t.Errorf("valid names rejected: %v", err)
	}
}

func TestRefusedHostLoggedOncePerName(t *testing.T) {
	a, err := NewAuth(lanPolicy(), nil, "")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)

	outsider := lanRequest("outsider.example")
	outsider.RemoteAddr = "203.0.113.9:1"
	a.networkPrincipal(outsider)
	a.networkPrincipal(lanRequest(""))
	if buf.Len() != 0 {
		t.Errorf("untrusted client or empty host logged: %s", buf.String())
	}
	for _, h := range []string{"xirc.example.org", "xirc.example.org", "XIRC.example.org.:8085"} {
		a.networkPrincipal(lanRequest(h))
	}
	want := `network login refused for host "xirc.example.org": add it to auth.allowed_hosts`
	if strings.Count(buf.String(), want) != 1 || strings.Count(buf.String(), "\n") != 1 {
		t.Errorf("want one line %q, got:\n%s", want, buf.String())
	}
	// A page rebinding ever new names must not grow the memory or the log for ever.
	buf.Reset()
	for i := 0; i < 500; i++ {
		a.networkPrincipal(lanRequest(fmt.Sprintf("h%d.attacker.example", i)))
	}
	if n := strings.Count(buf.String(), "\n"); n > 100 {
		t.Errorf("%d log lines, want at most 100", n)
	}
}

func TestSettingsPut_AllowedHosts(t *testing.T) {
	srv, cfg, configPath := newSettingsTestServer(t, 3)
	lan := func() int {
		return doHost(srv, "GET", "/api/downloads", "10.0.0.1:1", "xirc.example.org", nil, "").Code
	}
	if code := lan(); code != http.StatusUnauthorized {
		t.Fatalf("before: got %d want 401", code)
	}
	if w := adminDo(t, srv, "PUT", "/api/settings", `{"auth": {"allowed_hosts": ["xirc.example.org"]}}`); w.Code != 200 {
		t.Fatalf("PUT: %d %s", w.Code, w.Body.String())
	}
	if code := lan(); code != http.StatusOK {
		t.Errorf("after: got %d want 200", code)
	}
	// Omitted keeps the value.
	w := adminDo(t, srv, "PUT", "/api/settings", `{"auth": {"trusted_role": "admin"}}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"allowed_hosts":["xirc.example.org"]`) {
		t.Errorf("PUT without allowed_hosts: %d %s", w.Code, w.Body.String())
	}
	loaded, err := config.Load(configPath)
	if err != nil || len(loaded.Auth.AllowedHosts) != 1 || loaded.Auth.AllowedHosts[0] != "xirc.example.org" {
		t.Fatalf("persisted: %v, %+v", err, loaded)
	}
	w = adminDo(t, srv, "PUT", "/api/settings", `{"auth": {"allowed_hosts": ["http://bad"]}}`)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "auth.allowed_hosts") {
		t.Errorf("invalid name: %d %s", w.Code, w.Body.String())
	}
	if got := cfg.Auth.AllowedHosts; len(got) != 1 || got[0] != "xirc.example.org" {
		t.Errorf("rejected PUT mutated live allowed_hosts: %v", got)
	}
}

func TestDockerHostRuleAllowedHosts(t *testing.T) {
	srv, _ := newAuthTestServer(t, config.AuthConfig{AllowedHosts: []string{"xirc.example.org"}})
	srv.auth.hostNets = dockerHostNets("127.0.0.1", "eth0\t00000000\t010012AC\t0003\n")
	get := func(host string, hdr map[string]string) int {
		return doHost(srv, "GET", "/api/users", "172.18.0.1:5000", host, hdr, "").Code
	}
	if code := get("XIRC.example.org.:8085", nil); code != http.StatusOK {
		t.Errorf("listed name: got %d want 200", code)
	}
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	get("proxied.example", map[string]string{"X-Forwarded-For": "203.0.113.9"})
	if buf.Len() != 0 {
		t.Errorf("a proxied request is not the host's browser: %s", buf.String())
	}
	for range 2 {
		if code := get("other.example.org", nil); code != http.StatusUnauthorized {
			t.Errorf("unlisted name: got %d want 401", code)
		}
	}
	want := `network login refused for host "other.example.org": add it to auth.allowed_hosts`
	if strings.Count(buf.String(), want) != 1 {
		t.Errorf("want one line %q, got:\n%s", want, buf.String())
	}
}
