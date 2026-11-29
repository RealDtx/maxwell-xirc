package db

import (
	"net"
	"testing"
	"time"
)

func TestWaitForMySQL(t *testing.T) {
	old := mysqlStartupWait
	mysqlStartupWait = 1500 * time.Millisecond
	defer func() { mysqlStartupWait = old }()

	// Nothing listening yet: retried until the deadline, then fails.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	start := time.Now()
	if _, err := NewMySQLStore("u:p@tcp(" + addr + ")/x"); err == nil || time.Since(start) < time.Second {
		t.Fatalf("refused: err=%v after %v, want an error after retrying", err, time.Since(start))
	}

	// The server answers with an error (here: access denied): no retry.
	ln, err = net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			payload := append([]byte{0xff, 0x15, 0x04}, "#28000Access denied"...) // ERR 1045
			c.Write(append([]byte{byte(len(payload)), 0, 0, 0}, payload...))
			c.Close()
		}
	}()
	start = time.Now()
	if _, err := NewMySQLStore("u:p@tcp(" + ln.Addr().String() + ")/x"); err == nil || time.Since(start) > time.Second {
		t.Fatalf("server error: err=%v after %v, want an immediate error", err, time.Since(start))
	}
}
