package db

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Downloads queued in the same second (MySQL keeps no fractions) must still be
// listed newest first: the queue starts them from the end of the list.
func testDownloadOrder(t *testing.T, s Store) {
	srv := &Server{Name: "s", Host: "h", Port: 6667, Nickname: "n"}
	if err := s.CreateServer(srv); err != nil {
		t.Fatal(err)
	}
	same := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, name := range []string{"e1", "e2", "e3", "e4"} {
		d := &Download{ServerID: srv.ID, Channel: "#c", BotNick: "b", PackNumber: 1, Filename: name, Status: "queued"}
		if err := s.CreateDownload(d); err != nil {
			t.Fatal(err)
		}
		d.CreatedAt = same
		if err := s.UpdateDownload(d); err != nil {
			t.Fatal(err)
		}
	}
	for _, status := range []string{"queued", ""} {
		rows, err := s.GetDownloads(status)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, d := range rows {
			got = append(got, d.Filename)
		}
		if g := strings.Join(got, " "); g != "e4 e3 e2 e1" {
			t.Errorf("GetDownloads(%q) = %s, want e4 e3 e2 e1", status, g)
		}
	}
}

func TestDownloadOrder_SQLite(t *testing.T) {
	s, err := NewSQLiteStore(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Migrate(); err != nil {
		t.Fatal(err)
	}
	testDownloadOrder(t, s)
}

func TestDownloadOrder_MySQL(t *testing.T) {
	s := newTestMySQLStore(t) // skips without XIRC_TEST_MYSQL_DSN
	defer s.Close()
	testDownloadOrder(t, s)
}
