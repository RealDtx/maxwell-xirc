package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/RealDtx/maxwell-irc/config"
	"github.com/RealDtx/maxwell-irc/db"
	"github.com/RealDtx/maxwell-irc/irc"
	wsPkg "github.com/RealDtx/maxwell-irc/ws"
	"github.com/gorilla/websocket"
)

// wsFixture is a server with auth and a live hub: admin "root" (id 1) and
// users "bob" (id 2) and "eve" (id 3).
type wsFixture struct {
	t     *testing.T
	srv   *Server
	store db.Store
	bus   *irc.EventBus
	url   string
}

func newWSFixture(t *testing.T) *wsFixture {
	t.Helper()
	srv, store := newAuthTestServer(t, config.AuthConfig{})
	bus := irc.NewEventBus()
	srv.wsHub = wsPkg.NewHub(bus)
	srv.wsHub.Start()
	t.Cleanup(srv.wsHub.Stop)
	for _, name := range []string{"root", "bob", "eve"} {
		role := "user"
		if name == "root" {
			role = "admin"
		}
		if err := store.CreateUser(&db.User{Username: name, Role: role, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return &wsFixture{t, srv, store, bus, "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"}
}

// login returns the request headers of a new session.
func (f *wsFixture) login(name string) map[string]string {
	f.t.Helper()
	u, err := f.store.GetUserByName(name)
	if err != nil || u == nil {
		f.t.Fatalf("user %s: %v", name, err)
	}
	w := httptest.NewRecorder()
	if err := f.srv.auth.startSession(w, httptest.NewRequest("GET", "/", nil), u); err != nil {
		f.t.Fatal(err)
	}
	c := w.Result().Cookies()[0]
	return map[string]string{"Cookie": c.Name + "=" + c.Value, "Content-Type": "application/json"}
}

// dial opens a socket and waits until the hub has it.
func (f *wsFixture) dial(hdr map[string]string) *websocket.Conn {
	f.t.Helper()
	n := f.srv.wsHub.ClientCount()
	h := http.Header{}
	for k, v := range hdr {
		h.Set(k, v)
	}
	conn, _, err := websocket.DefaultDialer.Dial(f.url, h)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { conn.Close() })
	for deadline := time.Now().Add(time.Second); f.srv.wsHub.ClientCount() != n+1; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			f.t.Fatal("client never registered")
		}
	}
	return conn
}

func (f *wsFixture) call(method, path string, hdr map[string]string, body string) {
	f.t.Helper()
	if w := do(f.srv, method, path, "203.0.113.9:1", hdr, body); w.Code != http.StatusOK {
		f.t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
	}
}

// received reads events up to and including the closing "notification".
func (f *wsFixture) received(conn *websocket.Conn) string {
	f.t.Helper()
	var types []string
	conn.SetReadDeadline(time.Now().Add(time.Second))
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			f.t.Fatalf("after %v: %v", types, err)
		}
		var ev irc.Event
		if err := json.Unmarshal(data, &ev); err != nil {
			f.t.Fatal(err)
		}
		types = append(types, string(ev.Type))
		if ev.Type == irc.EventNotification {
			return strings.Join(types, " ")
		}
	}
}

func wantClosed(t *testing.T, conn *websocket.Conn, code int) {
	t.Helper()
	conn.SetReadDeadline(time.Now().Add(time.Second))
	_, _, err := conn.ReadMessage()
	var ce *websocket.CloseError
	if !errors.As(err, &ce) || ce.Code != code {
		t.Errorf("want close %d, got %v", code, err)
	}
}

func TestWebSocketFiltersAdminEvents(t *testing.T) {
	f := newWSFixture(t)
	admin, user := f.dial(f.login("root")), f.dial(f.login("bob"))
	for _, typ := range []irc.EventType{irc.EventDownloadStatus, irc.EventError, irc.EventDiscovery, irc.EventFileExtract, irc.EventNotification} {
		f.bus.Publish(irc.Event{Type: typ})
	}
	if got, want := f.received(admin), "download_status error_event discovery file_extract notification"; got != want {
		t.Errorf("admin got %q, want %q", got, want)
	}
	if got, want := f.received(user), "download_status notification"; got != want {
		t.Errorf("user got %q, want %q", got, want)
	}
}

func TestWebSocketClosedWhenUserAccessEnds(t *testing.T) {
	for name, end := range map[string]func(f *wsFixture, bob, root map[string]string){
		"logout": func(f *wsFixture, bob, _ map[string]string) {
			f.call("POST", "/api/auth/logout", bob, `{}`)
		},
		"role change": func(f *wsFixture, _, root map[string]string) {
			f.call("PUT", "/api/users/2", root, `{"role":"admin"}`)
		},
		"password reset": func(f *wsFixture, _, root map[string]string) {
			f.call("PUT", "/api/users/2", root, `{"password":"changeme"}`)
		},
		"deletion": func(f *wsFixture, _, root map[string]string) {
			f.call("DELETE", "/api/users/2", root, "")
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newWSFixture(t)
			f.t = t
			bob, root := f.login("bob"), f.login("root")
			bobConn, rootConn, eveConn := f.dial(bob), f.dial(root), f.dial(f.login("eve"))

			end(f, bob, root)

			wantClosed(t, bobConn, websocket.ClosePolicyViolation)
			f.bus.Publish(irc.Event{Type: irc.EventNotification})
			for _, other := range []*websocket.Conn{rootConn, eveConn} {
				f.received(other)
			}
			if n := f.srv.wsHub.ClientCount(); n != 2 {
				t.Errorf("clients left: %d, want 2", n)
			}
		})
	}
}

