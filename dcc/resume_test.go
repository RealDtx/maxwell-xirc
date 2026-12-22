package dcc

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseDCCAccept(t *testing.T) {
	for msg, want := range map[string]DCCAccept{
		`DCC ACCEPT file.ext 5000 1234`:              {Port: 5000, Position: 1234},
		`DCC ACCEPT "My Show 2.mkv" 5000 1234`:       {Port: 5000, Position: 1234},
		`DCC ACCEPT My Show.mkv 5000 1234`:           {Port: 5000, Position: 1234},
		`DCC ACCEPT file.ext 0 1234 77`:              {Position: 1234, Token: "77"},
		`DCC ACCEPT "a b.mkv" 0 5368709120 changeme`: {Position: 5368709120, Token: "changeme"},
		`DCC ACCEPT file.ext 5000 0`:                 {Port: 5000},
	} {
		got, err := ParseDCCAccept(msg)
		if err != nil || *got != want {
			t.Errorf("%s: got %+v, %v, want %+v", msg, got, err, want)
		}
	}
	for _, msg := range []string{
		`DCC ACCEPT`, `DCC ACCEPT file.ext 5000`, `DCC ACCEPT 5000 1234`,
		`DCC ACCEPT file.ext 5000 -1`, `DCC ACCEPT file.ext 70000 5`, `DCC ACCEPT file.ext -1 5`,
		`DCC ACCEPT file.ext 5000 99999999999999999999`, `DCC ACCEPT file.ext 5000 abc`,
		`DCC ACCEPT file.ext 0 1234`, // passive without a token
		`DCC RESUME file.ext 5000 1234`, `DCC SEND file.ext 1 5000 1234`, `xDCC ACCEPT file.ext 5000 1`,
	} {
		if got, err := ParseDCCAccept(msg); err == nil {
			t.Errorf("%q accepted: %+v", msg, got)
		}
	}
}

func TestResumeRequest(t *testing.T) {
	for _, c := range []struct {
		offer DCCOffer
		want  string
	}{
		{DCCOffer{Filename: "a.mkv", Port: 5000}, "DCC RESUME a.mkv 5000 42"},
		{DCCOffer{Filename: "a b.mkv", Port: 5000}, `DCC RESUME "a b.mkv" 5000 42`},
		{DCCOffer{Filename: "a.mkv", Passive: true, Token: "77"}, "DCC RESUME a.mkv 0 42 77"},
	} {
		if got := ResumeRequest(&c.offer, 42); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

// pattern is data whose 64 KiB windows all differ.
func pattern(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*7 + i>>8 + i>>16*3)
	}
	return b
}

// resumeBot sends chunk (what a bot sends after ACCEPT), then hangs up once
// wantAck arrives or the receiver is gone. It reports the last ACK it got.
func resumeBot(t *testing.T, chunk []byte, wantAck uint32) (port int, lastAck <-chan uint32) {
	t.Helper()
	acks := make(chan uint32, 1)
	port = serveOnce(t, func(c net.Conn) {
		defer c.Close()
		go func() {
			c.Write(chunk)
			c.(*net.TCPConn).CloseWrite()
		}()
		var last uint32
		var b [4]byte
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		for {
			if _, err := io.ReadFull(c, b[:]); err != nil {
				break
			}
			if last = binary.BigEndian.Uint32(b[:]); last == wantAck {
				break
			}
		}
		acks <- last
	})
	return port, acks
}

// partial writes the first n bytes of data as the .part of a new transfer that
// resumes there, ResumeOverlap back.
func partial(t *testing.T, data []byte, n, port int) (*Transfer, string, int64) {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "f.bin")
	if err := os.WriteFile(dst+".part", data[:n], 0644); err != nil {
		t.Fatal(err)
	}
	tr := NewTransfer(&DCCOffer{Filename: "f.bin", IP: "127.0.0.1", Port: port, Size: int64(len(data))}, dst, nil)
	pos := int64(n - ResumeOverlap)
	tr.SetResume(pos)
	return tr, dst, pos
}

func wantContent(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, want) {
		t.Errorf("%s: %d bytes (err %v), want %d identical bytes", filepath.Base(path), len(got), err, len(want))
	}
}

func TestResumedTransfer(t *testing.T) {
	data := pattern(300 << 10)
	have := 150 << 10
	port, ack := resumeBot(t, data[have-ResumeOverlap:], uint32(len(data)))
	tr, dst, _ := partial(t, data, have, port)

	if err := tr.Start(); err != nil {
		t.Fatal(err)
	}
	wantContent(t, dst, data)
	// The ACK is the position in the file, not the bytes of this session.
	if got := <-ack; got != uint32(len(data)) {
		t.Errorf("last ACK %d, want %d", got, len(data))
	}
	if tr.BytesReceived() != int64(len(data)) {
		t.Errorf("BytesReceived %d, want %d", tr.BytesReceived(), len(data))
	}
}

func TestResumeOtherContent(t *testing.T) {
	data := pattern(300 << 10)
	have := 150 << 10
	other := bytes.Clone(data)
	other[have-1]++ // the last byte of the overlap differs
	port, _ := resumeBot(t, other[have-ResumeOverlap:], uint32(len(data)))
	tr, dst, _ := partial(t, data, have, port)

	if err := tr.Start(); err != ErrResumeMismatch {
		t.Errorf("Start = %v, want ErrResumeMismatch", err)
	}
	for _, p := range []string{dst, dst + ".part"} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s left: %v", filepath.Base(p), err)
		}
	}
}

