package irc

import (
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/RealDtx/maxwell-irc/db"
)

// failingClient reports each attempt and ends it when the test says so.
type failingClient struct {
	testIRCClient
	attempts chan struct{}
	end      chan bool // true: welcome us first
}

func (f *failingClient) Connect() error {
	f.attempts <- struct{}{}
	if <-f.end {
		f.onConnect()
	}
	f.onDisconnect()
	return io.EOF
}

// retryManager returns a manager whose server 1 connects through f.
func retryManager(t *testing.T, backoff ...time.Duration) (*Manager, *Connection, *failingClient) {
	t.Helper()
	mgr, _, _ := reloadManager(t)
	c := mgr.GetConnection(1)
	f := &failingClient{attempts: make(chan struct{}, 8), end: make(chan bool)}
	c.backoff = backoff
	c.newClient = func(*db.Server) IRCClient { return f }
	t.Cleanup(func() {
		c.Disconnect()
		close(f.end)
	})
	return mgr, c, f
}

// published expects the next status events, "+retrying" marking the flag.
func published(t *testing.T, events <-chan Event, want ...string) {
	t.Helper()
	for _, w := range want {
		select {
		case ev := <-events:
			data := ev.Data.(ConnectionStatusEvent)
			got := data.Status
			if data.Retrying {
				got += "+retrying"
			}
			if got != w {
				t.Fatalf("published %q, want %q", got, w)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("no %q event", w)
		}
	}
}

func connect(t *testing.T, c *Connection) {
	t.Helper()
	if err := c.Connect(); err != nil {
		t.Fatal(err)
	}
}

func noAttempt(t *testing.T, f *failingClient) {
	t.Helper()
	select {
	case <-f.attempts:
		t.Fatal("unwanted attempt")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestRetryingFlag(t *testing.T) {
	mgr, c, f := retryManager(t, time.Hour)
	events := mgr.EventBus().Subscribe(EventConnectionStatus)
	inList := func(want bool) {
		t.Helper()
		list, err := json.Marshal(mgr.GetStatuses())
		if err != nil {
			t.Fatal(err)
		}
		field := `"retrying":false`
		if want {
			field = `"retrying":true`
		}
		if !strings.Contains(string(list), field) {
			t.Errorf("status list %s, want %s", list, field)
		}
	}

	connect(t, c)
	published(t, events, "connecting", "connecting")
	wait(t, f.attempts, "no attempt")
	inList(false)
	f.end <- true
	published(t, events, "connected", "disconnected", "disconnected+retrying")
	inList(true)

	connect(t, c)
	published(t, events, "connecting")
	wait(t, f.attempts, "no attempt")
	inList(false)
	f.end <- false
	published(t, events, "disconnected", "disconnected+retrying")

	c.Disconnect()
	published(t, events, "disconnected")
	inList(false)
}

func TestConnectWhileWaitingRetriesNow(t *testing.T) {
	_, c, f := retryManager(t, 10*time.Millisecond, time.Hour)
	connect(t, c)
	for i := 0; i < 2; i++ { // the second failure starts the long wait
		wait(t, f.attempts, "no attempt")
		f.end <- false
	}
	noAttempt(t, f)

	for i := 0; i < 3; i++ { // impatient clicks are one request
		connect(t, c)
	}
	wait(t, f.attempts, "Connect did not end the wait")
	noAttempt(t, f) // no second loop
	f.end <- false
	wait(t, f.attempts, "the backoff did not start over")
	if _, n, _ := c.Stats(); n != 3 {
		t.Errorf("reconnect count = %d, want 3", n)
	}
	f.end <- false
	noAttempt(t, f) // nothing left over to end this wait
}

func TestConnectDuringAttemptIsNotRemembered(t *testing.T) {
	_, c, f := retryManager(t, time.Hour)
	connect(t, c)
	wait(t, f.attempts, "no attempt")
	connect(t, c)
	f.end <- false
	noAttempt(t, f)
}
