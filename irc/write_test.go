package irc

import (
	"bufio"
	"crypto/tls"
	"io"
	"net"
	"net/http/httptest"
	"testing"
	"time"
)

// pipeClient returns a RawClient connected through an unbuffered pipe, so a
// write blocks for as long as the server does not read.
func pipeClient(t *testing.T) (*RawClient, net.Conn, net.Conn) {
	t.Helper()
	near, far := net.Pipe()
	t.Cleanup(func() { near.Close(); far.Close() })
	c := NewRawClient(RawClientConfig{Nick: "n", User: "n"})
	c.conn = near
	return c, near, far
}

// returns runs f and fails if it takes longer than two seconds.
func returns(t *testing.T, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { f(); close(done) }()
	wait(t, done, what+" is blocked")
}

func TestCloseDoesNotWaitForStuckWriter(t *testing.T) {
	c, _, far := pipeClient(t)
	written := make(chan struct{})
	go func() { c.Privmsg("#chan", "hi"); close(written) }()
	if _, err := far.Read(make([]byte, 1)); err != nil { // the writer is now stuck mid-line
		t.Fatal(err)
	}
	returns(t, "Close", c.Close)
	wait(t, written, "the writer is still blocked")
}

func TestCloseWhenServerStoppedReading(t *testing.T) {
	c, _, _ := pipeClient(t)
	returns(t, "Close", c.Close)
}

func TestCloseSaysQuit(t *testing.T) {
	c, _, far := pipeClient(t)
	got := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(far).ReadString('\n')
		got <- line
		io.Copy(io.Discard, far)
	}()
	returns(t, "Close", c.Close)
	if line := <-got; line != "QUIT :bye\r\n" {
		t.Errorf("sent %q", line)
	}
}

func TestFailedWriteEndsConnection(t *testing.T) {
	for name, write := range map[string]func(*RawClient){
		"Privmsg":  func(c *RawClient) { c.Privmsg("#chan", "hi") },
		"SendLine": func(c *RawClient) { c.SendLine("WHO") },
		"Join":     func(c *RawClient) { c.Join("#chan", "") },
	} {
		t.Run(name, func(t *testing.T) {
			c, _, far := pipeClient(t)
			c.writeTimeout = 50 * time.Millisecond
			returns(t, name, func() { write(c) })
			far.SetReadDeadline(time.Now().Add(time.Second))
			if _, err := far.Read(make([]byte, 1)); err != io.EOF {
				t.Errorf("read = %v, want EOF: the connection must be closed", err)
			}
		})
	}
}

// Closing a TLS conn first tries to say goodbye, which would block as well.
func TestFailedTLSWriteReturns(t *testing.T) {
	c, near, far := pipeClient(t)
	ts := httptest.NewTLSServer(nil) // only for its certificate
	ts.Close()
	server := tls.Server(far, &tls.Config{Certificates: ts.TLS.Certificates})
	client := tls.Client(near, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec
	go server.Handshake()
	if err := client.Handshake(); err != nil {
		t.Fatal(err)
	}
	c.conn = client
	c.writeTimeout = 50 * time.Millisecond
	returns(t, "Privmsg", func() { c.Privmsg("#chan", "hi") })
}
