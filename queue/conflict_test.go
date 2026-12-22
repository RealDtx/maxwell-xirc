package queue

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/RealDtx/maxwell-irc/config"
	"github.com/RealDtx/maxwell-irc/db"
	"github.com/RealDtx/maxwell-irc/dcc"
	"github.com/RealDtx/maxwell-irc/irc"
)

func (r *raceRig) dirs() (temp, dl string) { return r.e.storage.TempDir, r.e.storage.DownloadsDir }

func write(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

// wantFile checks a file's content; "" means it must not exist.
func wantFile(t *testing.T, path, content string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if content == "" {
		if !os.IsNotExist(err) {
			t.Errorf("%s exists (%q, err %v), want none", path, b, err)
		}
	} else if string(b) != content {
		t.Errorf("%s holds %q (err %v), want %q", path, b, err, content)
	}
}

func (r *raceRig) row(id int64) *db.Download {
	r.t.Helper()
	d, err := r.store.GetDownload(id)
	if err != nil {
		r.t.Fatal(err)
	}
	return d
}

// finish runs a transfer of "fresh" for name, stored in temp_dir as tempName.
func (r *raceRig) finish(name, tempName string, statsOnly bool) (id int64, temp string) {
	r.t.Helper()
	dl, err := r.e.queue.Add(r.server, "#c", "Bot", 1, name, 5, statsOnly, false, false)
	if err != nil {
		r.t.Fatal(err)
	}
	tempDir, _ := r.dirs()
	temp = filepath.Join(tempDir, tempName)
	port := botPort(r.t, func(c net.Conn) { c.Write([]byte("fresh")) })
	r.e.runTransfer(dl.ID, &dcc.DCCOffer{Filename: name, IP: "127.0.0.1", Port: port, Size: 5}, temp, nil)
	return dl.ID, temp
}

// waiting puts a download straight into "conflict": temp_dir and downloads_dir
// both hold name.
func (r *raceRig) waiting(name string) (id int64, temp, dest string) {
	r.t.Helper()
	dl := r.add(1, name)
	tempDir, dlDir := r.dirs()
	temp = write(r.t, filepath.Join(tempDir, name), "fresh")
	dest = write(r.t, filepath.Join(dlDir, name), "precious")
	r.e.queue.Update(dl.ID, func(d *db.Download) bool {
		d.Status, d.DestinationPath, d.ErrorMessage = "conflict", temp, "already exists: "+dest
		return true
	})
	return dl.ID, temp, dest
}

func (r *raceRig) statuses() (out []map[string]interface{}) {
	for {
		select {
		case ev := <-r.events:
			if data, ok := ev.Data.(map[string]interface{}); ok && ev.Type == irc.EventDownloadStatus {
				out = append(out, data)
			}
		default:
			return out
		}
	}
}

func (r *raceRig) resolve(id int64, action string) {
	r.t.Helper()
	if err := r.e.ResolveConflict(id, action); err != nil {
		r.t.Fatalf("resolve %s: %v", action, err)
	}
	r.e.wg.Wait()
}

func TestConflictAsk(t *testing.T) {
	r := newRaceRig(t)
	r.e.SetConflictPolicy("ask")
	_, dlDir := r.dirs()
	dest := write(t, filepath.Join(dlDir, "a.mkv"), "precious")
	id, temp := r.finish("a.mkv", "a.mkv", false)

	d := r.row(id)
	if d.Status != "conflict" || d.DestinationPath != temp || d.ErrorMessage != "already exists: "+dest {
		t.Fatalf("got status %s, path %q, message %q", d.Status, d.DestinationPath, d.ErrorMessage)
	}
	wantFile(t, dest, "precious")
	wantFile(t, temp, "fresh")
	ev := r.statuses()
	last := ev[len(ev)-1]
	if last["status"] != "conflict" || last["download_id"] != id || last["error"] != "already exists: "+dest {
		t.Errorf("last status event %v", last)
	}
	if h, _ := r.store.GetDownloadHistory(0, 10); len(h) != 0 {
		t.Errorf("stat recorded before the decision: %+v", h)
	}
}

func TestConflictResolve(t *testing.T) {
	for _, c := range []struct{ action, atDest, atCopy string }{
		{"overwrite", "fresh", ""},
		{"keep_both", "precious", "fresh"},
	} {
		t.Run(c.action, func(t *testing.T) {
			r := newRaceRig(t)
			r.e.SetConflictPolicy("ask")
			_, dlDir := r.dirs()
			dest := write(t, filepath.Join(dlDir, "a.mkv"), "precious")
			// The temp name differs from the offered one; only the offered one counts.
			id, temp := r.finish("a.mkv", "a.1.mkv", false)
			r.resolve(id, c.action)

			copyPath := filepath.Join(dlDir, "a (1).mkv")
			wantFile(t, dest, c.atDest)
			wantFile(t, copyPath, c.atCopy)
			wantFile(t, temp, "")
			wantFile(t, filepath.Join(dlDir, "a.1.mkv"), "")
			final := dest
			if c.atCopy != "" {
				final = copyPath
			}
			if d := r.row(id); d.Status != "completed" || d.DestinationPath != final || d.ErrorMessage != "" {
				t.Errorf("got status %s, path %q, message %q", d.Status, d.DestinationPath, d.ErrorMessage)
			}
			if h, _ := r.store.GetDownloadHistory(0, 10); len(h) != 1 || h[0].Status != "completed" {
				t.Errorf("stats %+v", h)
			}
			if err := r.e.ResolveConflict(id, c.action); !errors.Is(err, ErrStatus) {
				t.Errorf("second resolve = %v, want ErrStatus", err)
			}
		})
	}
}

func TestConflictSettingNeverAsks(t *testing.T) {
	for policy, atDest := range map[string]string{"overwrite": "fresh", "keep_both": "precious"} {
		t.Run(policy, func(t *testing.T) {
			r := newRaceRig(t)
			r.e.SetConflictPolicy(policy)
			_, dlDir := r.dirs()
			dest := write(t, filepath.Join(dlDir, "a.mkv"), "precious")
			id, _ := r.finish("a.mkv", "a.mkv", false)
			if s := r.status(id); s != "completed" {
				t.Errorf("status %s, want completed", s)
			}
			wantFile(t, dest, atDest)
			if policy == "keep_both" {
				wantFile(t, filepath.Join(dlDir, "a (1).mkv"), "fresh")
			}
		})
	}
}

func TestNoConflictNoQuestion(t *testing.T) {
	r := newRaceRig(t)
	r.e.SetConflictPolicy("ask")
	_, dlDir := r.dirs()
	id, _ := r.finish("a.mkv", "a.1.mkv", false)
	if s := r.status(id); s != "completed" {
		t.Errorf("status %s, want completed", s)
	}
	wantFile(t, filepath.Join(dlDir, "a.mkv"), "fresh") // under the offered name
}

func TestStatsOnlyNeverAsks(t *testing.T) {
	r := newRaceRig(t)
	r.e.SetConflictPolicy("ask")
	_, dlDir := r.dirs()
	dest := write(t, filepath.Join(dlDir, "a.mkv"), "precious")
	id, temp := r.finish("a.mkv", "a.mkv", true)
	if s := r.status(id); s != "completed" {
		t.Errorf("status %s, want completed", s)
	}
	wantFile(t, temp, "")
	wantFile(t, dest, "precious")
}

func TestCancelConflict(t *testing.T) {
	r := newRaceRig(t)
	id, temp, dest := r.waiting("a.mkv")
	// runTransfer may not have unregistered yet; the bot must not be bothered,
	// it may already be sending us the next pack.
	r.e.activeTransfers[id] = dcc.NewTransfer(&dcc.DCCOffer{}, temp, nil)
	if err := r.e.Cancel(id); err != nil {
		t.Fatal(err)
	}
	wantFile(t, temp, "")
	wantFile(t, dest, "precious")
	if d := r.row(id); d.Status != "cancelled" || d.DestinationPath != "" {
		t.Errorf("got status %s, path %q", d.Status, d.DestinationPath)
	}
	if got := r.sent(); len(got) != 0 {
		t.Errorf("sent %q to the bot", got)
	}
	if err := r.e.ResolveConflict(id, "overwrite"); !errors.Is(err, ErrStatus) {
		t.Errorf("resolve after cancel = %v, want ErrStatus", err)
	}
	wantFile(t, dest, "precious")
}

func TestConflictRowsAreNotRetried(t *testing.T) {
	r := newRaceRig(t)
	id, temp, _ := r.waiting("a.mkv")
	if err := r.e.queue.Retry(id); !errors.Is(err, ErrStatus) {
		t.Errorf("retry = %v, want ErrStatus", err)
	}
	for name, n := range map[string]func() (int64, error){
		"delete": func() (int64, error) { return r.store.DeleteDownloads([]int64{id}) },
		"clear":  func() (int64, error) { return r.store.DeleteDownloadsByStatus("conflict") },
	} {
		if got, _ := n(); got != 0 {
			t.Errorf("%s removed a waiting row", name)
		}
	}
	wantFile(t, temp, "fresh")
}

func TestUnknownResolveAction(t *testing.T) {
	r := newRaceRig(t)
	id, temp, dest := r.waiting("a.mkv")
	if err := r.e.ResolveConflict(id, "delete"); err == nil {
		t.Error("unknown action accepted")
	}
	if s := r.status(id); s != "conflict" {
		t.Errorf("status %s, want conflict", s)
	}
	wantFile(t, temp, "fresh")
	wantFile(t, dest, "precious")
}

func TestCancelAndResolveRace(t *testing.T) {
	r := newRaceRig(t)
	for i := 0; i < 30; i++ {
		id, temp, dest := r.waiting("a.mkv")
		start := make(chan struct{})
		cancelled, resolved := make(chan error, 1), make(chan error, 1)
		go func() { <-start; cancelled <- r.e.Cancel(id) }()
		go func() { <-start; resolved <- r.e.ResolveConflict(id, "overwrite") }()
		close(start)
		cErr, rErr := <-cancelled, <-resolved
		r.e.wg.Wait()

		if (cErr == nil) == (rErr == nil) {
			t.Fatalf("round %d: cancel %v, resolve %v: exactly one must win", i, cErr, rErr)
		}
		wantStatus, atDest := "cancelled", "precious"
		if rErr == nil {
			wantStatus, atDest = "completed", "fresh"
		}
		if s := r.status(id); s != wantStatus {
			t.Fatalf("round %d: status %s, want %s", i, s, wantStatus)
		}
		wantFile(t, dest, atDest)
		wantFile(t, temp, "")
		if t.Failed() {
			t.FailNow()
		}
	}
}

// A resolve that can't place the file leaves it waiting, not "completed".
func TestResolveThatCannotMoveKeepsWaiting(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores permissions")
	}
	r := newRaceRig(t)
	id, temp, dest := r.waiting("a.mkv")
	_, dlDir := r.dirs()
	os.Chmod(dlDir, 0500)
	defer os.Chmod(dlDir, 0700)
	r.resolve(id, "overwrite")
	if d := r.row(id); d.Status != "conflict" || d.DestinationPath != temp {
		t.Errorf("got status %s, path %q", d.Status, d.DestinationPath)
	}
	wantFile(t, temp, "fresh")
	wantFile(t, dest, "precious")
}

