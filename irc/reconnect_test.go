package irc

import (
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/RealDtx/maxwell-irc/db"
)

// TestReconnectsAfterEOF: a server that hangs up normally is reconnected, and a
// session that was up starts the backoff over.
func TestReconnectsAfterEOF(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	conns := make(chan struct{}, 10)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			conns <- struct{}{}
			c.Write([]byte(":srv 001 n :hi\r\n"))
			time.Sleep(50 * time.Millisecond)
			c.(*net.TCPConn).CloseWrite()
			time.Sleep(50 * time.Millisecond)
			c.Close()
		}
	}()
	a := l.Addr().(*net.TCPAddr)
	c := NewConnection(&db.Server{ID: 1, Name: "s", Host: "127.0.0.1", Port: a.Port, Nickname: "n"}, nil, NewEventBus())
	// The second step is far beyond the test timeout: only a reset backoff gets
	// a third connection.
	c.backoff = []time.Duration{20 * time.Millisecond, time.Hour}
	defer c.Disconnect()
	if err := c.Connect(); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		select {
		case <-conns:
		case <-time.After(2 * time.Second):
			t.Fatalf("no connection %d within 2s after server EOF; status=%s", i, c.Status())
		}
	}
}

// silentServer accepts one connection and writes greeting to it, then stays quiet.
func silentServer(t *testing.T, greeting string) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop); l.Close() })
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		c.Write([]byte(greeting))
		<-stop
	}()
	return l.Addr().String()
}

func TestSilentServerTimesOut(t *testing.T) {
	c := NewRawClient(RawClientConfig{Addr: silentServer(t, ""), Nick: "n", User: "n"})
	c.readTimeout = 200 * time.Millisecond
	result := make(chan error, 1)
	go func() { result <- c.Connect() }()
	select {
	case err := <-result:
		var ne net.Error
		if !errors.As(err, &ne) || !ne.Timeout() {
			t.Errorf("Connect returned %v, want a timeout", err)
		}
	case <-time.After(3 * time.Second):
		t.Error("Connect still blocked on a silent server after 3s")
		c.Close()
		<-result
	}
}

// TestNickReadWhileRenaming fails under -race if the 433 rename is unguarded.
func TestNickReadWhileRenaming(t *testing.T) {
	taken := strings.Repeat(":srv 433 * n :Nickname is already in use\r\n", 20)
	c := NewRawClient(RawClientConfig{Addr: silentServer(t, taken), Nick: "n", User: "n"})
	result := make(chan error, 1)
	go func() { result <- c.Connect() }()
	defer func() { c.Close(); <-result }()
	want := "n" + strings.Repeat("_", 20)
	for deadline := time.Now().Add(3 * time.Second); c.Nick() != want; {
		if time.Now().After(deadline) {
			t.Fatalf("nick = %q after 20 collisions, want %q", c.Nick(), want)
		}
	}
}