func TestResumeDropKeepsPart(t *testing.T) {
	data := pattern(300 << 10)
	have := 150 << 10
	for name, sent := range map[string]int{"inside the overlap": 1000, "after the overlap": ResumeOverlap + 5000} {
		t.Run(name, func(t *testing.T) {
			from := have - ResumeOverlap
			port, _ := resumeBot(t, data[from:from+sent], 0)
			tr, dst, _ := partial(t, data, have, port)
			if err := tr.Start(); err == nil {
				t.Fatal("truncated resume succeeded")
			}
			wantContent(t, dst+".part", data[:max(have, from+sent)])
		})
	}
}

func TestResumePartGone(t *testing.T) {
	data := pattern(300 << 10)
	port, _ := resumeBot(t, data[100<<10:], 0)
	tr, dst, _ := partial(t, data, 100<<10+ResumeOverlap, port)
	os.Truncate(dst+".part", 10)
	if err := tr.Start(); err == nil {
		t.Fatal("resumed onto a partial file that had changed")
	}
}

func TestResumeBeyond4GiB(t *testing.T) {
	have := int64(4<<30 + 100<<10)
	tail := pattern(1000)
	size := have + int64(len(tail))
	dst := filepath.Join(t.TempDir(), "big.bin")
	os.WriteFile(dst+".part", nil, 0644)
	if err := os.Truncate(dst+".part", have); err != nil { // sparse: all zeros
		t.Skip("cannot create a large file:", err)
	}
	chunk := append(make([]byte, ResumeOverlap), tail...)
	port, ack := resumeBot(t, chunk, uint32(size))
	tr := NewTransfer(&DCCOffer{Filename: "big.bin", IP: "127.0.0.1", Port: port, Size: size}, dst, nil)
	tr.SetResume(have - ResumeOverlap)

	if err := tr.Start(); err != nil {
		t.Fatal(err)
	}
	if got := <-ack; got != uint32(size) {
		t.Errorf("last ACK %d, want the low 32 bits %d", got, uint32(size))
	}
	if tr.BytesReceived() != size {
		t.Errorf("BytesReceived %d, want %d", tr.BytesReceived(), size)
	}
	// Only the bytes of this session count; 4 GiB/s would mean the old ones do.
	if avg := tr.AverageSpeed(); avg >= 4<<30 {
		t.Errorf("average speed %d includes the resumed part", avg)
	}
	f, err := os.Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got := make([]byte, len(tail))
	f.ReadAt(got, have)
	if fi, _ := f.Stat(); fi.Size() != size || !bytes.Equal(got, tail) {
		t.Errorf("size %d, want %d, or the tail differs", fi.Size(), size)
	}
}

// hangingBot sends chunk and then keeps the connection open.
func hangingBot(t *testing.T, chunk []byte) int {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	return serveOnce(t, func(c net.Conn) { c.Write(chunk); <-release; c.Close() })
}

func running(t *testing.T, tr *Transfer, received int64) <-chan error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- tr.Start() }()
	for start := time.Now(); tr.BytesReceived() < received; time.Sleep(5 * time.Millisecond) {
		if time.Since(start) > 2*time.Second {
			t.Fatal("transfer never received the data")
		}
	}
	return done
}

func TestCancelKeepsDiscardRemoves(t *testing.T) {
	for _, discard := range []bool{false, true} {
		dst := filepath.Join(t.TempDir(), "f.bin")
		tr := NewTransfer(&DCCOffer{Filename: "f.bin", IP: "127.0.0.1", Port: hangingBot(t, []byte("12345")), Size: 10}, dst, nil)
		done := running(t, tr, 5)
		if discard {
			tr.Discard()
		} else {
			tr.Cancel()
		}
		if err := <-done; err != ErrCancelled {
			t.Errorf("Start = %v, want ErrCancelled", err)
		}
		_, err := os.Stat(dst + ".part")
		if discard && !os.IsNotExist(err) {
			t.Errorf("Discard kept the .part: %v", err)
		} else if !discard && err != nil {
			t.Errorf("Cancel removed the .part: %v", err)
		}
	}
}

// unconfirmed is a transfer that asked to resume a .part of have bytes, got no
// answer and is now sent chunk.
func unconfirmed(t *testing.T, data []byte, have int, chunk []byte) (*Transfer, string) {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "f.bin")
	if err := os.WriteFile(dst+".part", data[:have], 0644); err != nil {
		t.Fatal(err)
	}
	port, _ := resumeBot(t, chunk, uint32(len(data)))
	tr := NewTransfer(&DCCOffer{Filename: "f.bin", IP: "127.0.0.1", Port: port, Size: int64(len(data))}, dst, nil)
	tr.SetUnconfirmed()
	return tr, dst
}

func TestUnconfirmedFromTheStart(t *testing.T) {
	data := pattern(300 << 10)
	have := 150 << 10
	tr, dst := unconfirmed(t, data, have, data)
	if err := tr.Start(); err != nil {
		t.Fatal(err)
	}
	wantContent(t, dst, data)

	// Dropped early: the bytes downloaded before are not thrown away.
	tr, dst = unconfirmed(t, data, have, data[:ResumeOverlap+100])
	if err := tr.Start(); err == nil {
		t.Fatal("truncated transfer succeeded")
	}
	wantContent(t, dst+".part", data[:have])
}

// The bot resumed without saying so: nothing of it may reach the .part, not
// even when the transfer is stopped half way.
func TestUnconfirmedFromElsewhere(t *testing.T) {
	data := pattern(300 << 10)
	have := 150 << 10
	tr, dst := unconfirmed(t, data, have, data[have-ResumeOverlap:])
	if err := tr.Start(); err != ErrResumeMismatch {
		t.Errorf("Start = %v, want ErrResumeMismatch", err)
	}
	if _, err := os.Stat(dst + ".part"); !os.IsNotExist(err) {
		t.Errorf(".part left: %v", err)
	}
}
