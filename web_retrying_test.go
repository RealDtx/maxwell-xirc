package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// pageExpr returns the first group of pattern in index.html: an Alpine
// expression, to be evaluated against the app.
func pageExpr(t *testing.T, pattern string) string {
	t.Helper()
	page, err := os.ReadFile("web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(pattern).FindSubmatch(page)
	if m == nil {
		t.Fatalf("index.html has no match for %s", pattern)
	}
	return "(function() { with (app) { return String(" + string(m[1]) + "); } })()"
}

func TestWaitingServerShowsRetrying(t *testing.T) {
	run := appStore(t)
	run(`function statusEvent(d) { app._handleWsEvent({type: 'connection_status', server_id: 1, data: d}); }
		function hover() { return app.serverStatusTitle(1).split('\n')[0]; }`)
	want(t, run, `statusEvent({status: 'disconnected', retrying: true}); app.serverStatus(1)`, "retrying")
	want(t, run, `hover()`, "Retrying: waiting for the next connection attempt")
	// An event without the field ends the wait.
	want(t, run, `statusEvent({status: 'connecting'}); app.serverStatus(1)`, "connecting")
	want(t, run, `statusEvent({status: 'disconnected'}); [app.serverStatus(1), hover()].join('|')`, "disconnected|Disconnected")

	// The status list, as loaded with the page.
	run(`var api = {
			getServers: function() { return Promise.resolve([]); },
			getIRCStatus: function() { return Promise.resolve([{server_id: 1, status: 'disconnected', retrying: true},
				{server_id: 2, status: 'disconnected'}]); },
		};
		var fresh = factory(); fresh.loadServersAndRealms();`)
	want(t, run, `[fresh.serverStatus(1), fresh.serverStatus(2)].join()`, "retrying,disconnected")

	css, err := os.ReadFile("web/css/style.css")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(css), ".status-dot.retrying") {
		t.Error("the status dot has no colour while retrying")
	}
}

func TestConnectButtonsWhileRetrying(t *testing.T) {
	run := appStore(t)
	shown := pageExpr(t, `<div x-show="([^"]*)"[^>]*>\s*<button @click="api\.connectServer\(activeServer\)`)
	run(`app.activeServer = 1;
		function set(mode, role, retrying) { app.appMode = mode; app.me = {username: 'x', role: role};
			app.ircStatus = {1: {status: 'disconnected', retrying: retrying}}; }`)
	for _, c := range []struct{ set, shown string }{
		{`set('simple', 'admin', true)`, "true"},
		{`set('simple', 'admin', false)`, "false"},
		{`set('advanced', 'admin', false)`, "true"},
		{`set('advanced', 'admin', true)`, "true"},
		{`set('simple', 'user', true)`, "false"},
		{`set('advanced', 'user', true)`, "false"},
	} {
		run(c.set)
		if got := run(shown).String(); got != c.shown {
			t.Errorf("%s: buttons shown = %s, want %s", c.set, got, c.shown)
		}
	}
}

func TestConflictWithoutPathNamesNoExistingFile(t *testing.T) {
	run := conflictStore(t)
	run(`var dl = row(7, 'conflict', 'a.mkv'), moved = row(8, 'conflict', 'b.mkv');
		moved.error_message = '` + moveFailed + `';`)
	badge := pageExpr(t, `x-text="(dl\.status === 'conflict' [^"]*)"`)
	title := pageExpr(t, `@click="cancelConflict\(dl\)"\s+:title="([^"]*)"`)
	want(t, run, badge, "file exists")
	want(t, run, title, "Discard the new file; the existing one is kept")
	want(t, run, `app.cancelConflict(dl); asked`, "Cancel a.mkv and delete the downloaded file? The existing file is kept.")
	run(`dl = moved;`)
	want(t, run, badge, "not moved")
	want(t, run, title, "Discard the downloaded file")
	want(t, run, `app.cancelConflict(dl); asked`, "Cancel b.mkv and delete the downloaded file?")
}
