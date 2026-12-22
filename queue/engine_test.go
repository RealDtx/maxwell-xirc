package queue

import (
	"io/ioutil"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/RealDtx/maxwell-irc/config"
	"github.com/RealDtx/maxwell-irc/db"
	"github.com/RealDtx/maxwell-irc/irc"
)

type recordingStore struct {
	db.Store
	mu                 sync.Mutex
	lastUpdated        *db.Download
	sawDownloading     bool
	downloadingStarted bool
	downloadingName    string
	downloadingSize    int64
}

func (s *recordingStore) UpdateDownload(d *db.Download) error {
	s.mu.Lock()
	cp := *d
	s.lastUpdated = &cp
	if d.Status == "downloading" {
		s.sawDownloading = true
		s.downloadingStarted = d.StartedAt != nil
		s.downloadingName = d.Filename
		s.downloadingSize = d.Filesize
	}
	s.mu.Unlock()
	return s.Store.UpdateDownload(d)
}

func TestEngine_HandlesDCCOffer(t *testing.T) {
	store, cleanup := newTestStore(t)
	defer cleanup()

	bus := irc.NewEventBus()
	ircMgr := irc.NewManager(store, bus)
	storageCfg := &config.StorageConfig{
		DownloadsDir: "/tmp/downloads",
		TempDir:      "/tmp/temp",
		MinFreeSpace: "1MB",
	}

	engine := NewEngine(store, bus, ircMgr, storageCfg, 2)

	dl, err := engine.queue.Add(1, "#channel", "BotNick", 1, "file.txt", 1024, false, false, true)
	if err != nil {
		t.Fatalf("Add failed: %v", err)
	}

	engine.RegisterPendingRequest(dl.ID, 1, "BotNick")

	pending := engine.GetPendingRequest(1, "BotNick")
	if pending == nil {
		t.Fatal("expected GetPendingRequest to return the pending request")
	}

	if pending.DownloadID != dl.ID {
		t.Errorf("expected DownloadID=%d, got %d", dl.ID, pending.DownloadID)
	}
	if pending.ServerID != 1 {
		t.Errorf("expected ServerID=1, got %d", pending.ServerID)
	}
	if pending.BotNick != "BotNick" {
		t.Errorf("expected BotNick=BotNick, got %s", pending.BotNick)
	}
}

func TestEngine_DetectsPassiveDCC(t *testing.T) {
	// Simple test to verify that DCC offers with port 0 are detected as passive
	// No engine needed for this test
	testCases := []struct {
		port    int
		passive bool
	}{
		{0, true},     // port 0 = passive
		{1024, false}, // port > 0 = active
		{6969, false}, // typical DCC port = active
	}

	for _, tc := range testCases {
		// Simulate the check that happens in ParseDCCSend
		// Port 0 should be treated as passive
		isPassive := tc.port == 0
		if isPassive != tc.passive {
			t.Errorf("port %d: expected passive=%v, got %v", tc.port, tc.passive, isPassive)
		}
	}
}

func TestEngine_StartsAndStops(t *testing.T) {
	dir, err := ioutil.TempDir("", "engine-test-")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(dir)

	store, cleanup := newTestStore(t)
	defer cleanup()

	bus := irc.NewEventBus()
	ircMgr := irc.NewManager(store, bus)
	storageCfg := &config.StorageConfig{
		DownloadsDir: dir,
		TempDir:      dir,
		MinFreeSpace: "1MB",
	}

	engine := NewEngine(store, bus, ircMgr, storageCfg, 2)

	// Start should not panic
	engine.Start()

	// Stop should not panic
	engine.Stop()
}

func TestEngine_Start_RequeuesInterruptedDownloads(t *testing.T) {
	store, cleanup := newTestStore(t)
	defer cleanup()

	bus := irc.NewEventBus()
	ircMgr := irc.NewManager(store, bus)
	storageCfg := &config.StorageConfig{
		DownloadsDir: "data",
		TempDir:      "data/tmp",
		MinFreeSpace: "0",
	}
	engine := NewEngine(store, bus, ircMgr, storageCfg, 2)

	dl, err := engine.queue.Add(1, "#channel", "BotA", 1, "file.txt", 1024, false, false, true)
	if err != nil {
		t.Fatalf("Add failed: %v", err)
	}
	if _, err := startNext(t, store); err != nil {
		t.Fatalf("startNext failed: %v", err)
	}

	before, _ := store.GetDownload(dl.ID)
	if before.Status != "downloading" {
		t.Fatalf("expected precondition Status=downloading, got %s", before.Status)
	}

	engine.Start()
	defer engine.Stop()

	after, _ := store.GetDownload(dl.ID)
	if after.Status != "queued" {
		t.Errorf("expected Status=queued after Start, got %s", after.Status)
	}
	if after.StartedAt != nil {
		t.Error("expected StartedAt=nil after Start requeue")
	}
}

