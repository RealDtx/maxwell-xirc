package queue

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/RealDtx/maxwell-irc/config"
	"github.com/RealDtx/maxwell-irc/db"
	"github.com/RealDtx/maxwell-irc/dcc"
	"github.com/RealDtx/maxwell-irc/irc"
)

// hookStore lets a test act in the middle of an engine operation.
type hookStore struct {
	db.Store
	onUpdate func(*db.Download) error
	onList   func(status string)
}

func (s *hookStore) UpdateDownload(d *db.Download) error {
	if s.onUpdate != nil {
		if err := s.onUpdate(d); err != nil {
			return err
		}
	}
	return s.Store.UpdateDownload(d)
}

func (s *hookStore) GetDownloads(status string) ([]db.Download, error) {
	if s.onList != nil {
		s.onList(status)
	}
	return s.Store.GetDownloads(status)
}

type raceRig struct {
	t      *testing.T
	e      *Engine
	store  *hookStore
	server int64
	lines  chan string // PRIVMSG texts the bot received
	events <-chan irc.Event
}

// newRaceRig builds an engine with a connected IRC server whose traffic the
// test can read.
func newRaceRig(t *testing.T) *raceRig {
	t.Helper()
	base, done := newTestStore(t)
	t.Cleanup(done)
	r := &raceRig{t: t, store: &hookStore{Store: base}, lines: make(chan string, 64)}

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		for s := bufio.NewScanner(c); s.Scan(); {
			if strings.HasPrefix(s.Text(), "USER ") {
				c.Write([]byte(":srv 001 n :welcome\r\n"))
			}
			if _, msg, ok := strings.Cut(s.Text(), "PRIVMSG Bot :"); ok {
				r.lines <- msg
			}
		}
	}()

	srv := &db.Server{Name: "s", Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, Nickname: "n", Enabled: true}
	if err := r.store.CreateServer(srv); err != nil {
		t.Fatal(err)
	}
	r.server = srv.ID
	bus := irc.NewEventBus()
	mgr := irc.NewManager(r.store, bus)
	if err := mgr.LoadFromStore(); err != nil {
		t.Fatal(err)
	}
	if err := mgr.ConnectServer(srv.ID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { mgr.DisconnectServer(srv.ID) })
	for start := time.Now(); mgr.GetConnection(srv.ID).Status() != irc.StatusConnected; {
		if time.Since(start) > 2*time.Second {
			t.Fatal("fake IRC server: not connected")
		}
		time.Sleep(5 * time.Millisecond)
	}
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "dl"), 0755); err != nil { // the disk check needs it
		t.Fatal(err)
	}
	r.e = NewEngine(r.store, bus, mgr, &config.StorageConfig{DownloadsDir: filepath.Join(root, "dl"), TempDir: root, MinFreeSpace: "1MB"}, 2)
	r.store.SetBotSSL(srv.ID, "Bot", false)
	r.events = bus.Subscribe()
	return r
}

func (r *raceRig) add(pack int, name string) *db.Download {
	r.t.Helper()
	dl, err := r.e.queue.Add(r.server, "#c", "Bot", pack, name, 5, false, false, false)
	if err != nil {
		r.t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond) // the queue is served oldest first
	return dl
}

func (r *raceRig) sent() []string {
	var out []string
	for {
		select {
		case l := <-r.lines:
			out = append(out, l)
		case <-time.After(300 * time.Millisecond):
			return out
		}
	}
}

func (r *raceRig) offer(name string, port int) {
	r.e.handleMessage(irc.Event{Type: irc.EventIRCMessage, ServerID: r.server, Nick: "Bot",
		Data: map[string]string{"type": "ctcp", "message": fmt.Sprintf(`DCC SEND "%s" 2130706433 %d 5`, name, port)}})
	r.e.wg.Wait()
}

func (r *raceRig) sawFailedEvent() bool {
	for {
		select {
		case ev := <-r.events:
			if data, ok := ev.Data.(map[string]interface{}); ok && ev.Type == irc.EventDownloadStatus && data["status"] == "failed" {
				return true
			}
		default:
			return false
		}
	}
}

