package irc

import (
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/RealDtx/maxwell-irc/db"
)

// gatedClient is an IRCClient whose connection ends only when the test says so.
type gatedClient struct {
	testIRCClient
	started chan struct{}
	release chan struct{}
	welcome bool // report registration just before ending
	closed  atomic.Bool
}

func newGatedClient() *gatedClient {
	return &gatedClient{started: make(chan struct{}, 8), release: make(chan struct{})}
}

func (g *gatedClient) Connect() error {
	g.started <- struct{}{}
	<-g.release
	if g.welcome {
		g.onConnect()
	}
	g.onDisconnect()
	return nil
}

func (g *gatedClient) Close() { g.closed.Store(true) }

func wait(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal(what)
	}
}

// waitForLoopEnd waits until the connect loop has returned.
func waitForLoopEnd(t *testing.T, c *Connection) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(time.Millisecond) {
		c.mu.RLock()
		running := c.running
		c.mu.RUnlock()
		if !running {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("connect loop still running")
		}
	}
}

// statuses drains the status events published so far.
func statuses(events <-chan Event) (got []string) {
	for len(events) > 0 {
		got = append(got, (<-events).Data.(ConnectionStatusEvent).Status)
	}
	return got
}

func TestCloseBeforeDialDoesNotRegister(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	received := make(chan string, 1)
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		buf := make([]byte, 100)
		if n, _ := conn.Read(buf); n > 0 {
			received <- string(buf[:n])
		}
	}()
	c := NewRawClient(RawClientConfig{Addr: l.Addr().String(), Nick: "n", User: "n"})
	c.Close()
	result := make(chan error, 1)
	go func() { result <- c.Connect() }()
	select {
	case err := <-result:
		if err != nil {
			t.Errorf("Connect = %v, want nil: we closed it", err)
		}
	case <-time.After(time.Second):
		t.Error("a closed client is connected")
	}
	select {
	case got := <-received:
		t.Errorf("a closed client sent %q", got)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestCloseDuringTLSHandshake(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	accepted := make(chan net.Conn, 1)
	hello := make(chan struct{})
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		accepted <- conn
		io.ReadFull(conn, make([]byte, 1)) // the handshake has begun; never answer it
		close(hello)
	}()
	c := NewRawClient(RawClientConfig{Addr: l.Addr().String(), Nick: "n", User: "n", UseTLS: true})
	result := make(chan error, 1)
	go func() { result <- c.Connect() }()
	wait(t, hello, "no handshake")
	defer (<-accepted).Close()
	c.Close()
	select {
	case err := <-result:
		if err != nil {
			t.Errorf("Connect = %v, want nil: we closed it", err)
		}
	case <-time.After(2 * time.Second):
		t.Error("Close did not end the handshake")
	}
}

// Disconnect can run after the loop's stop check and before it has stored the
// client it would have to close.
func TestDisconnectBeforeClientIsStored(t *testing.T) {
	c := NewConnection(&db.Server{ID: 1}, nil, NewEventBus())
	g := newGatedClient()
	c.newClient = func(*db.Server) IRCClient {
		c.Disconnect()
		return g
	}
	if err := c.Connect(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-g.started:
		if !g.closed.Load() {
			t.Error("connected after Disconnect with a client nobody closed")
		}
		close(g.release)
	case <-time.After(200 * time.Millisecond):
	}
	waitForLoopEnd(t, c)
}

// A welcome still in the read buffer when the user disconnects must not bring
// the status back.
func TestNothingButDisconnectedAfterDisconnect(t *testing.T) {
	bus := NewEventBus()
	events := bus.Subscribe(EventConnectionStatus)
	c := NewConnection(&db.Server{ID: 1}, nil, bus)
	g := newGatedClient()
	g.welcome = true
	c.newClient = func(*db.Server) IRCClient { return g }
	if err := c.Connect(); err != nil {
		t.Fatal(err)
	}
	wait(t, g.started, "not started")
	statuses(events)
	c.Disconnect()
	close(g.release)
	waitForLoopEnd(t, c)
	got := statuses(events)
	if len(got) == 0 {
		t.Fatal("Disconnect published nothing")
	}
	for _, s := range got {
		if s != string(StatusDisconnected) {
			t.Errorf("published %v after Disconnect", got)
			break
		}
	}
	if s := c.Status(); s != StatusDisconnected {
		t.Errorf("status = %s", s)
	}
}

// The replaced connection may end late; the UI must keep the status of its
// replacement.
func TestReplacedConnectionPublishesNothing(t *testing.T) {
	mgr, _, addr := reloadManager(t)
	l, err := net.Listen("tcp", addr) // accepts, never welcomes: stays "connecting"
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	old := mgr.GetConnection(1)
	g := newGatedClient()
	old.newClient = func(*db.Server) IRCClient { return g }
	events := mgr.EventBus().Subscribe(EventConnectionStatus)
	if err := mgr.ConnectServer(1); err != nil {
		t.Fatal(err)
	}
	wait(t, g.started, "not started")
	if err := mgr.ReloadServer(1); err != nil {
		t.Fatal(err)
	}
	// Once the replacement has dialled it has published all it will.
	peer, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	close(g.release)
	waitForLoopEnd(t, old)
	got := statuses(events)
	if len(got) == 0 || got[len(got)-1] != string(StatusConnecting) {
		t.Errorf("published %v, want the replacement's \"connecting\" last", got)
	}
}