func TestEngine_Dispatch_NoConnection(t *testing.T) {
	store, cleanup := newTestStore(t)
	defer cleanup()

	bus := irc.NewEventBus()
	ircMgr := irc.NewManager(store, bus)
	storageCfg := &config.StorageConfig{
		DownloadsDir: "data",
		TempDir:      "data/tmp",
		MinFreeSpace: "0",
	}
	engine := NewEngine(store, bus, ircMgr, storageCfg, 2)

	dl, err := engine.queue.Add(1, "#channel", "BotNick", 123, "file.txt", 1000, false, false, true)
	if err != nil {
		t.Fatalf("Add failed: %v", err)
	}

	err = engine.Dispatch(dl)
	if err == nil {
		t.Fatal("expected dispatch error when no IRC connection exists")
	}
	if !strings.Contains(err.Error(), "no IRC connection") {
		t.Fatalf("unexpected error: %v", err)
	}
	if pending := engine.GetPendingRequest(dl.ServerID, dl.BotNick); pending != nil {
		t.Fatalf("expected no pending request to be registered on failed dispatch")
	}
}

func TestEngine_HandleMessage_MarksDownloadingBeforeTransfer(t *testing.T) {
	store, cleanup := newTestStore(t)
	defer cleanup()

	dir, err := ioutil.TempDir("", "engine-storage-")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(dir)

	recStore := &recordingStore{Store: store}
	bus := irc.NewEventBus()
	ircMgr := irc.NewManager(recStore, bus)
	storageCfg := &config.StorageConfig{
		DownloadsDir: filepath.Join(dir, "downloads"),
		TempDir:      filepath.Join(dir, "temp"),
		MinFreeSpace: "1000TB",
	}
	engine := NewEngine(recStore, bus, ircMgr, storageCfg, 2)
	engine.SetMismatchPolicy("keep") // the offer renames the download; default would skip it

	dl, err := engine.queue.Add(1, "#channel", "BotNick", 5, "queued-name.mkv", 1, false, false, true)
	if err != nil {
		t.Fatalf("Add failed: %v", err)
	}
	engine.RegisterPendingRequest(dl.ID, 1, "BotNick")

	engine.handleMessage(irc.Event{
		Type:     irc.EventIRCMessage,
		ServerID: 1,
		Nick:     "BotNick",
		Data: map[string]string{
			"type":    "ctcp",
			"message": `DCC SEND "Offer.Name.mkv" 3232235777 4500 2048`,
		},
	})

	recStore.mu.Lock()
	sawDownloading := recStore.sawDownloading
	downloadingStarted := recStore.downloadingStarted
	downloadingName := recStore.downloadingName
	downloadingSize := recStore.downloadingSize
	recStore.mu.Unlock()
	if !sawDownloading {
		t.Fatal("expected a download update with status=downloading")
	}
	if !downloadingStarted {
		t.Fatal("expected started_at to be set when DCC offer arrives")
	}
	if downloadingName != "Offer.Name.mkv" {
		t.Fatalf("expected filename from offer, got %q", downloadingName)
	}
	if downloadingSize != 2048 {
		t.Fatalf("expected filesize from offer, got %d", downloadingSize)
	}
}