func (r *raceRig) status(id int64) string {
	d, err := r.store.GetDownload(id)
	if err != nil {
		r.t.Fatal(err)
	}
	return d.Status
}

// botPort serves one DCC connection.
func botPort(t *testing.T, fn func(net.Conn)) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		if c, err := l.Accept(); err == nil {
			fn(c)
			c.Close()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

func TestCancelDoesNotRedispatch(t *testing.T) {
	r := newRaceRig(t)
	a := r.add(1, "a.bin")
	r.e.TryDispatchQueued()
	if got := r.sent(); !slices.Equal(got, []string{"xdcc send #1"}) {
		t.Fatalf("setup: sent %q", got)
	}
	pumped := make(chan struct{})
	r.store.onUpdate = func(d *db.Download) error {
		if d.Status == "cancelled" { // a pump runs while the status is being written
			go func() { r.e.TryDispatchQueued(); close(pumped) }()
			select {
			case <-pumped:
			case <-time.After(200 * time.Millisecond):
			}
		}
		return nil
	}
	if err := r.e.Cancel(a.ID); err != nil {
		t.Fatal(err)
	}
	<-pumped
	if got := r.sent(); !slices.Equal(got, []string{"xdcc remove 1"}) {
		t.Errorf("after cancel the bot got %q, want only the removal", got)
	}
}

func TestCancelAfterOfferSendsCancel(t *testing.T) {
	r := newRaceRig(t)
	a := r.add(1, "a.bin")
	r.e.queue.Update(a.ID, func(d *db.Download) bool { d.Status = "downloading"; return true })
	if err := r.e.Cancel(a.ID); err != nil {
		t.Fatal(err)
	}
	if got := r.sent(); !slices.Equal(got, []string{"xdcc cancel"}) {
		t.Errorf("sent %q, want xdcc cancel", got)
	}
}

func TestRefusedCancelTouchesNothing(t *testing.T) {
	r := newRaceRig(t)
	a := r.add(1, "a.bin")
	r.e.queue.Update(a.ID, func(d *db.Download) bool { d.Status = "processing"; return true })
	r.e.RegisterPendingRequest(a.ID, r.server, "Bot")
	closed, _ := net.Listen("tcp", "127.0.0.1:0")
	port := closed.Addr().(*net.TCPAddr).Port
	closed.Close()
	tr := dcc.NewTransfer(&dcc.DCCOffer{Filename: "a.bin", IP: "127.0.0.1", Port: port, Size: 5}, filepath.Join(t.TempDir(), "a.bin"), nil)
	r.e.activeTransfers[a.ID] = tr

	if err := r.e.Cancel(a.ID); !errors.Is(err, ErrStatus) {
		t.Fatalf("Cancel of processing download = %v, want ErrStatus", err)
	}
	if got := r.sent(); len(got) != 0 {
		t.Errorf("refused cancel sent %q", got)
	}
	if errors.Is(tr.Start(), dcc.ErrCancelled) {
		t.Error("refused cancel interrupted the transfer")
	}
	if r.e.GetPendingRequest(r.server, "Bot") == nil {
		t.Error("refused cancel freed the pending slot")
	}
}

func TestCancelWhileOfferIsRouted(t *testing.T) {
	r := newRaceRig(t)
	a := r.add(1, "a.bin")
	b := r.add(2, "b.bin")
	r.e.queue.MarkFailed(b.ID, "timeout")
	r.e.RegisterPendingRequest(a.ID, r.server, "Bot")
	var once sync.Once
	r.store.onList = func(status string) {
		if status == "" { // the offer for b.bin is being matched to its download
			once.Do(func() {
				if err := r.e.Cancel(a.ID); err != nil {
					t.Error(err)
				}
			})
		}
	}
	r.offer("b.bin", botPort(t, func(c net.Conn) { c.Write([]byte("12345")) }))

	if p := r.e.GetPendingRequest(r.server, "Bot"); p != nil && p.DownloadID == a.ID {
		t.Error("cancelled download still occupies the bot's pending slot")
	}
	if got := r.sent(); !slices.Contains(got, "xdcc remove 1") {
		t.Errorf("sent %q, want xdcc remove 1", got)
	}
}

func TestCancelBeforeRegistrationStopsTransfer(t *testing.T) {
	r := newRaceRig(t)
	a := r.add(1, "a.bin")
	r.e.queue.Cancel(a.ID)
	port := botPort(t, func(c net.Conn) { time.Sleep(3 * time.Second) })
	start := time.Now()
	r.e.runTransfer(a.ID, &dcc.DCCOffer{Filename: "a.bin", IP: "127.0.0.1", Port: port, Size: 5}, filepath.Join(t.TempDir(), "a.bin"), nil)
	if d := time.Since(start); d > time.Second {
		t.Errorf("cancelled transfer kept running for %s", d)
	}
}

func TestOldTransferKeepsNewEntry(t *testing.T) {
	r := newRaceRig(t)
	a := r.add(1, "a.bin")
	newer := dcc.NewTransfer(&dcc.DCCOffer{}, filepath.Join(t.TempDir(), "x"), nil)
	port := botPort(t, func(c net.Conn) {
		r.e.transferMu.Lock()
		r.e.activeTransfers[a.ID] = newer // a retry's transfer took over
		r.e.transferMu.Unlock()
		c.Write([]byte("12345"))
	})
	r.e.runTransfer(a.ID, &dcc.DCCOffer{Filename: "a.bin", IP: "127.0.0.1", Port: port, Size: 5}, filepath.Join(t.TempDir(), "a.bin"), nil)
	r.e.transferMu.Lock()
	defer r.e.transferMu.Unlock()
	if r.e.activeTransfers[a.ID] != newer {
		t.Error("finished transfer removed the newer transfer's entry")
	}
}

func TestFailureAfterCancelIsSilent(t *testing.T) {
	r := newRaceRig(t)
	a := r.add(1, "a.bin")
	port := botPort(t, func(c net.Conn) {
		r.e.queue.Cancel(a.ID)
		c.Write([]byte("12"))
	})
	r.e.runTransfer(a.ID, &dcc.DCCOffer{Filename: "a.bin", IP: "127.0.0.1", Port: port, Size: 5}, filepath.Join(t.TempDir(), "a.bin"), nil)
	if s := r.status(a.ID); s != "cancelled" {
		t.Errorf("status %s, want cancelled", s)
	}
	if r.sawFailedEvent() {
		t.Error("published a failed event for a cancelled download")
	}
	if h, err := r.store.GetDownloadHistory(0, 10); err != nil || len(h) != 0 {
		t.Errorf("recorded stats %+v (err %v) for a cancelled download", h, err)
	}
}

func TestMismatchOfCancelledIsSilent(t *testing.T) {
	r := newRaceRig(t)
	a := r.add(1, "wanted.bin")
	r.e.queue.Cancel(a.ID)
	r.e.RegisterPendingRequest(a.ID, r.server, "Bot")
	r.offer("other.bin", 4500)
	if r.sawFailedEvent() {
		t.Error("published a failed event for a cancelled download")
	}
}

func TestIgnoredOfferPumpsQueue(t *testing.T) {
	r := newRaceRig(t)
	a := r.add(1, "a.bin")
	r.e.queue.Cancel(a.ID)
	r.e.RegisterPendingRequest(a.ID, r.server, "Bot")
	r.add(2, "b.bin")
	r.offer("a.bin", 4500)
	if got := r.sent(); !slices.Contains(got, "xdcc send #2") {
		t.Errorf("sent %q, want the next pack requested", got)
	}
}

func TestOfferSaveErrorFailsDownload(t *testing.T) {
	r := newRaceRig(t)
	a := r.add(1, "a.bin")
	r.e.RegisterPendingRequest(a.ID, r.server, "Bot")
	r.add(2, "b.bin")
	r.store.onUpdate = func(d *db.Download) error {
		if d.Status == "downloading" {
			return errors.New("database is locked")
		}
		return nil
	}
	r.offer("a.bin", 4500)
	if s := r.status(a.ID); s != "failed" {
		t.Errorf("status %s, want failed", s)
	}
	if !r.sawFailedEvent() {
		t.Error("no failed event")
	}
	if got := r.sent(); !slices.Contains(got, "xdcc send #2") {
		t.Errorf("sent %q, want the next pack requested", got)
	}
}

// A passive offer is answered off the event loop, so a cancel can land while
// that is still running, before the transfer is registered.
func TestCancelWhileAnsweringPassiveOffer(t *testing.T) {
	r := newRaceRig(t)
	r.e.SetPassive("41000-41050", "127.0.0.1")
	a := r.add(1, "a.bin")
	r.e.queue.Update(a.ID, func(d *db.Download) bool { d.Status = "downloading"; return true })
	if err := r.e.Cancel(a.ID); err != nil {
		t.Fatal(err)
	}
	r.sent() // the XDCC CANCEL

	done := make(chan struct{})
	r.e.wg.Add(1)
	go func() {
		defer close(done)
		r.e.startTransfer(a, "Bot", &dcc.DCCOffer{Filename: "a.bin", Size: 5, Passive: true, Token: "7"},
			filepath.Join(t.TempDir(), "a.bin"), "41000-41050", r.e.cancelCount(a.ID))
	}()
	reply := strings.Fields(strings.Trim(<-r.lines, "\x01")) // DCC SEND file ip port size token
	addr := net.JoinHostPort("127.0.0.1", reply[4])
	select {
	case <-done:
		if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
			c.Close()
			t.Error("listener of the cancelled transfer is still open")
		}
	case <-time.After(2 * time.Second):
		t.Error("cancelled passive transfer is still waiting for the bot")
		if c, err := net.Dial("tcp", addr); err == nil {
			c.Close() // hang up, or the listener waits two minutes
		}
		<-done
	}
}

