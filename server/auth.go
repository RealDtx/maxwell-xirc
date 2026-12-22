package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"maps"
	"mime"
	"net"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/RealDtx/maxwell-irc/config"
	"github.com/RealDtx/maxwell-irc/db"
)

const (
	sessionCookie = "xirc_session"
	sessionTTL    = 30 * 24 * time.Hour
	touchEvery    = time.Hour
)

// Version is the build version (main.version), set at startup.
var Version = "dev"

type Principal struct {
	UserID   int64  `json:"-"`
	Username string `json:"username"`
	Role     string `json:"role"`
	Via      string `json:"via"` // "session" | "network"
}

func (p *Principal) IsAdmin() bool { return p != nil && p.Role == "admin" }

type ctxKey struct{}

func principalFrom(ctx context.Context) *Principal {
	p, _ := ctx.Value(ctxKey{}).(*Principal)
	return p
}

type Auth struct {
	store      db.Store
	policy     atomic.Pointer[authPolicy]
	cookiePath string
	limiter    *loginLimiter // Task 6
	// hostNets are the addresses the Docker host itself arrives from, set
	// only when the published port is bound to loopback (XIRC_DOCKER_BIND).
	hostNets []*net.IPNet

	refusedMu sync.Mutex
	refused   map[string]bool // host names already logged by logRefused
}

// authPolicy is the trusted-network login policy: which networks skip
// login, which proxies' X-Forwarded-For to believe, and the role granted to
// a trusted-network client. It's swapped as one unit via Auth.Update so a
// resolution in flight never mixes old proxies with new networks.
type authPolicy struct {
	trustedNets []*net.IPNet
	proxies     []*net.IPNet
	trustedRole string
	// allowedHosts are normalised names accepted besides the local ones.
	allowedHosts map[string]bool
}

var allowedHostRe = regexp.MustCompile(`^[a-z0-9_-]+(\.[a-z0-9_-]+)*$`)

func parsePolicy(cfg config.AuthConfig) (*authPolicy, error) {
	if cfg.TrustedRole != "admin" && cfg.TrustedRole != "user" {
		return nil, fmt.Errorf("auth.trusted_role must be admin or user, got %q", cfg.TrustedRole)
	}
	nets, err := parseCIDRs(cfg.TrustedNetworks)
	if err != nil {
		return nil, fmt.Errorf("auth.trusted_networks: %w", err)
	}
	proxies, err := parseCIDRs(cfg.TrustedProxies)
	if err != nil {
		return nil, fmt.Errorf("auth.trusted_proxies: %w", err)
	}
	hosts := map[string]bool{}
	for _, s := range cfg.AllowedHosts {
		h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), "."))
		if !allowedHostRe.MatchString(h) {
			return nil, fmt.Errorf("auth.allowed_hosts: %q is not a host name (no scheme, port, path or wildcard)", s)
		}
		hosts[h] = true
	}
	return &authPolicy{nets, proxies, cfg.TrustedRole, hosts}, nil
}

// equal reports whether two policies grant the same access; order, repeats
// and spelling in the lists don't count.
func (p *authPolicy) equal(q *authPolicy) bool {
	return p.trustedRole == q.trustedRole && maps.Equal(netSet(p.trustedNets), netSet(q.trustedNets)) &&
		maps.Equal(netSet(p.proxies), netSet(q.proxies)) && maps.Equal(p.allowedHosts, q.allowedHosts)
}

func netSet(nets []*net.IPNet) map[string]bool {
	set := map[string]bool{}
	for _, n := range nets {
		set[n.String()] = true
	}
	return set
}

// ParseAuthPolicy validates cfg exactly like NewAuth/Update, without
// building an Auth — for the settings handler to validate before persisting.
func ParseAuthPolicy(cfg config.AuthConfig) error {
	_, err := parsePolicy(cfg)
	return err
}

func parseCIDRs(list []string) ([]*net.IPNet, error) {
	var out []*net.IPNet
	for _, s := range list {
		if !strings.Contains(s, "/") {
			if ip := net.ParseIP(s); ip != nil && ip.To4() != nil {
				s += "/32"
			} else {
				s += "/128"
			}
		}
		_, n, err := net.ParseCIDR(s)
		if err != nil {
			return nil, fmt.Errorf("invalid CIDR %q: %w", s, err)
		}
		out = append(out, n)
	}
	return out, nil
}

func NewAuth(cfg config.AuthConfig, store db.Store, prefix string) (*Auth, error) {
	p, err := parsePolicy(cfg)
	if err != nil {
		return nil, err
	}
	path := strings.TrimRight(prefix, "/")
	if path == "" {
		path = "/"
	}
	a := &Auth{store: store, cookiePath: path, limiter: newLoginLimiter()}
	a.policy.Store(p)
	if routes, err := os.ReadFile("/proc/net/route"); err == nil {
		a.hostNets = dockerHostNets(os.Getenv("XIRC_DOCKER_BIND"), string(routes))
	}
	return a, nil
}

