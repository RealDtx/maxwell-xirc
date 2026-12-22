package irc

import (
	"slices"
	"strings"
	"testing"
)

// registered returns a Connection the server has welcomed as "me".
func registered(t *testing.T, bus *EventBus) (*Connection, *fakeIRCd, *fakePeer) {
	t.Helper()
	c, srv := newFakeConnection(t, bus)
	p := srv.accept(t)
	p.deliver(t, ":srv 001 me :Welcome")
	return c, srv, p
}

// /nick to a taken nick: the server keeps our old one, and so must we.
func TestNickInUseAfterRegistrationKeepsNick(t *testing.T) {
	bus := NewEventBus()
	c, _, p := registered(t, bus)
	events := bus.Subscribe(EventIRCMessage)
	if err := c.SendRaw("NICK taken"); err != nil {
		t.Fatal(err)
	}
	const refusal = ":srv 433 me taken :Nickname is already in use"
	for _, l := range p.deliver(t, refusal) {
		if l != "NICK taken" {
			t.Errorf("client sent %q", l)
		}
	}
	if n := c.client.Nick(); n != "me" {
		t.Errorf("nick = %q, want me", n)
	}
	shown := false
	for len(events) > 0 {
		ev := <-events
		data := ev.Data.(map[string]string)
		shown = shown || ev.Channel == "" && data["type"] == "raw" && data["message"] == refusal
	}
	if !shown {
		t.Error("the refusal is not in the server stream")
	}
}

func TestOwnNickChangeIsFollowed(t *testing.T) {
	for name, tc := range map[string]struct {
		lines []string
		want  string
	}{
		"as trailing":            {[]string{":me!u@h NICK :other"}, "other"},
		"as parameter":           {[]string{":me!u@h NICK other"}, "other"},
		"prefix in another case": {[]string{":ME!u@h NICK :other"}, "other"},
		"twice":                  {[]string{":me!u@h NICK :other", ":other!u@h NICK :third"}, "third"},
		"somebody else's":        {[]string{":you!u@h NICK :other"}, "me"},
	} {
		t.Run(name, func(t *testing.T) {
			bus := NewEventBus()
			c, _, p := registered(t, bus)
			p.deliver(t, append(tc.lines, ":"+tc.want+"!u@h JOIN :#chan")...)
			if n := c.client.Nick(); n != tc.want {
				t.Errorf("nick = %q, want %q", n, tc.want)
			}
			if !c.IsInChannel("#chan") {
				t.Error("own JOIN not recognised")
			}
		})
	}
}

// 001 names the nick the server really gave us.
func TestNickFromWelcomeIsAdopted(t *testing.T) {
	c, srv := newFakeConnection(t, NewEventBus())
	p := srv.accept(t)
	p.deliver(t, ":srv 001 me2 :Welcome", ":me2!u@h JOIN :#chan")
	if n := c.client.Nick(); n != "me2" {
		t.Errorf("nick = %q, want me2", n)
	}
	if !c.IsInChannel("#chan") {
		t.Error("own JOIN not recognised")
	}
}

// Services may rename right after the welcome; the next connection starts with
// the configured nick again, and our echoed messages carry the current one.
func TestForcedRenameThenReconnect(t *testing.T) {
	bus := NewEventBus()
	c, srv := newFakeConnection(t, bus)
	p := srv.accept(t)
	p.deliver(t, ":srv 001 me :Welcome", ":me!u@h NICK :Guest1")
	if n := c.client.Nick(); n != "Guest1" {
		t.Errorf("nick = %q, want Guest1", n)
	}
	events := bus.Subscribe(EventIRCMessage)
	if err := c.SendMessage("#chan", "hi"); err != nil {
		t.Fatal(err)
	}
	if ev := <-events; ev.Nick != "Guest1" {
		t.Errorf("echo nick = %q, want Guest1", ev.Nick)
	}

	p.Close()
	next := srv.accept(t)
	var first []string
	for len(first) < 2 {
		first = append(first, next.line(t))
	}
	if !slices.ContainsFunc(first, func(l string) bool { return l == "NICK me" }) {
		t.Errorf("reconnected with %q", strings.Join(first, " | "))
	}
}
