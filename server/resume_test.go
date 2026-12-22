package server

import (
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RealDtx/maxwell-irc/db"
)

type partFixture struct {
	t     *testing.T
	srv   *Server
	store db.Store
	dir   string
	id    int64 // of the server
}

func newPartFixture(t *testing.T) *partFixture {
	t.Helper()
	srv, store, cleanup := newTestServerWithEngine(t)
	t.Cleanup(cleanup)
	s := &db.Server{Name: "s", Host: "h", Port: 1, Nickname: "n", Enabled: true}
	if err := store.CreateServer(s); err != nil {
		t.Fatal(err)
	}
	return &partFixture{t: t, srv: srv, store: store, dir: t.TempDir(), id: s.ID}
}

// row makes a download with a partial file beside its path.
func (f *partFixture) row(name, status string) (id int64, part string) {
	f.t.Helper()
	d := &db.Download{ServerID: f.id, Channel: "#c", BotNick: "b", PackNumber: 1, Filename: name, Status: status}
	if err := f.store.CreateDownload(d); err != nil {
		f.t.Fatal(err)
	}
	d.Status, d.DestinationPath = status, filepath.Join(f.dir, name)
	if err := f.store.UpdateDownload(d); err != nil {
		f.t.Fatal(err)
	}
	part = d.DestinationPath + ".part"
	os.WriteFile(part, []byte("partial"), 0644)
	return d.ID, part
}

func (f *partFixture) post(path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	f.srv.Handler().ServeHTTP(w, req)
	return w
}

func (f *partFixture) kept(part string, want bool) {
	f.t.Helper()
	_, err := os.Stat(part)
	if want && err != nil {
		f.t.Errorf("%s removed", filepath.Base(part))
	} else if !want && !os.IsNotExist(err) {
		f.t.Errorf("%s left behind", filepath.Base(part))
	}
}

func TestDeleteRemovesOnlyDeletedParts(t *testing.T) {
	f := newPartFixture(t)
	running, runningPart := f.row("running", "downloading")
	queued, queuedPart := f.row("queued", "queued")
	failed, failedPart := f.row("failed", "failed")
	cancelled, cancelledPart := f.row("cancelled", "cancelled")
	// A completed row has no partial file; a .part beside its file is not ours.
	done, donePart := f.row("done", "completed")

	w := f.post("/api/downloads/delete", fmt.Sprintf(`{"ids":[%d,%d,%d,%d,%d]}`, running, queued, failed, cancelled, done))
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	f.kept(runningPart, true)
	f.kept(queuedPart, true)
	f.kept(failedPart, false)
	f.kept(cancelledPart, false)
	f.kept(donePart, true)
}

func TestClearRemovesOnlyDeletedParts(t *testing.T) {
	f := newPartFixture(t)
	_, runningPart := f.row("running", "downloading")
	_, failedPart := f.row("failed", "failed")

	if w := f.post("/api/downloads/clear", `{"status":"downloading"}`); w.Code != 400 {
		t.Errorf("clear running: %d %s", w.Code, w.Body)
	}
	f.kept(runningPart, true)
	if w := f.post("/api/downloads/clear", `{"status":"failed"}`); w.Code != 200 {
		t.Fatalf("clear failed: %d %s", w.Code, w.Body)
	}
	f.kept(failedPart, false)
}

func TestDeleteServerRemovesItsParts(t *testing.T) {
	f := newPartFixture(t)
	var parts []string
	for _, status := range []string{"downloading", "queued", "failed", "cancelled", "needs_action"} {
		_, part := f.row(status, status)
		parts = append(parts, part)
	}
	_, donePart := f.row("done", "completed")
	other := &db.Server{Name: "o", Host: "h", Port: 1, Nickname: "n"}
	f.store.CreateServer(other)
	mine := f.id
	f.id = other.ID
	_, otherPart := f.row("other", "failed")

	req := httptest.NewRequest("DELETE", fmt.Sprintf("/api/servers/%d", mine), nil)
	w := httptest.NewRecorder()
	f.srv.Handler().ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	for _, part := range parts {
		f.kept(part, false)
	}
	f.kept(donePart, true)
	f.kept(otherPart, true)
}
