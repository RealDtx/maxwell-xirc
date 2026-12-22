package server

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestDeleteMissingRealm(t *testing.T) {
	srv, _, done := newTestServerWithEngine(t)
	defer done()
	if w := doJSON(srv.Handler(), "DELETE", "/api/realms/999", ""); w.Code != 404 {
		t.Errorf("status %d, want 404", w.Code)
	}
}

func TestInvalidPatternRegex(t *testing.T) {
	srv, _, done := newTestServerWithEngine(t)
	defer done()
	if w := doJSON(srv.Handler(), "POST", "/api/search/patterns", `{"name":"x","regex":"(["}`); w.Code == 200 {
		t.Error("invalid regex stored")
	}
}

func TestEditPatternBadRegex(t *testing.T) {
	srv, _, done := newTestServerWithEngine(t)
	defer done()
	w := doJSON(srv.Handler(), "POST", "/api/search/patterns", `{"name":"x","regex":"ok"}`)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	var p struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	url := fmt.Sprintf("/api/search/patterns/%d", p.ID)
	if w := doJSON(srv.Handler(), "PUT", url, `{"name":"x","regex":"(["}`); w.Code == 200 {
		t.Error("bad regex accepted on edit")
	}
	// The UI sends the whole pattern on a toggle, so a valid regex must still pass.
	if w := doJSON(srv.Handler(), "PUT", url, `{"name":"x","regex":"ok","enabled":false}`); w.Code != 200 {
		t.Errorf("toggle with valid regex: status %d", w.Code)
	}
}
