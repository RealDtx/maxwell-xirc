package server

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/RealDtx/maxwell-irc/config"
)

type countReader struct {
	r io.Reader
	n int64
}

func (c *countReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

func TestAnonymousLoginBodyIsCapped(t *testing.T) {
	srv, store, done := newTestServerWithEngine(t)
	defer done()
	a, err := NewAuth(config.AuthConfig{TrustedRole: "admin"}, store, "")
	if err != nil {
		t.Fatal(err)
	}
	srv.SetAuth(a)
	body := &countReader{r: strings.NewReader(`{"username":"` + strings.Repeat("a", 20<<20) + `"}`)}
	r := httptest.NewRequest("POST", "/api/auth/login", body)
	r.Header.Set("Content-Type", "application/json")
	r.RemoteAddr = "192.0.2.1:1"
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, r)
	if body.n > 2<<20 {
		t.Errorf("read %d MB from an anonymous client (status %d)", body.n>>20, w.Code)
	}
	if w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("no nosniff header")
	}
}