// dockerHostNets returns where the Docker host's own browser connects from,
// but only if bind (the published port's host address) is loopback: then
// nothing else can come in through the gateway. LAN-published ports (BIND=
// 0.0.0.0) get nil — on Docker Desktop every client arrives via the gateway.
func dockerHostNets(bind, routes string) []*net.IPNet {
	if ip := net.ParseIP(bind); ip == nil || !ip.IsLoopback() {
		return nil
	}
	// ponytail: Docker Desktop's default VM subnet; a custom one isn't detected.
	_, desktop, _ := net.ParseCIDR("192.168.65.0/24")
	nets := []*net.IPNet{desktop}
	for _, line := range strings.Split(routes, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || f[1] != "00000000" {
			continue
		}
		if g, err := strconv.ParseUint(f[2], 16, 32); err == nil && g != 0 {
			// little-endian hex, e.g. 010012AC = 172.18.0.1
			gw := net.IPv4(byte(g), byte(g>>8), byte(g>>16), byte(g>>24))
			nets = append(nets, &net.IPNet{IP: gw, Mask: net.CIDRMask(32, 32)})
		}
	}
	return nets
}

// Update swaps the trusted-network policy live; in-flight requests finish
// with the policy they started with.
func (a *Auth) Update(cfg config.AuthConfig) error {
	p, err := parsePolicy(cfg)
	if err != nil {
		return err
	}
	a.policy.Store(p)
	return nil
}

func inNets(ip net.IP, nets []*net.IPNet) bool {
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func remoteIP(r *http.Request) net.IP {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return net.ParseIP(host)
}

// clientIP believes X-Forwarded-For only from trusted proxies, and then takes
// the right-most hop that is not itself a trusted proxy (left entries are
// client-controlled).
func (a *Auth) clientIP(r *http.Request) net.IP {
	return clientIPFromProxies(r, a.policy.Load().proxies)
}

func clientIPFromProxies(r *http.Request, proxies []*net.IPNet) net.IP {
	ip := remoteIP(r)
	if ip == nil || !inNets(ip, proxies) {
		return ip
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		h := net.ParseIP(strings.TrimSpace(hops[i]))
		if h == nil {
			break
		}
		if !inNets(h, proxies) {
			return h
		}
	}
	return ip
}

func (a *Auth) isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	ip := remoteIP(r)
	if ip == nil || !inNets(ip, a.policy.Load().proxies) {
		return false
	}
	proto := r.Header.Values("X-Forwarded-Proto")
	if len(proto) == 0 {
		return false
	}
	// A client-sent first line can't set this: only the proxy-appended last
	// value (the hop closest to us) is believed.
	return strings.EqualFold(proto[len(proto)-1], "https")
}

func hashToken(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

// sessionPrincipal resolves the cookie to a user, sliding the expiry.
func (a *Auth) sessionPrincipal(r *http.Request) *Principal {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return nil
	}
	h := hashToken(c.Value)
	sess, err := a.store.GetSession(h)
	if err != nil || sess == nil {
		return nil
	}
	now := time.Now()
	if now.After(sess.ExpiresAt) {
		a.store.DeleteSession(h)
		return nil
	}
	u, err := a.store.GetUser(sess.UserID)
	if err != nil || u == nil {
		return nil
	}
	if sess.ExpiresAt.Sub(now) < sessionTTL-touchEvery {
		a.store.TouchSession(h, now.Add(sessionTTL))
	}
	return &Principal{UserID: u.ID, Username: u.Username, Role: u.Role, Via: "session"}
}

func (a *Auth) principal(r *http.Request) *Principal {
	if p := a.sessionPrincipal(r); p != nil {
		return p
	}
	// A proxy on the host also arrives via the gateway; it adds XFF, a local
	// browser doesn't (and a forged XFF only drops this privilege).
	if ip := remoteIP(r); ip != nil && inNets(ip, a.hostNets) && len(r.Header.Values("X-Forwarded-For")) == 0 && a.hostAllowed(r, a.policy.Load()) {
		return &Principal{Username: "host", Role: "admin", Via: "network"}
	}
	return a.networkPrincipal(r)
}

// hostName reduces a Host header to the name that is compared: no port, no
// brackets, no trailing dot, lower case.
func hostName(hostport string) string {
	h := hostport
	if host, _, err := net.SplitHostPort(hostport); err == nil {
		h = host
	}
	return strings.ToLower(strings.TrimSuffix(strings.Trim(h, "[]"), "."))
}

// localHost reports whether the Host header is one a public DNS record can't
// point at us: an IP literal, a single-label name or a reserved local suffix.
// Network trust has no cookie, so without this any website could rebind its
// own name to our address and act as the trusted client.
func localHost(hostport string) bool {
	h := hostName(hostport)
	if net.ParseIP(h) != nil || h != "" && !strings.Contains(h, ".") {
		return true
	}
	for _, suffix := range []string{".localhost", ".local", ".lan", ".internal", ".home.arpa"} {
		if strings.HasSuffix(h, suffix) {
			return true
		}
	}
	return false
}

