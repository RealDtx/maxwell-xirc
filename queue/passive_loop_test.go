package queue

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/RealDtx/maxwell-irc/config"
	"github.com/RealDtx/maxwell-irc/irc"
)

// Answering a passive offer can take seconds (public IP lookup); the event
// loop must not wait for it, or later offers are lost.
func TestPassiveOfferDoesNotBlockEventLoop(t *testing.T) {
	// A DNS server that never answers, for the configured public host name.
	release := make(chan struct{})
	old := net.DefaultResolver
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil, errors.New("no DNS in this test")
	}}
	defer func() { net.DefaultResolver = old }()

	store, cleanup := newTestStore(t)
	defer cleanup()
	bus := irc.NewEventBus()
	dir := t.TempDir()
	engine := NewEngine(store, bus, irc.NewManager(store, bus),
		&config.StorageConfig{DownloadsDir: dir, TempDir: dir, MinFreeSpace: "1MB"}, 2)
	engine.SetPassive("40000-40010", "public.example.invalid")

	dl, err := engine.queue.Add(1, "#c", "BotA", 1, "a.bin", 1, false, false, true)
	if err != nil {
		t.Fatal(err)
	}
	engine.RegisterPendingRequest(dl.ID, 1, "BotA")

	handled := make(chan struct{})
	go func() {
		engine.handleMessage(irc.Event{Type: irc.EventIRCMessage, ServerID: 1, Nick: "BotA", Channel: "BotA",
			Data: map[string]string{"type": "ctcp", "message": "DCC SEND a.bin 2130706433 0 1 7"}})
		close(handled)
	}()
	select {
	case <-handled:
	case <-time.After(time.Second):
		t.Error("handleMessage still waiting for the public IP after 1s")
	}
	close(release)
	<-handled
	engine.wg.Wait()

	got, _ := store.GetDownload(dl.ID)
	if got.Status != "failed" {
		t.Errorf("status = %s (%s), want failed once the lookup gave up", got.Status, got.ErrorMessage)
	}
}