func TestResolveMissingFileFails(t *testing.T) {
	r := newRaceRig(t)
	id, temp, dest := r.waiting("a.mkv")
	os.Remove(temp)
	r.resolve(id, "overwrite")
	if s := r.status(id); s != "failed" {
		t.Errorf("status %s, want failed", s)
	}
	wantFile(t, dest, "precious")
}

// restart builds a second engine on the same database and starts it.
func (r *raceRig) restart(policy string) {
	temp, dl := r.dirs()
	bus := irc.NewEventBus()
	r.e = NewEngine(r.store, bus, irc.NewManager(r.store, bus), &config.StorageConfig{DownloadsDir: dl, TempDir: temp, MinFreeSpace: "1MB"}, 2)
	r.e.SetConflictPolicy(policy)
	r.e.Start()
	r.e.Stop() // waits for whatever Start had to finish
}

func (r *raceRig) processing(id int64) {
	r.e.queue.Update(id, func(d *db.Download) bool { d.Status, d.ErrorMessage = "processing", ""; return true })
}

func TestRestartKeepsWaiting(t *testing.T) {
	r := newRaceRig(t)
	id, temp, dest := r.waiting("a.mkv")
	r.restart("overwrite")
	if s := r.status(id); s != "conflict" {
		t.Errorf("status %s, want conflict", s)
	}
	wantFile(t, temp, "fresh")
	wantFile(t, dest, "precious")
}