// networkPrincipal checks the trusted-proxy and trusted-network rules
// against a single policy snapshot, loaded once, so a concurrent Update
// can't mix old proxies with new networks within one resolution.
func (a *Auth) networkPrincipal(r *http.Request) *Principal {
	p := a.policy.Load()
	ip := clientIPFromProxies(r, p.proxies)
	if ip == nil || !inNets(ip, p.trustedNets) {
		return nil
	}
	if !a.hostAllowed(r, p) {
		return nil
	}
	return &Principal{Username: "lan", Role: p.trustedRole, Via: "network"}
}

// hostAllowed reports whether a client that would skip the login may do so
// under this Host header, and logs the refusal if not.
func (a *Auth) hostAllowed(r *http.Request, p *authPolicy) bool {
	if localHost(r.Host) {
		return true
	}
	h := hostName(r.Host)
	if p.allowedHosts[h] {
		return true
	}
	a.logRefused(h)
	return false
}

const maxRefusedHosts = 100

// logRefused says, once per name, why a trusted client has to log in.
func (a *Auth) logRefused(h string) {
	if h == "" || len(h) > 253 {
		return
	}
	a.refusedMu.Lock()
	defer a.refusedMu.Unlock()
	// ponytail: the client picks the name, so the set is capped; after
	// maxRefusedHosts names nothing more is logged until a restart.
	if a.refused[h] || len(a.refused) >= maxRefusedHosts {
		return
	}
	if a.refused == nil {
		a.refused = map[string]bool{}
	}
	a.refused[h] = true
	log.Printf("network login refused for host %q: add it to auth.allowed_hosts", h)
}

// anonymousOK lists what a not-logged-in client may reach. Static assets are
// everything outside /api/ and /ws (the SPA draws the login screen itself).
func anonymousOK(path string) bool {
	switch path {
	case "/api/health", "/api/auth/login", "/api/auth/me", "/api/auth/setup", "/api/auth/logout":
		return true
	}
	return !strings.HasPrefix(path, "/api/") && path != "/ws"
}

// bodyLimit is the default cap on a request body. The paths returning 0 set
// their own, larger limit in the handler.
func bodyLimit(path string) int64 {
	switch path {
	case "/api/index/import", "/api/files/text", "/api/config/import/preview", "/api/config/import/apply":
		return 0
	}
	return 1 << 20
}

type rule struct {
	prefix     string
	nonGetOnly bool
}

// adminRules mirrors the permission table in the spec. Prefix match on
// path segments: "/api/servers" covers "/api/servers" and "/api/servers/…".
var adminRules = []rule{
	{"/api/irc/raw", false}, {"/api/irc/connect", false}, {"/api/irc/disconnect", false}, {"/api/irc/join", false},
	{"/api/servers", true}, {"/api/realms", true}, {"/api/library", true},
	{"/api/search/patterns", false}, {"/api/search/unmatched", false},
	{"/api/index/clear", false}, {"/api/index/export", false}, {"/api/index/import", false}, {"/api/errors", false}, {"/api/users", false}, {"/api/setup", false},
	{"/api/capabilities/recheck", false}, {"/api/browse", false},
	{"/api/files", true},
	{"/api/downloads/delete", false}, {"/api/downloads/clear", false},
	{"/api/downloads/set-target", false}, {"/api/downloads/move", false},
	{"/api/discovery", false}, {"/api/settings", false}, {"/api/config", false},
}

func adminOnly(method, path string) bool {
	if strings.HasSuffix(path, "/auth-password") { // reveals a credential, even on GET
		return true
	}
	if path == "/api/library/preview" { // read-only POST under an admin-write prefix
		return false
	}
	for _, r := range adminRules {
		if path != r.prefix && !strings.HasPrefix(path, r.prefix+"/") {
			continue
		}
		if r.nonGetOnly && (method == http.MethodGet || method == http.MethodHead) {
			return false
		}
		return true
	}
	return false
}

func (a *Auth) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "same-origin")
		if limit := bodyLimit(r.URL.Path); limit > 0 {
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		// CSRF: browsers can only send JSON cross-origin after a CORS
		// preflight, which we never answer — so requiring JSON on writes
		// blocks form/text-plain attacks, including against LAN principals
		// that have no cookie to protect them.
		if strings.HasPrefix(r.URL.Path, "/api/") && (r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch) {
			if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
				writeError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
				return
			}
		}
		p := a.principal(r)
		if p == nil && !anonymousOK(r.URL.Path) {
			writeError(w, http.StatusUnauthorized, "login required")
			return
		}
		if adminOnly(r.Method, r.URL.Path) && !p.IsAdmin() {
			if p == nil {
				writeError(w, http.StatusUnauthorized, "login required")
			} else {
				writeError(w, http.StatusForbidden, "admin only")
			}
			return
		}
		if p != nil {
			r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, p))
		}
		next.ServeHTTP(w, r)
	})
}

func logAuthConfig(a *Auth) {
	if len(a.hostNets) > 0 {
		log.Printf("auth: port bound to loopback, the Docker host's browser is admin without login")
	}
	p := a.policy.Load()
	if len(p.trustedNets) == 0 {
		log.Printf("auth: login required for all clients")
	} else {
		log.Printf("auth: %d trusted network(s) skip login as role %q", len(p.trustedNets), p.trustedRole)
	}
}
