package irc

import (
	"bufio"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/RealDtx/maxwell-irc/db"
)

// fakeIRCd is a plain IRC server for one Connection. peers yields one entry per
// accepted connection.
type fakeIRCd struct {
	peers chan *fakePeer
}

// fakePeer is the server side of one connection.
type fakePeer struct {
	net.Conn
	lines chan string // what the client sent; closed when it hangs up
}

// newFakeConnection returns a started Connection (nick "me") and its server.
func newFakeConnection(t *testing.T, bus *EventBus) (*Connection, *fakeIRCd) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	srv := &fakeIRCd{peers: make(chan *fakePeer, 8)}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			p := &fakePeer{Conn: c, lines: make(chan string, 100)}
			go func() {
				for sc := bufio.NewScanner(c); sc.Scan(); {
					p.lines <- sc.Text()
				}
				close(p.lines)
			}()
			srv.peers <- p
		}
	}()
	port := l.Addr().(*net.TCPAddr).Port
	c := NewConnection(&db.Server{ID: 1, Name: "s", Host: "127.0.0.1", Port: port, Nickname: "me"}, nil, bus)
	c.backoff = []time.Duration{10 * time.Millisecond}
	t.Cleanup(c.Disconnect)
	if err := c.Connect(); err != nil {
		t.Fatal(err)
	}
	return c, srv
}

func (s *fakeIRCd) accept(t *testing.T) *fakePeer {
	t.Helper()
	select {
	case p := <-s.peers:
		t.Cleanup(func() { p.Close() })
		return p
	case <-time.After(2 * time.Second):
		t.Fatal("no connection")
		return nil
	}
}

// line returns the next line the client sent.
func (p *fakePeer) line(t *testing.T) string {
	t.Helper()
	select {
	case l, ok := <-p.lines:
		if !ok {
			t.Fatal("client hung up")
		}
		return l
	case <-time.After(2 * time.Second):
		t.Fatal("client sent nothing")
		return ""
	}
}

// deliver writes lines and returns what the client sent until it had handled
// all of them: it answers the trailing PING only then.
func (p *fakePeer) deliver(t *testing.T, lines ...string) (sent []string) {
	t.Helper()
	for _, l := range append(lines, "PING :sync") {
		fmt.Fprintf(p, "%s\r\n", l)
	}
	for {
		l := p.line(t)
		if l == "PONG :sync" {
			return sent
		}
		sent = append(sent, l)
	}
}
