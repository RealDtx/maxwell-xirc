package irc

import (
	"bufio"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/RealDtx/maxwell-irc/db"
)

// reloadManager returns a manager with one server on a local port nothing
// listens on.
func reloadManager(t *testing.T) (*Manager, *mockStore, string) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().(*net.TCPAddr)
	l.Close()
	store := &mockStore{servers: []db.Server{
		{ID: 1, Name: "s", Host: "127.0.0.1", Port: addr.Port, Nickname: "before", Enabled: true},
	}}
	mgr := NewManager(store, NewEventBus())
	if err := mgr.LoadFromStore(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.Shutdown)
	return mgr, store, addr.String()
}

// Saving a server while it waits to retry must not end the retrying.
func TestReloadServerInBackoffReconnects(t *testing.T) {
	mgr, store, addr := reloadManager(t)
	failed := mgr.EventBus().Subscribe(EventError)
	mgr.GetConnection(1).backoff = []time.Duration{time.Hour}
	if err := mgr.ConnectServer(1); err != nil {
		t.Fatal(err)
	}
	select {
	case <-failed:
	case <-time.After(time.Second):
		t.Fatal("the first attempt did not fail")
	}

	l, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	nick := make(chan string, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		sc := bufio.NewScanner(c)
		if sc.Scan() {
			nick <- sc.Text()
		}
		sc.Scan() // hold the connection until the client goes away
		sc.Scan()
	}()

	store.servers[0].Nickname = "after"
	if err := mgr.ReloadServer(1); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-nick:
		if got != "NICK after" {
			t.Errorf("first line = %q, want the new settings", got)
		}
	case <-time.After(time.Second):
		t.Error("no connection attempt after the reload")
	}
}

func TestReloadServerLeavesStoppedConnectionsStopped(t *testing.T) {
	// running marks the loop as alive without starting one.
	running := func(c *Connection, status ConnectionStatus) {
		c.mu.Lock()
		c.running, c.status, c.client = true, status, &testIRCClient{}
		c.mu.Unlock()
	}
	for name, stop := range map[string]func(*Connection){
		"never started": func(*Connection) {},
		"disconnected, loop still winding down": func(c *Connection) {
			running(c, StatusConnected)
			c.Disconnect()
		},
		"typed QUIT": func(c *Connection) {
			running(c, StatusConnected)
			if err := c.SendRaw("QUIT"); err != nil {
				t.Fatal(err)
			}
		},
		"disabled": func(c *Connection) { running(c, StatusConnected) },
	} {
		mgr, store, _ := reloadManager(t)
		stop(mgr.GetConnection(1))
		store.servers[0].Enabled = name != "disabled"
		if err := mgr.ReloadServer(1); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		c := mgr.GetConnection(1)
		if name == "disabled" {
			if c != nil {
				t.Errorf("%s: still has a connection", name)
			}
			continue
		}
		c.mu.RLock()
		if c.running || c.status != StatusDisconnected {
			t.Errorf("%s: connected again (status %s)", name, c.status)
		}
		c.mu.RUnlock()
	}
}

// Overlapping saves (two tabs, a config import) must not lose the connection:
// the second may not judge the first's replacement before it has started.
func TestReloadServerConcurrently(t *testing.T) {
	for round := 0; round < 20; round++ {
		mgr, _, _ := reloadManager(t)
		if err := mgr.ConnectServer(1); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				if err := mgr.ReloadServer(1); err != nil {
					t.Errorf("reload: %v", err)
				}
			}()
		}
		close(start)
		wg.Wait()
		c := mgr.GetConnection(1)
		c.mu.RLock()
		running := c.running
		c.mu.RUnlock()
		mgr.Shutdown()
		if !running {
			t.Fatalf("round %d: the connection is no longer trying", round)
		}
	}
}
