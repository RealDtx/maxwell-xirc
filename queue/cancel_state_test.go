package queue

import (
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/RealDtx/maxwell-irc/config"
	"github.com/RealDtx/maxwell-irc/dcc"
	"github.com/RealDtx/maxwell-irc/irc"
)

// A cancel that doesn't interrupt the transfer (it lands as the last bytes
// arrive) must still leave the download cancelled and discard the file.
func TestCancelledStaysCancelled(t *testing.T) {
	store, done := newTestStore(t)
	t.Cleanup(done)
	root := t.TempDir()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	bus := irc.NewEventBus()
	e := NewEngine(store, bus, irc.NewManager(store, bus), &config.StorageConfig{DownloadsDir: filepath.Join(root, "dl"), TempDir: root, MinFreeSpace: "1MB"}, 2)
	dl, err := e.queue.Add(1, "#c", "Bot", 1, "f.bin", 5, false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		c, err := l.Accept()
		if err == nil {
			if err := e.queue.Cancel(dl.ID); err != nil {
				t.Error(err)
			}
			c.Write([]byte("12345"))
			c.Close()
		}
	}()

	temp := filepath.Join(root, "f.bin")
	e.runTransfer(dl.ID, &dcc.DCCOffer{Filename: "f.bin", IP: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, Size: 5}, temp, nil)

	if d, _ := store.GetDownload(dl.ID); d.Status != "cancelled" {
		t.Errorf("after transfer: status %s, want cancelled", d.Status)
	}
	for _, p := range []string{temp, filepath.Join(root, "dl", "f.bin")} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("file of cancelled download kept at %s", p)
		}
	}
	e.queue.MarkNeedsAction(dl.ID, "passive")
	if d, _ := store.GetDownload(dl.ID); d.Status != "cancelled" {
		t.Errorf("after MarkNeedsAction: status %s, want cancelled", d.Status)
	}
}