// A crash while a file was being placed: it is still in temp_dir. It must not
// count as completed, and nothing may be overwritten without asking again.
func TestRestartDuringPlacement(t *testing.T) {
	r := newRaceRig(t)
	id, temp, dest := r.waiting("a.mkv")
	r.processing(id)
	r.restart("overwrite")
	if d := r.row(id); d.Status != "conflict" || d.DestinationPath != temp || d.ErrorMessage != "already exists: "+dest {
		t.Errorf("got status %s, path %q, message %q", d.Status, d.DestinationPath, d.ErrorMessage)
	}
	wantFile(t, temp, "fresh")
	wantFile(t, dest, "precious")

	os.Remove(dest) // no conflict any more: the next start finishes the move
	r.processing(id)
	r.restart("ask")
	if d := r.row(id); d.Status != "completed" || d.DestinationPath != dest {
		t.Errorf("got status %s, path %q", d.Status, d.DestinationPath)
	}
	wantFile(t, dest, "fresh")
	wantFile(t, temp, "")
}

func TestStopWaitsForPlacement(t *testing.T) {
	r := newRaceRig(t)
	r.e.Start()
	id, temp, dest := r.waiting("a.mkv")
	other, otherTemp, _ := r.waiting("b.mkv")
	entered, release := make(chan struct{}), make(chan struct{})
	r.store.onUpdate = func(d *db.Download) error {
		if d.Status == "completed" {
			close(entered)
			<-release
		}
		return nil
	}
	if err := r.e.ResolveConflict(id, "overwrite"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("placement never finished moving")
	}
	stopped := r.stop()
	select {
	case <-stopped:
		t.Error("Stop returned while a file was being placed")
	case <-time.After(200 * time.Millisecond):
	}
	// Stop has begun: nothing new may start.
	if err := r.e.ResolveConflict(other, "overwrite"); err == nil {
		t.Error("resolve accepted while stopping")
	}
	if s := r.status(other); s != "conflict" {
		t.Errorf("status %s, want conflict", s)
	}
	wantFile(t, otherTemp, "fresh")
	close(release)
	<-stopped
	wantFile(t, dest, "fresh")
	wantFile(t, temp, "")
}