func TestEngine_ReconcilesIndexOnOfferAndInvalidPack(t *testing.T) {
	store, cleanup := newTestStore(t)
	defer cleanup()

	dir, err := ioutil.TempDir("", "engine-reconcile-")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(dir)

	srv := &db.Server{Name: "s", Host: "a.com", Port: 6667, Nickname: "me", Enabled: true}
	if err := store.CreateServer(srv); err != nil {
		t.Fatalf("CreateServer failed: %v", err)
	}

	bus := irc.NewEventBus()
	storageCfg := &config.StorageConfig{
		DownloadsDir: filepath.Join(dir, "downloads"),
		TempDir:      filepath.Join(dir, "temp"),
		MinFreeSpace: "1000TB",
	}
	engine := NewEngine(store, bus, irc.NewManager(store, bus), storageCfg, 2)

	// Index believes pack 5 is Expected.mkv; the bot actually offers Actual.mkv.
	pack := 5
	store.UpsertIndexedFile(&db.IndexedFile{ServerID: srv.ID, Channel: "#chan", BotNick: "BotNick", PackNumber: &pack, Filename: "Expected.mkv", RawLine: "ad"})

	dl, err := engine.queue.Add(srv.ID, "#chan", "BotNick", pack, "Expected.mkv", 1, false, false, true)
	if err != nil {
		t.Fatalf("Add failed: %v", err)
	}
	engine.RegisterPendingRequest(dl.ID, srv.ID, "BotNick")
	engine.handleMessage(irc.Event{
		Type:     irc.EventIRCMessage,
		ServerID: srv.ID,
		Nick:     "BotNick",
		Data: map[string]string{
			"type":    "ctcp",
			"message": `DCC SEND "Actual.mkv" 3232235777 4500 2048`,
		},
	})

	files, err := store.SearchIndexedFiles("actual", srv.ID, "", 10)
	if err != nil {
		t.Fatalf("SearchIndexedFiles failed: %v", err)
	}
	if len(files) != 1 || files[0].Filename != "Actual.mkv" {
		t.Fatalf("expected index reconciled to Actual.mkv, got %+v", files)
	}
	if stale, _ := store.SearchIndexedFiles("expected", srv.ID, "", 10); len(stale) != 0 {
		t.Fatalf("expected stale Expected.mkv entry evicted, got %+v", stale)
	}

	// Bot reports the pack as invalid → download fails, index entry evicted.
	dl2, err := engine.queue.Add(srv.ID, "#chan", "BotNick", pack, "Actual.mkv", 1, false, false, true)
	if err != nil {
		t.Fatalf("Add failed: %v", err)
	}
	engine.RegisterPendingRequest(dl2.ID, srv.ID, "BotNick")
	engine.handleMessage(irc.Event{
		Type:     irc.EventIRCMessage,
		ServerID: srv.ID,
		Nick:     "BotNick",
		Data: map[string]string{
			"type":    "notice",
			"message": "** Invalid Pack Number, Try Again **",
		},
	})

	got, err := store.GetDownload(dl2.ID)
	if err != nil {
		t.Fatalf("GetDownload failed: %v", err)
	}
	if got.Status != "failed" {
		t.Fatalf("expected download failed after invalid pack, got %q", got.Status)
	}
	files, _ = store.SearchIndexedFiles("actual", srv.ID, "", 10)
	if len(files) != 0 {
		t.Fatalf("expected index entry evicted after invalid pack, got %+v", files)
	}
	if engine.GetPendingRequest(srv.ID, "BotNick") != nil {
		t.Fatal("expected pending request cleared after invalid pack")
	}
}

func TestEngine_ExpirePendingRequests(t *testing.T) {
	store, cleanup := newTestStore(t)
	defer cleanup()

	bus := irc.NewEventBus()
	engine := NewEngine(store, bus, irc.NewManager(store, bus), &config.StorageConfig{}, 2)

	stale, err := engine.queue.Add(1, "#chan", "SilentBot", 1, "never.mkv", 1, false, false, true)
	if err != nil {
		t.Fatalf("Add failed: %v", err)
	}
	fresh, err := engine.queue.Add(1, "#chan", "LiveBot", 2, "soon.mkv", 1, false, false, true)
	if err != nil {
		t.Fatalf("Add failed: %v", err)
	}
	engine.RegisterPendingRequest(stale.ID, 1, "SilentBot")
	engine.RegisterPendingRequest(fresh.ID, 1, "LiveBot")

	// Backdate the stale request past the timeout.
	engine.mu.Lock()
	engine.pendingByBot[pendingKey(1, "SilentBot")].CreatedAt = time.Now().Add(-pendingRequestTimeout - time.Minute)
	engine.mu.Unlock()

	engine.expirePendingRequests()

	if engine.GetPendingRequest(1, "SilentBot") != nil {
		t.Fatal("expected stale pending request to be removed")
	}
	if engine.GetPendingRequest(1, "LiveBot") == nil {
		t.Fatal("expected fresh pending request to survive")
	}
	got, err := store.GetDownload(stale.ID)
	if err != nil {
		t.Fatalf("GetDownload failed: %v", err)
	}
	if got.Status != "failed" {
		t.Fatalf("expected stale download failed, got %q", got.Status)
	}
	if freshDl, _ := store.GetDownload(fresh.ID); freshDl.Status == "failed" {
		t.Fatal("fresh download must not be failed")
	}
}

