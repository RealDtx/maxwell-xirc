package queue

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/RealDtx/maxwell-irc/config"
	"github.com/RealDtx/maxwell-irc/irc"
)

func receiveOffer(t *testing.T, name, queued, body string, pre func(temp string)) (string, *Engine, int64) {
	store, done := newTestStore(t)
	t.Cleanup(done)
	root := t.TempDir()
	temp := filepath.Join(root, "a", "b", "temp")
	os.MkdirAll(temp, 0755)
	if pre != nil {
		pre(temp)
	}
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	t.Cleanup(func() { l.Close() })
	go func() {
		c, err := l.Accept()
		if err == nil {
			c.Write([]byte(body))
			time.Sleep(300 * time.Millisecond)
			c.Close()
		}
	}()
	bus := irc.NewEventBus()
	e := NewEngine(store, bus, irc.NewManager(store, bus), &config.StorageConfig{DownloadsDir: filepath.Join(root, "dl"), TempDir: temp, MinFreeSpace: "1MB"}, 2)
	os.MkdirAll(filepath.Join(root, "dl"), 0755)
	dl, err := e.queue.Add(1, "#c", "Bot", 1, queued, 1, false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	e.RegisterPendingRequest(dl.ID, 1, "Bot")
	e.handleMessage(irc.Event{Type: irc.EventIRCMessage, ServerID: 1, Nick: "Bot", Data: map[string]string{"type": "ctcp",
		"message": fmt.Sprintf(`DCC SEND "%s" 2130706433 %d %d`, name, l.Addr().(*net.TCPAddr).Port, len(body))}})
	e.wg.Wait()
	d, _ := store.GetDownload(dl.ID)
	t.Logf("status=%s dest=%s err=%q", d.Status, d.DestinationPath, d.ErrorMessage)
	return root, e, dl.ID
}

func TestStalePartCorrupts(t *testing.T) {
	root, _, _ := receiveOffer(t, "f.bin", "f.bin", "0123456789", func(temp string) { os.WriteFile(filepath.Join(temp, "f.bin.part"), []byte("01234"), 0644) })
	b, err := os.ReadFile(filepath.Join(root, "dl", "f.bin"))
	if err != nil || string(b) != "0123456789" {
		t.Errorf("content %q err=%v, want 0123456789", b, err)
	}
}