// Placements run side by side and all use the offered name: none may replace
// the file another one has just put there.
func TestConcurrentPlacementsKeepEveryFile(t *testing.T) {
	r := newRaceRig(t)
	tempDir, dlDir := r.dirs()
	for round := 0; round < 20; round++ {
		name := fmt.Sprintf("r%d.mkv", round)
		var ids []int64
		for i := 0; i < 8; i++ {
			dl := r.add(1, name)
			temp := write(t, filepath.Join(tempDir, fmt.Sprintf("r%d.%d.mkv", round, i)), fmt.Sprintf("file %d", i))
			r.e.queue.Update(dl.ID, func(d *db.Download) bool { d.Status, d.DestinationPath = "conflict", temp; return true })
			ids = append(ids, dl.ID)
		}
		var wg sync.WaitGroup
		for _, id := range ids {
			wg.Add(1)
			go func() { defer wg.Done(); r.e.ResolveConflict(id, "keep_both") }()
		}
		wg.Wait()
		r.e.wg.Wait()

		got := map[string]bool{}
		entries, _ := filepath.Glob(filepath.Join(dlDir, fmt.Sprintf("r%d*.mkv", round)))
		for _, p := range entries {
			b, _ := os.ReadFile(p)
			got[string(b)] = true
		}
		if len(got) != 8 {
			t.Fatalf("round %d: %d of 8 files survived (%d entries)", round, len(got), len(entries))
		}
	}
}

