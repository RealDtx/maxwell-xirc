package dcc

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func serveOnce(t *testing.T, fn func(net.Conn)) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		c, err := l.Accept()
		if err == nil {
			fn(c)
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

func TestTruncatedIsError(t *testing.T) {
	port := serveOnce(t, func(c net.Conn) { c.Write([]byte("12345")); c.Close() })
	dst := filepath.Join(t.TempDir(), "f.bin")
	err := NewTransfer(&DCCOffer{Filename: "f.bin", IP: "127.0.0.1", Port: port, Size: 1000}, dst, nil).Start()
	_, statErr := os.Stat(dst)
	if err == nil {
		t.Errorf("5 of 1000 bytes: Start returned nil, final file exists=%v", statErr == nil)
	}
}

func TestCancelDuringConnect(t *testing.T) {
	// Cancel lands before Start has stored conn.
	port := serveOnce(t, func(c net.Conn) { c.Write([]byte("12345")); time.Sleep(300 * time.Millisecond); c.Close() })
	dst := filepath.Join(t.TempDir(), "f.bin")
	tr := NewTransfer(&DCCOffer{Filename: "f.bin", IP: "127.0.0.1", Port: port, Size: 5}, dst, nil)
	tr.Cancel()
	if err := tr.Start(); err != ErrCancelled {
		t.Errorf("Start after Cancel = %v, want ErrCancelled", err)
	}
}

func TestOversizedTail(t *testing.T) {
	port := serveOnce(t, func(c net.Conn) { c.Write([]byte("1234567890EXTRA")); time.Sleep(200 * time.Millisecond); c.Close() })
	dst := filepath.Join(t.TempDir(), "f.bin")
	NewTransfer(&DCCOffer{Filename: "f.bin", IP: "127.0.0.1", Port: port, Size: 10}, dst, nil).Start()
	if fi, err := os.Stat(dst); err == nil && fi.Size() != 10 {
		t.Errorf("size %d, want 10", fi.Size())
	}
}

func TestIdleSenderTimesOut(t *testing.T) {
	old := idleTimeout
	idleTimeout = 200 * time.Millisecond
	t.Cleanup(func() { idleTimeout = old })

	port := serveOnce(t, func(c net.Conn) { c.Write([]byte("1")); time.Sleep(3 * time.Second); c.Close() })
	dst := filepath.Join(t.TempDir(), "f.bin")
	tr := NewTransfer(&DCCOffer{Filename: "f.bin", IP: "127.0.0.1", Port: port, Size: 1000}, dst, nil)
	start := time.Now()
	err := tr.Start()
	if err == nil || time.Since(start) > 2*time.Second {
		t.Errorf("silent sender: err=%v after %s, want a timeout error within 2s", err, time.Since(start))
	}
	if b, _ := os.ReadFile(dst + ".part"); string(b) != "1" { // kept for a resume
		t.Errorf(".part holds %q, want %q", b, "1")
	}
}

func TestCancelDuringTLSHandshake(t *testing.T) {
	port := serveOnce(t, func(c net.Conn) { time.Sleep(5 * time.Second); c.Close() }) // never answers
	tr := NewTransfer(&DCCOffer{Filename: "f.bin", IP: "127.0.0.1", Port: port, Size: 5, SSL: true}, filepath.Join(t.TempDir(), "f.bin"), nil)
	done := make(chan error, 1)
	go func() { done <- tr.Start() }()
	time.Sleep(100 * time.Millisecond)
	tr.Cancel()
	select {
	case err := <-done:
		if err != ErrCancelled {
			t.Errorf("Start = %v, want ErrCancelled", err)
		}
	case <-time.After(time.Second):
		t.Error("Cancel did not interrupt the TLS handshake")
	}
}