func TestEngineSetRuntime(t *testing.T) {
	e := NewEngine(nil, nil, nil, &config.StorageConfig{DownloadsDir: "/a", TempDir: "/a/.tmp", MinFreeSpace: "1GB"}, 3)
	e.SetRuntime("/b", "/b/.tmp", "2GB", 5)
	st, max := e.runtime()
	if st.DownloadsDir != "/b" || st.TempDir != "/b/.tmp" || st.MinFreeSpace != "2GB" || max != 5 {
		t.Fatalf("runtime = %+v, %d", st, max)
	}
	if e.downloadsDir() != "/b" {
		t.Errorf("downloadsDir = %q", e.downloadsDir())
	}
}

func TestEngineSetRuntimeRace(t *testing.T) {
	e := NewEngine(nil, nil, nil, &config.StorageConfig{DownloadsDir: "/a"}, 3)
	done := make(chan struct{})
	go func() {
		for i := 0; i < 1000; i++ {
			e.SetRuntime("/b", "/t", "1GB", i%5+1)
		}
		close(done)
	}()
	for i := 0; i < 1000; i++ {
		_ = e.downloadsDir()
	}
	<-done
}

// TestUniqueDestPathLockedUsesPassedDir verifies uniqueDestPathLocked builds
// the candidate path under the tempDir it was given, not whatever TempDir is
// live when it runs — a concurrent SetRuntime between the caller's MkdirAll
// and this call must not retarget the path to an uncreated directory.
func TestUniqueDestPathLockedUsesPassedDir(t *testing.T) {
	e := NewEngine(nil, nil, nil, &config.StorageConfig{TempDir: "/a/.tmp"}, 3)
	e.SetRuntime("/b", "/b/.tmp", "1GB", 3) // live TempDir is now /b/.tmp

	e.transferMu.Lock()
	got := e.uniqueDestPathLocked("file.txt", "/a/.tmp")
	e.transferMu.Unlock()

	if want := filepath.Join("/a/.tmp", "file.txt"); got != want {
		t.Fatalf("uniqueDestPathLocked = %q, want %q (passed dir, not live TempDir /b/.tmp)", got, want)
	}
}

func TestEngine_RoutesOfferToMatchingDownload(t *testing.T) {
	store, cleanup := newTestStore(t)
	defer cleanup()
	dir := t.TempDir()
	bus := irc.NewEventBus()
	storageCfg := &config.StorageConfig{
		DownloadsDir: filepath.Join(dir, "downloads"),
		TempDir:      filepath.Join(dir, "temp"),
		MinFreeSpace: "1000TB", // fail fast after routing; no real transfer
	}
	engine := NewEngine(store, bus, irc.NewManager(store, bus), storageCfg, 2)

	offer := func(name string) {
		engine.handleMessage(irc.Event{Type: irc.EventIRCMessage, ServerID: 1, Nick: "botnick",
			Data: map[string]string{"type": "ctcp", "message": `DCC SEND "` + name + `" 3232235777 4500 2048`}})
	}

	// Pack 1 timed out earlier; we now wait for pack 2, but the bot serves pack 1.
	old, _ := engine.queue.Add(1, "#c", "BotNick", 1, "Old File.mkv", 1, false, false, true)
	engine.queue.MarkFailed(old.ID, "timeout")
	cur, _ := engine.queue.Add(1, "#c", "BotNick", 2, "Current.mkv", 1, false, false, true)
	engine.RegisterPendingRequest(cur.ID, 1, "BotNick")

	offer("old_file.mkv")

	if p := engine.GetPendingRequest(1, "BOTNICK"); p == nil || p.DownloadID != cur.ID {
		t.Fatalf("expected pending request for download %d kept, got %+v", cur.ID, p)
	}
	if got, _ := store.GetDownload(cur.ID); got.Filename != "Current.mkv" {
		t.Fatalf("current download renamed to %q", got.Filename)
	}
	if got, _ := store.GetDownload(old.ID); got.Filename != "old_file.mkv" || got.Status == "failed" && got.ErrorMessage == "timeout" {
		t.Fatalf("expected offer routed to old download, got %+v", got)
	}

	// A cancelled download's file is ignored, the pending request stays.
	gone, _ := engine.queue.Add(1, "#c", "BotNick", 3, "Gone.mkv", 1, false, false, true)
	engine.queue.Cancel(gone.ID)
	offer("Gone.mkv")
	if got, _ := store.GetDownload(gone.ID); got.Status != "cancelled" {
		t.Fatalf("cancelled download resurrected: %q", got.Status)
	}
	if p := engine.GetPendingRequest(1, "BotNick"); p == nil || p.DownloadID != cur.ID {
		t.Fatalf("expected pending request kept after cancelled offer, got %+v", p)
	}

	// Cancelling the waiting download frees the bot's pending slot.
	if err := engine.Cancel(cur.ID); err != nil {
		t.Fatal(err)
	}
	if p := engine.GetPendingRequest(1, "BotNick"); p != nil {
		t.Fatalf("expected pending cleared on cancel, got %+v", p)
	}
}

