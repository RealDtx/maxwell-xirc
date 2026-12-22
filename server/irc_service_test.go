package server

import (
	"net/http"
	"testing"

	"github.com/RealDtx/maxwell-irc/config"
)

func TestSendMessageToServiceNeedsAdmin(t *testing.T) {
	for _, role := range []string{"user", "admin"} {
		srv, _ := newAuthTestServer(t, config.AuthConfig{TrustedNetworks: []string{"192.168.0.0/16"}, TrustedRole: role})
		send := func(target string) int {
			return do(srv, "POST", "/api/irc/message", "192.168.1.5:1234",
				map[string]string{"Content-Type": "application/json"},
				`{"server_id":999,"target":"`+target+`","message":"IDENTIFY changeme"}`).Code
		}
		// Server 999 does not exist: whatever passes the role check gets 400.
		want := http.StatusBadRequest
		if role == "user" {
			want = http.StatusForbidden
		}
		for _, target := range []string{"NickServ", "chanserv", "NickServ@services.example.org"} {
			if got := send(target); got != want {
				t.Errorf("%s -> %s: status %d, want %d", role, target, got, want)
			}
		}
		if got := send("ExampleBot"); got != http.StatusBadRequest {
			t.Errorf("%s -> ExampleBot: status %d, want 400", role, got)
		}
	}
}
