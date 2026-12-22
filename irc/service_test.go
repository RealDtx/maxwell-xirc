package irc

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"

	"github.com/RealDtx/maxwell-irc/db"
	"github.com/RealDtx/maxwell-irc/internal/debug"
)

func (p *privmsgRecorder) Nick() string { return "me" }

func TestSendMessage_MasksServicePasswords(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	debug.Enabled = true
	defer func() { log.SetOutput(os.Stderr); debug.Enabled = false }()

	bus := NewEventBus()
	ch := bus.Subscribe()
	defer bus.Unsubscribe(ch)
	c := NewConnection(&db.Server{ID: 1}, nil, bus)
	wire := &privmsgRecorder{}
	c.client, c.status = wire, StatusConnected

	cases := []struct{ target, msg, echo string }{
		{"NickServ", "IDENTIFY changeme", "IDENTIFY ****"},
		{"nickserv@services.example.org", "identify me changeme", "identify ****"},
		{"ExampleBot,ChanServ", "IDENTIFY #c changeme", "IDENTIFY ****"},
		{"ExampleBot", "how do I identify files", "how do I identify files"},
		{"NickServ", "ID changeme", "ID ****"},
		{"NickServ", "group mynick changeme", "group ****"},
		{"#chan", "what is your id number", "what is your id number"},
	}
	for _, tc := range cases {
		wire.sent = nil
		logged.Reset()
		if err := c.SendMessage(tc.target, tc.msg); err != nil {
			t.Fatal(err)
		}
		if want := tc.target + " " + tc.msg; len(wire.sent) != 1 || wire.sent[0] != want {
			t.Errorf("wire = %q, want %q", wire.sent, want)
		}
		if got := (<-ch).Data.(map[string]string)["message"]; got != tc.echo {
			t.Errorf("%s: echo = %q, want %q", tc.target, got, tc.echo)
		}
		if tc.echo != tc.msg && strings.Contains(logged.String(), "changeme") {
			t.Errorf("%s: password in debug log: %s", tc.target, logged.String())
		}
	}
}

// A space ends the target on the wire, so "NickServ :DROP x" as a target would
// smuggle a service command past every target check.
func TestTargetWithSpaceRefused(t *testing.T) {
	c := NewConnection(&db.Server{ID: 1}, nil, NewEventBus())
	wire := &privmsgRecorder{}
	c.client, c.status = wire, StatusConnected

	if err := c.SendMessage("NickServ :IDENTIFY", "changeme"); err == nil {
		t.Error("SendMessage accepted a target with a space")
	}
	if err := c.RequestPack("NickServ :DROP me", 1, false); err == nil {
		t.Error("RequestPack accepted a nick with a space")
	}
	if len(wire.sent) != 0 {
		t.Errorf("sent %q", wire.sent)
	}
}
