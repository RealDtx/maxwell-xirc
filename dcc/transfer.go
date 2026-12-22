package dcc

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strconv"
	"sync"
	"time"
)

// ErrCancelled is returned by Transfer.Start when the transfer was cancelled via Cancel().
var ErrCancelled = errors.New("transfer cancelled")

type TransferProgress struct {
	BytesReceived int64   `json:"bytes_received"`
	TotalSize     int64   `json:"total_size"`
	Speed         int64   `json:"speed"`
	PeakSpeed     int64   `json:"peak_speed"`
	AverageSpeed  int64   `json:"average_speed"`
	Percentage    float64 `json:"percentage"`
}

type Transfer struct {
	mu            sync.RWMutex
	offer         *DCCOffer
	destPath      string
	partPath      string
	progressCh    chan TransferProgress
	bytesReceived int64
	peakSpeed     int64
	startTime     time.Time
	conn          net.Conn
	listener      net.Listener // passive DCC: wait for the sender to connect here
	cancelled     bool
	resume        int64           // position agreed with DCC RESUME; 0 = from the start
	unconfirmed   bool            // see SetUnconfirmed
	discard       bool            // remove the .part: Discard, or it is another file
	ctx           context.Context // done when cancelled: aborts dial and TLS handshake
	stop          context.CancelFunc
}

// passiveAcceptTimeout bounds how long a passive transfer waits for the bot
// to connect back after our reply.
const passiveAcceptTimeout = 2 * time.Minute

// idleTimeout fails a transfer whose sender goes silent, freeing its slot.
// A var so tests can shorten it.
var idleTimeout = 2 * time.Minute

// Cancel interrupts an in-progress transfer by closing the underlying TCP
// connection. The .part stays, so the download can be resumed; see Discard.
func (t *Transfer) Cancel() {
	t.mu.Lock()
	t.cancelled = true
	t.stop()
	conn, l := t.conn, t.listener
	t.mu.Unlock()
	if conn != nil {
		conn.Close()
	}
	if l != nil {
		l.Close()
	}
}

// SetListener makes Start accept the sender's connection on l (passive DCC)
// instead of dialing the offer's address. Start closes l.
func (t *Transfer) SetListener(l net.Listener) {
	t.mu.Lock()
	t.listener = l
	t.mu.Unlock()
}

func (t *Transfer) connect() (net.Conn, error) {
	conn, err := t.connectTCP()
	if err != nil || !t.offer.SSL {
		return conn, err
	}
	// DCC SSEND: TLS over the DCC socket. We are the TLS client when we
	// dialed and the server when the bot connected in (passive).
	t.mu.RLock()
	passive := t.listener != nil
	t.mu.RUnlock()
	var tc *tls.Conn
	if passive {
		tc = tls.Server(conn, serverTLSConfig())
	} else {
		tc = tls.Client(conn, clientTLSConfig)
	}
	ctx, cancel := context.WithTimeout(t.ctx, 30*time.Second)
	defer cancel()
	if err := tc.HandshakeContext(ctx); err != nil {
		conn.Close()
		return nil, fmt.Errorf("SSL handshake with bot failed: %w", err)
	}
	return tc, nil
}

func (t *Transfer) connectTCP() (net.Conn, error) {
	t.mu.RLock()
	l := t.listener
	t.mu.RUnlock()
	if l == nil {
		addr := net.JoinHostPort(t.offer.IP, strconv.Itoa(t.offer.Port))
		conn, err := (&net.Dialer{Timeout: 30 * time.Second}).DialContext(t.ctx, "tcp", addr)
		if err != nil {
			return nil, fmt.Errorf("connecting to %s: %w", addr, err)
		}
		return conn, nil
	}
	defer l.Close() // one connection per offer
	if tl, ok := l.(*net.TCPListener); ok {
		tl.SetDeadline(time.Now().Add(passiveAcceptTimeout))
	}
	conn, err := l.Accept()
	if err != nil {
		t.mu.RLock()
		cancelled := t.cancelled
		t.mu.RUnlock()
		if cancelled {
			return nil, ErrCancelled
		}
		return nil, fmt.Errorf("passive DCC: bot did not connect to %s (port forwarded?): %w", l.Addr(), err)
	}
	return conn, nil
}