// Access can end between the middleware and the hub registration; such a
// socket missed the kick and has to be caught by a second check.
func TestWebSocketSessionRevokedDuringUpgrade(t *testing.T) {
	f := newWSFixture(t)
	stale := &Principal{UserID: 2, Username: "bob", Role: "admin", Via: "session"}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.srv.handleWebSocket(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, stale)))
	}))
	defer ts.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(ts.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	wantClosed(t, conn, websocket.CloseAbnormalClosure)
}

func TestWebSocketReadLimit(t *testing.T) {
	f := newWSFixture(t)
	conn := f.dial(f.login("bob"))
	if err := conn.WriteMessage(websocket.TextMessage, make([]byte, 5000)); err != nil {
		t.Fatal(err)
	}
	wantClosed(t, conn, websocket.CloseMessageTooBig)
}

// newWSSettingsFixture is newSettingsTestServer (10.0.0.0/8 is admin without
// login) with a live hub. The dialer comes from 127.0.0.1, a trusted proxy,
// so X-Forwarded-For puts it on the trusted network.
func newWSSettingsFixture(t *testing.T) (f *wsFixture, network, session *websocket.Conn) {
	t.Helper()
	srv, _, _ := newSettingsTestServer(t, 3)
	bus := irc.NewEventBus()
	srv.wsHub = wsPkg.NewHub(bus)
	srv.wsHub.Start()
	t.Cleanup(srv.wsHub.Stop)
	if err := srv.store.CreateUser(&db.User{Username: "bob", Role: "user", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	f = &wsFixture{t, srv, srv.store, bus, "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"}
	return f, f.dial(map[string]string{"X-Forwarded-For": "10.0.0.1"}), f.dial(f.login("bob"))
}

func (f *wsFixture) saveSettings(body string) {
	f.t.Helper()
	if w := adminDo(f.t, f.srv, "PUT", "/api/settings", body); w.Code != http.StatusOK {
		f.t.Fatalf("PUT %s: %d %s", body, w.Code, w.Body.String())
	}
}

func TestWebSocketPolicyChangeClosesNetworkClients(t *testing.T) {
	for name, body := range map[string]string{
		"networks":      `{"auth": {"trusted_networks": ["192.168.0.0/16"]}}`,
		"proxies":       `{"auth": {"trusted_proxies": []}}`,
		"role":          `{"auth": {"trusted_role": "user"}}`,
		"allowed hosts": `{"auth": {"allowed_hosts": ["xirc.example.org"]}}`,
	} {
		t.Run(name, func(t *testing.T) {
			f, network, session := newWSSettingsFixture(t)
			f.saveSettings(body)
			wantClosed(t, network, websocket.ClosePolicyViolation)
			f.bus.Publish(irc.Event{Type: irc.EventNotification})
			f.received(session)
		})
	}
}

func TestWebSocketUnchangedPolicyKeepsClients(t *testing.T) {
	f, network, session := newWSSettingsFixture(t)
	for _, body := range []string{
		`{"downloads": {"max_concurrent": 5}}`,
		// The same policy in other words.
		`{"auth": {"trusted_networks": ["10.0.0.0/8", "10.0.0.0/8"], "trusted_role": "admin", "trusted_proxies": ["::1", "127.0.0.1/32"], "allowed_hosts": []}}`,
	} {
		f.saveSettings(body)
	}
	f.bus.Publish(irc.Event{Type: irc.EventNotification})
	f.received(network)
	f.received(session)
}

// The policy changes after the middleware let the upgrade in, but before the
// hub knows the client, so the kick can't reach it.
func TestWebSocketPolicyChangedDuringUpgrade(t *testing.T) {
	f, _, _ := newWSSettingsFixture(t)
	ts := httptest.NewServer(f.srv.auth.middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := f.srv.auth.Update(config.AuthConfig{TrustedRole: "admin"}); err != nil {
			t.Error(err)
		}
		f.srv.handleWebSocket(w, r)
	})))
	defer ts.Close()
	// Straight from the loopback address, trusted only until Update.
	if err := f.srv.auth.Update(config.AuthConfig{TrustedRole: "admin", TrustedNetworks: []string{"127.0.0.0/8"}}); err != nil {
		t.Fatal(err)
	}
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(ts.URL, "http")+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	wantClosed(t, conn, websocket.CloseAbnormalClosure)
}