// "Overwrite" is consent for the file that was shown, not for whatever is at
// the destination worked out later.
func TestOverwriteOnlyWhatWasShown(t *testing.T) {
	r := newRaceRig(t)
	id, temp, dest := r.waiting("a.mkv")
	other := write(t, filepath.Join(t.TempDir(), "a.mkv"), "unseen")
	r.e.queue.Update(id, func(d *db.Download) bool { d.TargetDir = filepath.Dir(other); return true })

	r.resolve(id, "overwrite")

	if d := r.row(id); d.Status != "conflict" || d.ErrorMessage != "already exists: "+other {
		t.Fatalf("got status %s, message %q, want a new question about %s", d.Status, d.ErrorMessage, other)
	}
	wantFile(t, other, "unseen")
	wantFile(t, temp, "fresh")
	r.resolve(id, "overwrite") // now it has been shown
	wantFile(t, other, "fresh")
	wantFile(t, dest, "precious")
}

// Across filesystems a placement copies for a long time between finding a name
// free and taking it; another placement must not slip in between.
func TestSlowPlacementsDoNotReplaceEachOther(t *testing.T) {
	for _, policy := range []string{"keep_both", "ask"} {
		t.Run(policy, func(t *testing.T) {
			r := newRaceRig(t)
			_, dlDir := r.dirs()
			shm, err := os.MkdirTemp("/dev/shm", "xirc-test-*")
			if err != nil {
				t.Skip("no /dev/shm")
			}
			t.Cleanup(func() { os.RemoveAll(shm) })
			var a, b syscall.Stat_t
			syscall.Stat(shm, &a)
			syscall.Stat(dlDir, &b)
			if a.Dev == b.Dev {
				t.Skip("/dev/shm is on the same filesystem")
			}

			var wg sync.WaitGroup
			start := make(chan struct{})
			for i := 0; i < 4; i++ {
				dl := r.add(1, "a.mkv")
				temp := filepath.Join(shm, fmt.Sprintf("a.%d.mkv", i))
				write(t, temp, strings.Repeat(fmt.Sprint(i), 4<<20))
				r.processing(dl.ID)
				wg.Add(1)
				go func() { defer wg.Done(); <-start; r.e.placeFile(dl.ID, temp, policy, false, "") }()
			}
			close(start)
			wg.Wait()

			// Every one of the four contents must still be on disk somewhere.
			got := map[byte]bool{}
			for _, dir := range []string{dlDir, shm} {
				entries, _ := filepath.Glob(filepath.Join(dir, "a*.mkv"))
				for _, p := range entries {
					if c, err := os.ReadFile(p); err == nil && len(c) > 0 {
						got[c[0]] = true
					}
				}
			}
			if len(got) != 4 {
				t.Errorf("%d of 4 files survived", len(got))
			}
			if policy == "ask" {
				if waiting, _ := r.store.GetDownloads("conflict"); len(waiting) != 3 {
					t.Errorf("%d rows waiting, want 3 (only one found the name free)", len(waiting))
				}
			}
		})
	}
}
