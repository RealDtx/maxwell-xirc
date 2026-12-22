package ws

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/RealDtx/maxwell-irc/irc"
)

func TestHub_BroadcastsEvents(t *testing.T) {
	bus := irc.NewEventBus()
	hub := NewHub(bus)
	hub.Start()
	defer hub.Stop()

	clientCh := make(chan []byte, 10)
	hub.Register(clientCh, 0, true)
	defer hub.Unregister(clientCh)

	bus.Publish(irc.Event{
		Type:     irc.EventIRCMessage,
		ServerID: 1,
		Channel:  "#test",
		Data:     "hello",
	})

	select {
	case msg := <-clientCh:
		var ev irc.Event
		if err := json.Unmarshal(msg, &ev); err != nil {
			t.Fatalf("failed to unmarshal: %v", err)
		}
		if ev.Type != irc.EventIRCMessage {
			t.Errorf("expected type irc_message, got %s", ev.Type)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for broadcast")
	}
}

func TestHub_MultipleClients(t *testing.T) {
	bus := irc.NewEventBus()
	hub := NewHub(bus)
	hub.Start()
	defer hub.Stop()

	ch1 := make(chan []byte, 10)
	ch2 := make(chan []byte, 10)
	hub.Register(ch1, 0, true)
	hub.Register(ch2, 0, true)
	defer hub.Unregister(ch1)
	defer hub.Unregister(ch2)

	bus.Publish(irc.Event{Type: irc.EventNotification, Data: "test"})

	for _, ch := range []chan []byte{ch1, ch2} {
		select {
		case <-ch:
			// Good
		case <-time.After(time.Second):
			t.Fatal("timed out")
		}
	}
}

func TestHub_UnregisterStopsReceiving(t *testing.T) {
	bus := irc.NewEventBus()
	hub := NewHub(bus)
	hub.Start()
	defer hub.Stop()

	ch := make(chan []byte, 10)
	hub.Register(ch, 0, true)
	hub.Unregister(ch)

	bus.Publish(irc.Event{Type: irc.EventNotification, Data: "test"})

	time.Sleep(100 * time.Millisecond)
	select {
	case <-ch:
		t.Error("received after unregister")
	default:
		// Good
	}
}

func TestHub_ClientCount(t *testing.T) {
	bus := irc.NewEventBus()
	hub := NewHub(bus)
	hub.Start()
	defer hub.Stop()

	if hub.ClientCount() != 0 {
		t.Errorf("expected 0 clients initially, got %d", hub.ClientCount())
	}

	ch1 := make(chan []byte, 10)
	ch2 := make(chan []byte, 10)
	hub.Register(ch1, 0, true)
	if hub.ClientCount() != 1 {
		t.Errorf("expected 1 client after register, got %d", hub.ClientCount())
	}
	hub.Register(ch2, 0, true)
	if hub.ClientCount() != 2 {
		t.Errorf("expected 2 clients after second register, got %d", hub.ClientCount())
	}
	hub.Unregister(ch1)
	if hub.ClientCount() != 1 {
		t.Errorf("expected 1 client after unregister, got %d", hub.ClientCount())
	}
}

func TestHub_AdminEventsOnlyForAdmins(t *testing.T) {
	bus := irc.NewEventBus()
	hub := NewHub(bus)
	hub.Start()
	defer hub.Stop()

	admin := make(chan []byte, 10)
	user := make(chan []byte, 10)
	hub.Register(admin, 1, true)
	hub.Register(user, 2, false)

	for _, typ := range []irc.EventType{irc.EventError, irc.EventDiscovery, irc.EventFileExtract, irc.EventDownloadStatus} {
		bus.Publish(irc.Event{Type: typ})
	}
	// download_status comes last, so it marks the end for both.
	read := func(ch chan []byte) (n int) {
		for {
			select {
			case msg := <-ch:
				n++
				var ev irc.Event
				if err := json.Unmarshal(msg, &ev); err != nil {
					t.Fatal(err)
				}
				if ev.Type == irc.EventDownloadStatus {
					return n
				}
			case <-time.After(time.Second):
				t.Fatal("timed out")
			}
		}
	}
	if got := read(admin); got != 4 {
		t.Errorf("admin got %d events, want 4", got)
	}
	if got := read(user); got != 1 {
		t.Errorf("user got %d events, want 1", got)
	}
}

func TestHub_Kick(t *testing.T) {
	hub := NewHub(irc.NewEventBus())
	closed := func(done <-chan struct{}) bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	}
	chans := []chan []byte{make(chan []byte), make(chan []byte), make(chan []byte), make(chan []byte)}
	a := hub.Register(chans[0], 1, false)
	b := hub.Register(chans[1], 1, true)
	other := hub.Register(chans[2], 2, false)
	network := hub.Register(chans[3], 0, true)

	hub.Kick(0) // network clients have no account: nothing to revoke
	if n := hub.ClientCount(); n != 4 {
		t.Errorf("Kick(0) left %d clients, want 4", n)
	}
	hub.Kick(1)
	hub.Kick(1) // a second kick must not close twice
	if !closed(a) || !closed(b) || closed(other) || closed(network) {
		t.Errorf("closed: %v %v %v %v", closed(a), closed(b), closed(other), closed(network))
	}
	if n := hub.ClientCount(); n != 2 {
		t.Errorf("%d clients, want 2", n)
	}
	hub.Unregister(chans[0]) // the client's own cleanup after a kick
	hub.KickNetwork()
	if !closed(network) || closed(other) || hub.ClientCount() != 1 {
		t.Errorf("KickNetwork: network %v, user %v, %d left", closed(network), closed(other), hub.ClientCount())
	}
	var nilHub *Hub
	nilHub.Kick(1) // servers without a WebSocket hub
	nilHub.KickNetwork()
}
