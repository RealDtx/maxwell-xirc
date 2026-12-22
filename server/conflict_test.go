package server

import (
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/RealDtx/maxwell-irc/config"
	"github.com/RealDtx/maxwell-irc/db"
	"github.com/RealDtx/maxwell-irc/links"
)

type conflictFixture struct {
	t          *testing.T
	srv        *Server
	cfg        *config.Config
	configPath string
	id         int64
	temp, dest string
}

// newConflictFixture is a settings server with one download waiting: temp_dir
// and downloads_dir both hold a.mkv.
func newConflictFixture(t *testing.T) *conflictFixture {
	t.Helper()
	srv, cfg, path := newSettingsTestServer(t, 3)
	f := &conflictFixture{t: t, srv: srv, cfg: cfg, configPath: path,
		temp: filepath.Join(cfg.Storage.TempDir, "a.mkv"), dest: filepath.Join(cfg.Storage.DownloadsDir, "a.mkv")}
	os.WriteFile(f.temp, []byte("fresh"), 0644)
	os.WriteFile(f.dest, []byte("precious"), 0644)
	s := &db.Server{Name: "s", Host: "h", Port: 1, Nickname: "n", Enabled: true}
	if err := srv.store.CreateServer(s); err != nil {
		t.Fatal(err)
	}
	d := &db.Download{ServerID: s.ID, Channel: "#c", BotNick: "b", PackNumber: 1, Filename: "a.mkv", Status: "queued"}
	if err := srv.store.CreateDownload(d); err != nil {
		t.Fatal(err)
	}
	d.Status, d.DestinationPath, d.ErrorMessage = "conflict", f.temp, "already exists: "+f.dest
	if err := srv.store.UpdateDownload(d); err != nil {
		t.Fatal(err)
	}
	f.id = d.ID
	return f
}

func (f *conflictFixture) resolve(action string, remember bool) *httptest.ResponseRecorder {
	return adminDo(f.t, f.srv, "POST", "/api/downloads/resolve",
		fmt.Sprintf(`{"download_id":%d,"action":%q,"remember":%v}`, f.id, action, remember))
}

// waitFor returns the row once it is no longer being processed.
func (f *conflictFixture) row() *db.Download {
	f.t.Helper()
	for start := time.Now(); ; time.Sleep(5 * time.Millisecond) {
		d, err := f.srv.store.GetDownload(f.id)
		if err != nil {
			f.t.Fatal(err)
		}
		if d.Status != "processing" || time.Since(start) > 3*time.Second {
			return d
		}
	}
}

func (f *conflictFixture) untouched() {
	f.t.Helper()
	if s := f.row().Status; s != "conflict" {
		f.t.Errorf("status %s, want conflict", s)
	}
	for path, want := range map[string]string{f.temp: "fresh", f.dest: "precious"} {
		if b, _ := os.ReadFile(path); string(b) != want {
			f.t.Errorf("%s holds %q, want %q", path, b, want)
		}
	}
}

// userRole makes the test client a plain user instead of an admin.
func (f *conflictFixture) userRole() {
	f.t.Helper()
	if err := f.srv.auth.Update(config.AuthConfig{TrustedNetworks: []string{"10.0.0.0/8"}, TrustedRole: "user"}); err != nil {
		f.t.Fatal(err)
	}
}

func TestResolveEndpoint(t *testing.T) {
	f := newConflictFixture(t)
	if w := f.resolve("overwrite", false); w.Code != 200 {
		t.Fatalf("resolve: %d %s", w.Code, w.Body)
	}
	if d := f.row(); d.Status != "completed" || d.DestinationPath != f.dest {
		t.Errorf("status %s, path %s", d.Status, d.DestinationPath)
	}
	if b, _ := os.ReadFile(f.dest); string(b) != "fresh" {
		t.Errorf("destination holds %q", b)
	}
	if w := f.resolve("overwrite", false); w.Code != 409 {
		t.Errorf("second resolve: %d %s", w.Code, w.Body)
	}
	if got := f.cfg.Downloads.OnConflict; got != "ask" {
		t.Errorf("setting changed to %q without remember", got)
	}
}

func TestResolveRejects(t *testing.T) {
	f := newConflictFixture(t)
	for body, want := range map[string]int{
		fmt.Sprintf(`{"download_id":%d,"action":"delete"}`, f.id): 400,
		fmt.Sprintf(`{"download_id":%d,"action":""}`, f.id):       400,
		`{"action":"overwrite"}`:                                  400,
		`{`:                                                       400,
		`{"download_id":999,"action":"overwrite"}`:                404,
		fmt.Sprintf(`{"download_id":%d,"action":"delete","remember":true}`, f.id): 400,
	} {
		if w := adminDo(t, f.srv, "POST", "/api/downloads/resolve", body); w.Code != want {
			t.Errorf("%s: %d %s, want %d", body, w.Code, w.Body, want)
		}
	}
	f.untouched()
}

