package server

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/RealDtx/maxwell-irc/db"
	"github.com/RealDtx/maxwell-irc/queue"
)

func TestRetryRunningDownload(t *testing.T) {
	srv, store, done := newTestServerWithEngine(t)
	defer done()
	s := &db.Server{Name: "s", Host: "h", Port: 1, Nickname: "n", Enabled: true}
	store.CreateServer(s)
	for _, st := range []string{"downloading", "completed"} {
		d := &db.Download{ServerID: s.ID, Channel: "#c", BotNick: "b", PackNumber: 1, Status: st}
		store.CreateDownload(d)
		r := httptest.NewRequest("POST", "/api/downloads/retry", strings.NewReader(fmt.Sprintf(`{"download_id":%d}`, d.ID)))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		srv.Handler().ServeHTTP(w, r)
		if w.Code == 200 {
			t.Errorf("retry of %s download accepted", st)
		}
	}
}

func TestLostCancel(t *testing.T) {
	_, store, done := newTestServerWithEngine(t)
	defer done()
	s := &db.Server{Name: "s", Host: "h", Port: 1, Nickname: "n", Enabled: true}
	store.CreateServer(s)
	q := queue.New(store)
	for i := 0; i < 50; i++ {
		d := &db.Download{ServerID: s.ID, Channel: "#c", BotNick: "b", PackNumber: 1, Status: "downloading"}
		store.CreateDownload(d)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			for k := int64(0); k < 5; k++ {
				q.UpdateProgress(d.ID, k, 0, 0)
			}
			q.MarkFailed(d.ID, "x")
		}()
		go func() { defer wg.Done(); q.Cancel(d.ID) }()
		wg.Wait()
		if g, _ := store.GetDownload(d.ID); g.Status != "cancelled" {
			t.Fatalf("round %d: status %s after cancel", i, g.Status)
		}
	}
}