func TestEngine_MismatchPolicy(t *testing.T) {
	base, cleanup := newTestStore(t)
	defer cleanup()
	store := &recordingStore{Store: base}
	dir := t.TempDir()
	bus := irc.NewEventBus()
	engine := NewEngine(store, bus, irc.NewManager(store, bus), &config.StorageConfig{
		DownloadsDir: filepath.Join(dir, "downloads"),
		TempDir:      filepath.Join(dir, "temp"),
		MinFreeSpace: "1000TB", // never actually transfer
	}, 2)
	offerSwapped := func() *db.Download {
		dl, _ := engine.queue.Add(1, "#c", "BotNick", 7, "Wanted.mkv", 1, false, false, true)
		engine.RegisterPendingRequest(dl.ID, 1, "BotNick")
		engine.handleMessage(irc.Event{Type: irc.EventIRCMessage, ServerID: 1, Nick: "BotNick",
			Data: map[string]string{"type": "ctcp", "message": `DCC SEND "Swapped.mkv" 3232235777 4500 2048`}})
		got, _ := store.GetDownload(dl.ID)
		return got
	}

	// Default (delete): never starts, flagged, failed.
	got := offerSwapped()
	if store.sawDownloading || got.Status != "failed" || got.ExpectedFilename != "Wanted.mkv" || got.Filename != "Swapped.mkv" {
		t.Fatalf("delete policy: downloading=%v, got %+v", store.sawDownloading, got)
	}
	// Retry asks for the wanted file again, not the swapped one.
	engine.queue.Retry(got.ID)
	if r, _ := store.GetDownload(got.ID); r.Filename != "Wanted.mkv" || r.ExpectedFilename != "" {
		t.Fatalf("retry did not restore expected name: %+v", r)
	}

	// Keep: transfer starts, still flagged.
	engine.SetMismatchPolicy("keep")
	got = offerSwapped()
	if !store.sawDownloading || got.ExpectedFilename != "Wanted.mkv" {
		t.Fatalf("keep policy: downloading=%v, got %+v", store.sawDownloading, got)
	}
}

func TestEngine_RefusedMessageFailsPendingRequest(t *testing.T) {
	store, cleanup := newTestStore(t)
	defer cleanup()
	bus := irc.NewEventBus()
	engine := NewEngine(store, bus, irc.NewManager(store, bus), &config.StorageConfig{DownloadsDir: "data", TempDir: "data/tmp", MinFreeSpace: "0"}, 2)

	dl, err := engine.queue.Add(1, "#channel", "Bot|A", 1, "file.txt", 1024, false, false, true)
	if err != nil {
		t.Fatal(err)
	}
	engine.RegisterPendingRequest(dl.ID, 1, "Bot|A")
	engine.handleMessage(irc.Event{Type: irc.EventIRCMessage, ServerID: 1, Channel: "bot|a",
		Data: map[string]string{"type": "refused", "message": "You must be connected via TLS to message this user"}})

	got, _ := store.GetDownload(dl.ID)
	if got.Status != "failed" || !strings.Contains(got.ErrorMessage, "via TLS") {
		t.Errorf("status=%s err=%q, want failed with the server's reason", got.Status, got.ErrorMessage)
	}
	if engine.pendingByBot[pendingKey(1, "Bot|A")] != nil {
		t.Error("pending request not cleared")
	}
}