func NewTransfer(offer *DCCOffer, destPath string, progressCh chan TransferProgress) *Transfer {
	ctx, stop := context.WithCancel(context.Background())
	return &Transfer{
		ctx:        ctx,
		stop:       stop,
		offer:      offer,
		destPath:   destPath,
		partPath:   destPath + ".part",
		progressCh: progressCh,
	}
}

func (t *Transfer) BytesReceived() int64 {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.bytesReceived
}

func (t *Transfer) PeakSpeed() int64 {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.peakSpeed
}

func (t *Transfer) AverageSpeed() int64 {
	t.mu.RLock()
	defer t.mu.RUnlock()
	elapsed := time.Since(t.startTime).Seconds()
	if elapsed <= 0 {
		return 0
	}
	return int64(float64(t.bytesReceived-t.resume) / elapsed) // this session only
}

func (t *Transfer) Start() (err error) {
	// Closed on every return: runTransfer waits for the progress reader to drain.
	if t.progressCh != nil {
		defer close(t.progressCh)
	}
	// Whatever broke first, a cancelled transfer reports ErrCancelled.
	defer func() {
		t.mu.RLock()
		defer t.mu.RUnlock()
		if err != nil && t.cancelled {
			err = ErrCancelled
		}
	}()
	conn, err := t.connect()
	if err != nil {
		return err
	}
	defer conn.Close()
	t.mu.Lock()
	t.conn = conn
	cancelled := t.cancelled // Cancel may have run while we were dialing
	t.mu.Unlock()
	if cancelled {
		return ErrCancelled
	}

	file, err := t.openPart()
	if err != nil {
		return err
	}
	// The .part is kept on errors and on Cancel, to be resumed later.
	defer func() {
		if err == nil {
			return
		}
		file.Close()
		t.mu.RLock()
		defer t.mu.RUnlock()
		if t.discard {
			os.Remove(t.partPath)
		}
	}()

	t.startTime = time.Now()

	buf := make([]byte, 64*1024) // 64KB read buffer
	var lastProgressTime time.Time
	lastProgressBytes := t.resume
	// Up to here the sender repeats what the .part holds already.
	var overlapEnd int64
	var onDisk []byte
	if t.verifies() {
		overlapEnd = t.resume + ResumeOverlap
		onDisk = make([]byte, len(buf))
	}

	for {
		conn.SetReadDeadline(time.Now().Add(idleTimeout))
		n, readErr := conn.Read(buf)
		if t.offer.Size > 0 && int64(n) > t.offer.Size-t.bytesReceived {
			n = int(t.offer.Size - t.bytesReceived) // never store more than was offered
		}
		if n > 0 {
			data := buf[:n]
			if k := min(int64(n), overlapEnd-t.bytesReceived); k > 0 {
				if _, readFileErr := file.ReadAt(onDisk[:k], t.bytesReceived); readFileErr != nil {
					return fmt.Errorf("reading part file: %w", readFileErr)
				}
				if !bytes.Equal(onDisk[:k], data[:k]) {
					t.mu.Lock()
					t.discard = true
					t.mu.Unlock()
					return ErrResumeMismatch
				}
				data = data[k:]
			}
			if _, writeErr := file.Write(data); writeErr != nil {
				return fmt.Errorf("writing to file: %w", writeErr)
			}

			t.mu.Lock()
			t.bytesReceived += int64(n)
			received := t.bytesReceived
			t.mu.Unlock()

			// DCC ACK: the sender (e.g. iroffer) waits for the low 32 bits of the
			// total byte count echoed back before it closes the connection. Without
			// this, the socket stays open until the bot's own idle timeout even
			// though the transfer is complete.
			var ack [4]byte
			binary.BigEndian.PutUint32(ack[:], uint32(received))
			conn.Write(ack[:]) // best-effort; a write error surfaces on the next read

			// Report progress every 500ms
			now := time.Now()
			if t.progressCh != nil && now.Sub(lastProgressTime) >= 500*time.Millisecond {
				elapsed := now.Sub(lastProgressTime).Seconds()
				var speed int64
				if elapsed > 0 {
					speed = int64(float64(received-lastProgressBytes) / elapsed)
				}

				t.mu.Lock()
				if speed > t.peakSpeed {
					t.peakSpeed = speed
				}
				peak := t.peakSpeed
				t.mu.Unlock()

				var pct float64
				if t.offer.Size > 0 {
					pct = float64(received) / float64(t.offer.Size) * 100
				}

				totalElapsed := now.Sub(t.startTime).Seconds()
				var avgSpeed int64
				if totalElapsed > 0 {
					avgSpeed = int64(float64(received-t.resume) / totalElapsed)
				}

				select {
				case t.progressCh <- TransferProgress{
					BytesReceived: received,
					TotalSize:     t.offer.Size,
					Speed:         speed,
					PeakSpeed:     peak,
					AverageSpeed:  avgSpeed,
					Percentage:    pct,
				}:
				default:
				}

				lastProgressTime = now
				lastProgressBytes = received
			}

			if t.offer.Size > 0 && received >= t.offer.Size {
				break
			}
		}

		if readErr != nil {
			if readErr == io.EOF {
				if t.offer.Size > 0 && t.bytesReceived < t.offer.Size {
					return fmt.Errorf("bot closed the connection after %d of %d bytes", t.bytesReceived, t.offer.Size)
				}
				break
			}
			return fmt.Errorf("reading from connection: %w", readErr)
		}
	}

	// Send final progress
	if t.progressCh != nil {
		totalElapsed := time.Since(t.startTime).Seconds()
		var avgSpeed int64
		if totalElapsed > 0 {
			avgSpeed = int64(float64(t.bytesReceived-t.resume) / totalElapsed)
		}
		select {
		case t.progressCh <- TransferProgress{
			BytesReceived: t.bytesReceived,
			TotalSize:     t.offer.Size,
			Speed:         0,
			PeakSpeed:     t.peakSpeed,
			AverageSpeed:  avgSpeed,
			Percentage:    100,
		}:
		default:
		}
	}

	// Rename .part to final
	if err := file.Close(); err != nil { // e.g. disk full on a network mount
		return fmt.Errorf("closing part file: %w", err)
	}
	if err := os.Rename(t.partPath, t.destPath); err != nil {
		// If the .part file is gone but the final file already exists, a previous
		// transfer completed it (e.g. service restart after successful rename).
		if os.IsNotExist(err) {
			if _, statErr := os.Stat(t.destPath); statErr == nil {
				log.Printf("part file gone but final file exists at %s — treating as complete", t.destPath)
				return nil
			}
		}
		return fmt.Errorf("renaming part file: %w", err)
	}

	return nil
}

// verifies reports whether the sender first has to repeat ResumeOverlap bytes
// of the .part, from the agreed position or, unconfirmed, from 0.
func (t *Transfer) verifies() bool { return t.resume > 0 || t.unconfirmed }

// openPart opens the .part for writing: emptied, or, to continue one,
// positioned after the bytes the sender has to repeat.
func (t *Transfer) openPart() (*os.File, error) {
	if !t.verifies() {
		file, err := os.Create(t.partPath)
		if err != nil {
			return nil, fmt.Errorf("creating part file: %w", err)
		}
		return file, nil
	}
	file, err := os.OpenFile(t.partPath, os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("opening part file: %w", err)
	}
	end := t.resume + ResumeOverlap
	info, err := file.Stat()
	if err == nil && info.Size() < end {
		err = fmt.Errorf("part file changed: %d bytes, expected at least %d", info.Size(), end)
	}
	if err == nil {
		_, err = file.Seek(end, io.SeekStart)
	}
	if err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}
