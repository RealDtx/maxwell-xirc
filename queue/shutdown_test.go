package queue

import (
	"net"
	"testing"
	"time"
)

// IRC stays up while the engine stops, so the transfers that Stop cancels must
// not send the next request.
func TestStopRequestsNothing(t *testing.T) {
	r := newRaceRig(t)
	r.e.Start()
	other, err := r.e.queue.Add(r.server, "#c", "Other", 1, "o.bin", 5, false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	r.e.RegisterPendingRequest(other.ID, r.server, "Other")
	connected, release := make(chan struct{}), make(chan struct{})
	port := botPort(t, func(c net.Conn) { c.Write([]byte("1")); close(connected); <-release })
	t.Cleanup(func() { close(release) })
	offer := r.offerEvent("o.bin", port)
	offer.Nick = "Other"
	r.e.handleMessage(offer)
	select {
	case <-connected:
	case <-time.After(2 * time.Second):
		t.Fatal("setup: the transfer never connected")
	}
	waiting := r.add(2, "a.bin") // for Bot, not requested yet

	<-r.stop()
	if got := r.sent(); len(got) != 0 {
		t.Errorf("sent %q during shutdown", got)
	}
	if s := r.status(waiting.ID); s != "queued" {
		t.Errorf("status %s, want queued", s)
	}
}
