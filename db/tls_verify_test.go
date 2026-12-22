package db

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

// Existing servers must keep connecting after the upgrade: their verification
// starts off, and the setting is stored from then on.
func TestTLSVerify_Column(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range migrationStatements() {
		if !strings.Contains(stmt, "tls_verify") {
			old.Exec(stmt) // errors are the usual "duplicate column" kind
		}
	}
	if _, err := old.Exec(`INSERT INTO servers (name, host, port, ssl, nickname) VALUES ('old', 'irc.example.com', 6697, 1, 'n')`); err != nil {
		t.Fatal(err)
	}
	old.Close()

	store, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Migrate(); err != nil {
		t.Fatal(err)
	}
	servers, err := store.GetServers()
	if err != nil || len(servers) != 1 {
		t.Fatalf("servers = %v, %v", servers, err)
	}
	if servers[0].TLSVerify {
		t.Error("existing server has verification on")
	}

	stored := func(id int64) bool {
		one, err := store.GetServer(id)
		if err != nil {
			t.Fatal(err)
		}
		all, err := store.GetServers()
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range all {
			if s.ID == id && s.TLSVerify != one.TLSVerify {
				t.Fatalf("GetServers says %v, GetServer %v", s.TLSVerify, one.TLSVerify)
			}
		}
		return one.TLSVerify
	}
	srv := servers[0]
	for _, want := range []bool{true, false} {
		srv.TLSVerify = want
		if err := store.UpdateServer(&srv); err != nil {
			t.Fatal(err)
		}
		if got := stored(srv.ID); got != want {
			t.Errorf("after update: %v, want %v", got, want)
		}
		created := Server{Name: "new", Host: "irc.example.com", Port: 6697, Nickname: "n", TLSVerify: want}
		if err := store.CreateServer(&created); err != nil {
			t.Fatal(err)
		}
		if got := stored(created.ID); got != want {
			t.Errorf("after create: %v, want %v", got, want)
		}
	}
}