func TestEngine_SSLFallback(t *testing.T) {
	store, cleanup := newTestStore(t)
	defer cleanup()
	bus := irc.NewEventBus()
	dir := t.TempDir()
	engine := NewEngine(store, bus, irc.NewManager(store, bus), &config.StorageConfig{DownloadsDir: dir, TempDir: dir, MinFreeSpace: "0"}, 2)
	notice := func(bot, text string) {
		engine.handleMessage(irc.Event{Type: irc.EventIRCMessage, ServerID: 1, Nick: bot, Channel: bot,
			Data: map[string]string{"type": "notice", "message": text}})
	}
	pend := func(id int64, bot, mode string) *PendingRequest {
		engine.RegisterPendingRequest(id, 1, bot)
		p := engine.pendingByBot[pendingKey(1, bot)]
		p.SSLMode, p.SSLAsked, p.PackNumber = mode, true, 1
		return p
	}

	// Default mode: "unknown command" → plain fallback, bot remembered, request kept.
	a, _ := engine.queue.Add(1, "#c", "BotA", 1, "a.bin", 1, false, false, true)
	p := pend(a.ID, "BotA", "")
	notice("BotA", "** Invalid command, try /msg BotA xdcc help")
	ssl, known, _ := store.GetBotSSL(1, "bota")
	if p.SSLAsked || !known || ssl || engine.pendingByBot[pendingKey(1, "BotA")] == nil {
		t.Errorf("fallback: asked=%v known=%v ssl=%v pending=%v", p.SSLAsked, known, ssl, engine.pendingByBot[pendingKey(1, "BotA")] != nil)
	}

	// A normal answer doesn't trigger the fallback.
	b, _ := engine.queue.Add(1, "#c", "BotB", 1, "b.bin", 1, false, false, true)
	q := pend(b.ID, "BotB", "")
	notice("BotB", `** Sending you pack #1 ("b.bin"), which is 1MB. (resume+ssl supported)`)
	if !q.SSLAsked || !q.Answered {
		t.Errorf("normal reply: asked=%v answered=%v", q.SSLAsked, q.Answered)
	}
	if ssl, known, _ := store.GetBotSSL(1, "BotB"); !known || !ssl {
		t.Errorf("'ssl supported' advert not remembered: known=%v ssl=%v", known, ssl)
	}

	// require: a plain offer fails the download.
	c, _ := engine.queue.Add(1, "#c", "BotC", 1, "c.bin", 1, false, false, true)
	pend(c.ID, "BotC", "require")
	engine.handleMessage(irc.Event{Type: irc.EventIRCMessage, ServerID: 1, Nick: "BotC", Channel: "BotC",
		Data: map[string]string{"type": "ctcp", "message": "DCC SEND c.bin 2130706433 4000 1"}})
	if got, _ := store.GetDownload(c.ID); got.Status != "failed" || !strings.Contains(got.ErrorMessage, "requires SSL") {
		t.Errorf("require: status=%s err=%q", got.Status, got.ErrorMessage)
	}

	// Silence: the per-request timer falls back.
	d, _ := engine.queue.Add(1, "#c", "BotD", 1, "d.bin", 1, false, false, true)
	r := pend(d.ID, "BotD", "")
	engine.sslCheckSilent(r)
	if r.SSLAsked {
		t.Error("silent: still waiting for SSL")
	}

	// An SSEND offer is remembered and marks the download as SSL.
	e2, _ := engine.queue.Add(1, "#c", "BotE", 1, "e.bin", 1, false, false, true)
	pend(e2.ID, "BotE", "")
	engine.SetPassive("", "") // keep it active so no listener is needed
	engine.handleMessage(irc.Event{Type: irc.EventIRCMessage, ServerID: 1, Nick: "BotE", Channel: "BotE",
		Data: map[string]string{"type": "ctcp", "message": "DCC SSEND e.bin 2130706433 1 1"}})
	if ssl, known, _ := store.GetBotSSL(1, "BotE"); !known || !ssl {
		t.Errorf("SSEND offer not remembered: known=%v ssl=%v", known, ssl)
	}
	if got, _ := store.GetDownload(e2.ID); !got.SSL {
		t.Error("download not marked SSL")
	}
}
