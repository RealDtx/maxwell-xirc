package main

import (
	"os"
	"testing"

	"github.com/dop251/goja"
)

// appStore loads web/js/app.js with just enough browser around it and returns
// a function that runs JavaScript against the Alpine store "app".
func appStore(t *testing.T) func(code string) goja.Value {
	t.Helper()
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
	run(`var boot, factory, timers = [], sockets = [], listeners = [];
		var window = { addEventListener: function(name) { listeners.push(name); } };
		var document = { addEventListener: function(_, f) { boot = f; } };
		var Alpine = { data: function(_, f) { factory = f; } };
		var localStorage = { getItem: function() { return null; } };
		var location = { protocol: 'http:', host: 'nas:8085' };
		var console = { log: function() {}, error: function() {} };
		function setTimeout(f) { timers.push(f); return timers.length; }
		function WebSocket() { this.readyState = 0; sockets.push(this); }
		WebSocket.prototype.close = function() { this.readyState = 3; };`)
	run(string(src))
	run(`boot(); var app = factory(); app.me = {username: "bob"};
		var downloads = 0, servers = 0;
		app.loadDownloads = function() { downloads++; };
		app.loadServersAndRealms = function() { servers++; };
		function open(s) { s.readyState = 1; if (s.onopen) s.onopen(); }
		function drop(s) { s.readyState = 3; s.onclose(); }`)
	return run
}

func TestNotificationEventLandsInErrors(t *testing.T) {
	run := appStore(t)
	got := run(`app._handleWsEvent({type: 'notification', server_id: 1, timestamp: '',
			data: {severity: 'warning', message: 'Extraction failed'}});
		[app.errors.length, app.unreadErrors, app.errors[0] && app.errors[0].error_type,
			app.errors[0] && app.errors[0].message, app.errors[0] && !!app.errors[0].timestamp].join('|')`).String()
	// The engine sends no timestamp, so the arrival time stands in.
	if want := "1|1|warning|Extraction failed|true"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	got = run(`for (var i = 0; i < 250; i++) app._handleWsEvent({type: 'notification',
			timestamp: '2026-12-22T10:00:00Z', data: {severity: 'action', message: 'n' + i}});
		[app.errors.length, app.unreadErrors, app.errors[0].message, app.errors[0].timestamp].join('|')`).String()
	if want := "200|251|n249|2026-12-22T10:00:00Z"; got != want {
		t.Errorf("capped list: got %q, want %q", got, want)
	}
}

func TestWebSocketReloadsAfterReconnect(t *testing.T) {
	run := appStore(t)
	if got := run(`app.wsConnect(); open(sockets[0]); [downloads, servers].join()`).String(); got != "0,0" {
		t.Errorf("first connect reloaded: %s", got)
	}
	if got := run(`drop(sockets[0]); timers.shift()(); open(sockets[1]); [downloads, servers].join()`).String(); got != "1,1" {
		t.Errorf("after reconnect: downloads,servers = %s, want 1,1", got)
	}
}

// Events are also missed when the very first attempt fails.
func TestWebSocketReloadsWhenFirstAttemptFailed(t *testing.T) {
	run := appStore(t)
	if got := run(`app.wsConnect(); drop(sockets[0]); timers.shift()(); open(sockets[1]); [downloads, servers].join()`).String(); got != "1,1" {
		t.Errorf("downloads,servers = %s, want 1,1", got)
	}
}

func TestWebSocketLateCloseOfOldSocket(t *testing.T) {
	run := appStore(t)
	got := run(`app.wsConnect(); sockets[0].readyState = 2; app.wsConnect(); sockets[0].onclose();
		[app.ws === sockets[1], timers.length].join()`).String()
	if got != "true,0" {
		t.Errorf("new socket kept, retries = %s, want true,0", got)
	}
}

func TestInitAddsBeforeUnloadListenerOnce(t *testing.T) {
	run := appStore(t)
	// init() runs again after every login.
	run(`app.loadMe = function() { return false; }; app.init(); app.init();`)
	if got := run(`listeners.filter(function(n) { return n === 'beforeunload'; }).length`).ToInteger(); got != 1 {
		t.Errorf("%d beforeunload listeners, want 1", got)
	}
}
