package irc

import (
	"bufio"
	"net"
	"strings"
	"testing"
	"time"
)

func TestSASLWithBareChallenge(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	defer l.Close()
	got := make(chan string, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		s := bufio.NewScanner(c)
		c.SetReadDeadline(time.Now().Add(3 * time.Second))
		for s.Scan() {
			switch {
			case strings.HasPrefix(s.Text(), "CAP REQ"):
				c.Write([]byte(":srv CAP * ACK :sasl\r\n"))
			case s.Text() == "AUTHENTICATE PLAIN":
				c.Write([]byte("AUTHENTICATE +\r\n"))
			case strings.HasPrefix(s.Text(), "AUTHENTICATE "):
				got <- "ok"
				return
			}
		}
		got <- "timeout: client never answered AUTHENTICATE +"
	}()
	c := NewRawClient(RawClientConfig{Addr: l.Addr().String(), Nick: "n", User: "n", SASLUser: "n", SASLPass: "changeme"})
	go c.Connect()
	if r := <-got; r != "ok" {
		t.Error(r)
	}
}

func TestSASLNAKFailsFast(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	defer l.Close()
	result := make(chan error, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		s := bufio.NewScanner(c)
		c.SetReadDeadline(time.Now().Add(3 * time.Second))
		for s.Scan() {
			if strings.HasPrefix(s.Text(), "CAP REQ") {
				c.Write([]byte(":srv CAP * NAK :sasl\r\n"))
				break
			}
		}
		// Keep the connection open: a client that waits for more lines hangs here.
		time.Sleep(2 * time.Second)
	}()
	c := NewRawClient(RawClientConfig{Addr: l.Addr().String(), Nick: "n", User: "n", SASLUser: "n", SASLPass: "changeme"})
	go func() { result <- c.Connect() }()
	select {
	case err := <-result:
		if err == nil {
			t.Error("Connect returned nil after SASL NAK")
		}
	case <-time.After(1500 * time.Millisecond):
		t.Error("registration hangs after SASL NAK: no error within 1.5s")
	}
}
