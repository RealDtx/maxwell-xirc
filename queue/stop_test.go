package queue

import (
	"fmt"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/RealDtx/maxwell-irc/db"
	"github.com/RealDtx/maxwell-irc/dcc"
	"github.com/RealDtx/maxwell-irc/irc"
)

func (r *raceRig) offerEvent(name string, port int) irc.Event {
	return irc.Event{Type: irc.EventIRCMessage, ServerID: r.server, Nick: "Bot",
		Data: map[string]string{"type": "ctcp", "message": fmt.Sprintf(`DCC SEND "%s" 2130706433 %d 5`, name, port)}}
}

// stop runs Stop and reports when it has returned.
func (r *raceRig) stop() <-chan struct{} {
	stopped := make(chan struct{})
	go func() { r.e.Stop(); close(stopped) }()
	return stopped
}

func TestStopInterruptsTransfer(t *testing.T) {
	r := newRaceRig(t)
	r.e.Start()
	a := r.add(1, "a.bin")
	r.e.RegisterPendingRequest(a.ID, r.server, "Bot")
	connected, release := make(chan struct{}), make(chan struct{})
	port := botPort(t, func(c net.Conn) { c.Write([]byte("1")); close(connected); <-release })
	t.Cleanup(func() { close(release) })
	r.e.handleMessage(r.offerEvent("a.bin", port))
	select {
	case <-connected:
	case <-time.After(2 * time.Second):
		t.Fatal("setup: the transfer never connected")
	}

	select {
	case <-r.stop():
	case <-time.After(2 * time.Second):
		t.Fatal("Stop is still waiting for the running transfer")
	}
	if s := r.status(a.ID); s != "downloading" {
		t.Errorf("status %s, want downloading so the next start queues it again", s)
	}
}

// A transfer goroutine may register only after Stop has cancelled the others.
func TestStopCatchesLateRegistration(t *testing.T) {
	r := newRaceRig(t)
	r.e.Start()
	r.e.Stop()
	a := r.add(1, "a.bin")
	port := botPort(t, func(c net.Conn) { time.Sleep(3 * time.Second) })
	start := time.Now()
	r.e.runTransfer(a.ID, &dcc.DCCOffer{Filename: "a.bin", IP: "127.0.0.1", Port: port, Size: 5}, filepath.Join(t.TempDir(), "a.bin"), nil)
	if d := time.Since(start); d > time.Second {
		t.Errorf("transfer started after Stop ran for %s", d)
	}
}

// The event loop can start a transfer, so Stop has to wait for it too.
func TestStopWaitsForEventLoop(t *testing.T) {
	r := newRaceRig(t)
	entered, release := make(chan struct{}), make(chan struct{})
	r.store.onUpdate = func(d *db.Download) error {
		if d.Status == "downloading" {
			close(entered)
			<-release
		}
		return nil
	}
	r.e.Start()
	a := r.add(1, "a.bin")
	r.e.RegisterPendingRequest(a.ID, r.server, "Bot")
	r.e.bus.Publish(r.offerEvent("a.bin", 4500))
	<-entered

	stopped := r.stop()
	select {
	case <-stopped:
		t.Error("Stop returned while an offer was still being handled")
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	<-stopped
}
