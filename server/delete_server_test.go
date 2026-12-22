package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/RealDtx/maxwell-irc/db"
)

func doJSON(h http.Handler, m, p, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(m, p, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestDeletedServerLeavesStatus(t *testing.T) {
	srv, store, done := newTestServerWithEngine(t)
	defer done()
	s := &db.Server{Name: "gone", Host: "h", Port: 1, Nickname: "n", Enabled: true}
	store.CreateServer(s)
	if err := srv.ircMgr.ReloadServer(s.ID); err != nil {
		t.Fatal(err)
	}
	if w := doJSON(srv.Handler(), "DELETE", fmt.Sprintf("/api/servers/%d", s.ID), ""); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if n := len(srv.ircMgr.GetStatuses()); n != 0 {
		t.Errorf("%d connection(s) still listed after delete", n)
	}
}