// Cancel and retry can both happen while a passive offer is being answered. The
// row is "queued" again then, so the old answer must notice the cancel itself.
func TestCancelAndRetryWhileAnsweringPassiveOffer(t *testing.T) {
	// A DNS server that answers nothing until released, for the public host name.
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	old := net.DefaultResolver
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		once.Do(func() { close(entered) })
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil, errors.New("no DNS in this test")
	}}
	defer func() { net.DefaultResolver = old }()

	r := newRaceRig(t) // dials 127.0.0.1, so it needs no DNS
	r.e.SetPassive("41000-41050", "public.example.invalid")
	a := r.add(1, "a.bin")
	r.e.queue.Update(a.ID, func(d *db.Download) bool { d.Status = "downloading"; return true })

	done := make(chan struct{})
	r.e.wg.Add(1)
	go func() {
		defer close(done)
		r.e.startTransfer(a, "Bot", &dcc.DCCOffer{Filename: "a.bin", Size: 5, Passive: true, Token: "7"},
			filepath.Join(t.TempDir(), "a.bin"), "41000-41050", r.e.cancelCount(a.ID))
	}()
	<-entered
	if err := r.e.Cancel(a.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.e.queue.Retry(a.ID); err != nil {
		t.Fatal(err)
	}
	close(release)
	<-done

	if s := r.status(a.ID); s == "failed" {
		t.Error("the cancelled attempt marked the retried download failed")
	}
	if r.sawFailedEvent() {
		t.Error("published a failed event for the retried download")
	}
}

// Cancel and retry between the offer being saved and the transfer goroutine
// starting: the row is "queued" again, and the old offer must not be used.
func TestCancelAndRetryBeforeTransferStarts(t *testing.T) {
	r := newRaceRig(t)
	a := r.add(1, "a.bin")
	r.e.RegisterPendingRequest(a.ID, r.server, "Bot")
	connected := make(chan struct{}, 1)
	port := botPort(t, func(c net.Conn) { connected <- struct{}{}; c.Write([]byte("fresh")) })

	var once sync.Once
	r.store.onList = func(status string) {
		if status != "" { // "": the listing that follows saving the offer
			return
		}
		once.Do(func() {
			if err := r.e.Cancel(a.ID); err != nil {
				t.Error(err)
			}
			if err := r.e.queue.Retry(a.ID); err != nil {
				t.Error(err)
			}
		})
	}
	r.offer("a.bin", port)

	select {
	case <-connected:
		t.Error("the cancelled offer was downloaded")
	case <-time.After(200 * time.Millisecond):
	}
	if s := r.status(a.ID); s != "queued" {
		t.Errorf("status %s, want queued", s)
	}
}
