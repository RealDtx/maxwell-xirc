package main

import (
	"os"
	"testing"

	"github.com/dop251/goja"
)

// The socket is closed when access ends; retrying behind the login screen
// would only collect 401s (init() connects again after the next login).
func TestWebSocketRetryStopsWhenLoggedOut(t *testing.T) {
	src, err := os.ReadFile("web/js/app.js")
	if err != nil {
		t.Fatal(err)
	}
	vm := goja.New()
	run := func(code string) goja.Value {
		t.Helper()
		v, err := vm.RunString(code)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	// Just enough browser to build the Alpine store.
	run(`var boot, factory, timers = [], connects = 0;
		var window = {}, document = { addEventListener: function(_, f) { boot = f; } };
		var Alpine = { data: function(_, f) { factory = f; } };
		var localStorage = { getItem: function() { return null; } };
		function setTimeout(f) { timers.push(f); return timers.length; }`)
	run(string(src))
	run(`boot(); var app = factory(); app.wsConnect = function() { connects++; };`)

	if got := run(`app.me = null; app._scheduleWsRetry(); timers.length`).ToInteger(); got != 0 {
		t.Errorf("logged out: %d retries scheduled, want 0", got)
	}
	run(`timers = []; app.wsRetryTimer = null; app.me = {username: "bob"}; app._scheduleWsRetry();`)
	if got := run(`timers.length`).ToInteger(); got != 1 {
		t.Fatalf("logged in: %d retries scheduled, want 1", got)
	}
	if got := run(`timers[0](); connects`).ToInteger(); got != 1 {
		t.Errorf("logged in: %d reconnects, want 1", got)
	}
	// Logged out while the retry was waiting.
	if got := run(`connects = 0; app._scheduleWsRetry(); app.me = null; timers[1](); connects`).ToInteger(); got != 0 {
		t.Errorf("logged out before the timer fired: %d reconnects, want 0", got)
	}
}