func TestResolveAsUser(t *testing.T) {
	f := newConflictFixture(t)
	f.userRole()
	for _, c := range []struct {
		action   string
		remember bool
	}{{"overwrite", false}, {"keep_both", true}, {"overwrite", true}} {
		if w := f.resolve(c.action, c.remember); w.Code != 403 {
			t.Errorf("user %s remember=%v: %d %s", c.action, c.remember, w.Code, w.Body)
		}
	}
	f.untouched()
	if w := f.resolve("keep_both", false); w.Code != 200 {
		t.Fatalf("user keep_both: %d %s", w.Code, w.Body)
	}
	if s := f.row().Status; s != "completed" {
		t.Errorf("status %s", s)
	}
}

func TestResolveRemember(t *testing.T) {
	f := newConflictFixture(t)
	if w := f.resolve("keep_both", true); w.Code != 200 {
		t.Fatalf("resolve: %d %s", w.Code, w.Body)
	}
	f.row()
	reloaded, err := config.Load(f.configPath)
	if err != nil {
		t.Fatal(err)
	}
	if f.cfg.Downloads.OnConflict != "keep_both" || reloaded.Downloads.OnConflict != "keep_both" {
		t.Errorf("setting: live %q, saved %q", f.cfg.Downloads.OnConflict, reloaded.Downloads.OnConflict)
	}
}

func TestResolveRememberLocked(t *testing.T) {
	t.Setenv("XIRC_DOWNLOADS_ON_CONFLICT", "ask")
	f := newConflictFixture(t)
	w := f.resolve("keep_both", true)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "XIRC_DOWNLOADS_ON_CONFLICT") {
		t.Fatalf("locked setting: %d %s", w.Code, w.Body)
	}
	f.untouched()
}

func TestResolveRememberSaveFails(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores permissions")
	}
	f := newConflictFixture(t)
	dir := filepath.Dir(f.configPath)
	os.Chmod(dir, 0500)
	defer os.Chmod(dir, 0700)
	if w := f.resolve("overwrite", true); w.Code != 500 {
		t.Fatalf("unsaveable setting: %d %s", w.Code, w.Body)
	}
	f.untouched()
}

func TestCancelAndRetryWaiting(t *testing.T) {
	f := newConflictFixture(t)
	body := fmt.Sprintf(`{"download_id":%d}`, f.id)
	if w := adminDo(t, f.srv, "POST", "/api/downloads/retry", body); w.Code != 409 {
		t.Errorf("retry: %d %s", w.Code, w.Body)
	}
	adminDo(t, f.srv, "POST", "/api/downloads/delete", fmt.Sprintf(`{"ids":[%d]}`, f.id))
	adminDo(t, f.srv, "POST", "/api/downloads/clear", `{"status":"conflict"}`)
	f.untouched()
	if w := adminDo(t, f.srv, "POST", "/api/downloads/cancel", body); w.Code != 200 {
		t.Fatalf("cancel: %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(f.temp); !os.IsNotExist(err) {
		t.Errorf("waiting file kept: %v", err)
	}
	if b, _ := os.ReadFile(f.dest); string(b) != "precious" {
		t.Errorf("destination holds %q", b)
	}
}

// Deleting a server deletes its rows, which would strand the waiting file.
func TestDeleteServerWithWaitingDownload(t *testing.T) {
	f := newConflictFixture(t)
	d := f.row()
	if w := adminDo(t, f.srv, "DELETE", fmt.Sprintf("/api/servers/%d", d.ServerID), ""); w.Code != 409 {
		t.Errorf("delete server: %d %s", w.Code, w.Body)
	}
	f.untouched()
}

func TestOnConflictSetting(t *testing.T) {
	srv, cfg, _ := newSettingsTestServer(t, 3)
	if w := adminDo(t, srv, "GET", "/api/settings", ""); !strings.Contains(w.Body.String(), `"on_conflict":"ask"`) {
		t.Errorf("default: %s", w.Body)
	}
	if w := adminDo(t, srv, "PUT", "/api/settings", `{"downloads":{"on_conflict":"overwrite"}}`); w.Code != 200 || cfg.Downloads.OnConflict != "overwrite" {
		t.Errorf("save: %d %s", w.Code, w.Body)
	}
	if w := adminDo(t, srv, "PUT", "/api/settings", `{"downloads":{"on_conflict":"delete"}}`); w.Code != 400 {
		t.Errorf("invalid value: %d %s", w.Code, w.Body)
	}
}

func TestLinkOfWaitingDownloadIsNotQueuedAgain(t *testing.T) {
	d := []db.Download{{ServerID: 1, BotNick: "Bot", PackNumber: 1, Filename: "a.mkv", Status: "conflict"}}
	if got := duplicateStatus(d, 1, links.Link{Bot: "bot", Pack: 1}); got != "already queued" {
		t.Errorf("status %q", got)
	}
}
