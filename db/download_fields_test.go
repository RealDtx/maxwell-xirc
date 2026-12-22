package db

import "testing"

func TestStatsOnlyPersisted(t *testing.T) {
	s, done := newTestSQLiteStore(t)
	defer done()
	srv := &Server{Name: "s", Host: "h", Port: 1}
	if err := s.CreateServer(srv); err != nil {
		t.Fatal(err)
	}
	d := &Download{ServerID: srv.ID, Channel: "#c", BotNick: "b", PackNumber: 1, Status: "queued", StatsOnly: true}
	if err := s.CreateDownload(d); err != nil {
		t.Fatal(err)
	}
	g, err := s.GetDownload(d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !g.StatsOnly {
		t.Error("stats_only lost on insert")
	}
}

func TestNeedsActionDeletable(t *testing.T) {
	s, done := newTestSQLiteStore(t)
	defer done()
	srv := &Server{Name: "s", Host: "h", Port: 1}
	s.CreateServer(srv)
	d := &Download{ServerID: srv.ID, Channel: "#c", BotNick: "b", PackNumber: 1, Status: "needs_action"}
	s.CreateDownload(d)
	n, err := s.DeleteDownloads([]int64{d.ID})
	if n != 1 {
		t.Errorf("deleted=%d err=%v", n, err)
	}
}
