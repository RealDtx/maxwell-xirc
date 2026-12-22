package main

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/dop251/goja"
)

// conflictStore is appStore with two files waiting (ids 7 and 8, newest first),
// an admin, a fake DOM and a fake API that records its calls in "calls".
func conflictStore(t *testing.T) func(code string) goja.Value {
	t.Helper()
	run := appStore(t)
	run(`var calls = [], focused = '', dialogs = [], locked = [], answer = {status: 200, ok: true, data: {}};
		var confirmed = true, asked = '';
		function confirm(q) { asked = q; return confirmed; }
		document.activeElement = null;
		document.querySelectorAll = function() { return dialogs; };
		document.getElementById = function(id) { return { focus: function() { focused = id; } }; };
		function row(id, status, name) { return { id: id, status: status, filename: name,
			error_message: status === 'conflict' ? 'already exists: /srv/media/' + name : '' }; }
		var rows = [row(8, 'conflict', 'b.mkv'), row(7, 'conflict', 'a.mkv')];
		var api = {
			resolveDownload: function(id, action, remember) { calls.push([id, action, remember].join(':')); return Promise.resolve(answer); },
			getSettings: function() { return Promise.resolve({locked: locked}); },
			cancelDownload: function(id) { calls.push('cancel:' + id); return Promise.resolve({}); },
		};
		app.me = {username: 'root', role: 'admin'};
		app.$nextTick = function(f) { f(); };
		app.loadDownloads = function() { downloads++; app.downloads = rows; return Promise.resolve(); };
		app.downloads = rows;
		function conflictEvent(id) { app._handleWsEvent({type: 'download_status',
			data: {download_id: id, status: 'conflict', error: 'already exists: /srv/media/a.mkv'}}); }
		function shown() { var d = app.conflictDialog; return d ? d.id : 'none'; }`)
	return run
}

func want(t *testing.T, run func(string) goja.Value, code, expected string) {
	t.Helper()
	if got := run(code).String(); got != expected {
		t.Errorf("%s\n\tgot  %q\n\twant %q", code, got, expected)
	}
}

func TestConflictRowInStatusLists(t *testing.T) {
	run := conflictStore(t)
	run(`app.downloads = [row(1, 'conflict', 'a.mkv'), row(2, 'needs_action', 'b'), row(3, 'failed', 'c'), row(4, 'completed', 'd')];`)
	// Listed with the rows that need attention, but never clearable.
	want(t, run, `app.downloadFilter = 'failed'; app.filteredDownloads().map(d => d.id).join()`, "1,2,3")
	want(t, run, `app.downloadFilter = 'downloading'; app.filteredDownloads().length`, "0")
	want(t, run, `app.dlIsClearable(app.downloads[0])`, "false")
	want(t, run, `app.dlCountByStatus('failed')`, "2")
	want(t, run, `app.downloadFilter = 'all'; app.toggleDlSelectAll(); Object.keys(app._dlSelected).join()`, "2,3,4")
	want(t, run, `app.downloadProgress(app.downloads[0])`, "100")
	want(t, run, `app.dlSpeedInfo(app.downloads[0])`, "already exists: /srv/media/a.mkv")
}

func TestConflictRowOpensExistingFileInFiles(t *testing.T) {
	run := conflictStore(t)
	run(`var went = '';
		app.setView = function() {};
		app._fmLoadWithWalkUp = function(dir) { went = dir; app.fileManagerDir = dir; return Promise.resolve(true); };
		app._fmHighlightEntry = function(name) { went += ' > ' + name; };
		app.openDownloadInFiles(app.downloads[1]);`)
	want(t, run, `went`, "/srv/media > a.mkv")
}

func TestConflictEventOpensDialog(t *testing.T) {
	run := conflictStore(t)
	run(`conflictEvent(7);`)
	want(t, run, `downloads`, "1")
	want(t, run, `var d = app.conflictDialog; [d.id, d.name, d.path, d.remember, d.error].join('|')`, "7|a.mkv|/srv/media/a.mkv|false|")
	want(t, run, `focused`, "conflict-keep-both")
	// A second file does not replace the question on screen.
	run(`conflictEvent(8);`)
	want(t, run, `shown()`, "7")
}

func TestConflictDialogDoesNotInterrupt(t *testing.T) {
	for name, setup := range map[string]string{
		"another dialog": `dialogs = [{id: '', getClientRects: function() { return [{}]; }}];`,
		"file viewer":    `app.fmViewer = {name: 'x.txt'};`,
		"text input":     `document.activeElement = {tagName: 'INPUT', type: 'text'};`,
		"textarea":       `document.activeElement = {tagName: 'TEXTAREA'};`,
		"editable":       `document.activeElement = {tagName: 'DIV', isContentEditable: true};`,
	} {
		t.Run(name, func(t *testing.T) {
			run := conflictStore(t)
			run(setup + ` conflictEvent(7);`)
			want(t, run, `shown()`, "none")
			// The user can still ask.
			want(t, run, `app.decideConflict(app.downloads[1]); shown()`, "7")
		})
	}
	run := conflictStore(t)
	run(`dialogs = [{id: '', getClientRects: function() { return []; }}];
		document.activeElement = {tagName: 'INPUT', type: 'checkbox'}; conflictEvent(7);`)
	want(t, run, `shown()`, "7") // hidden dialogs and a focused checkbox are not in the way
}

func TestConflictRowsAfterPageLoadStayClosed(t *testing.T) {
	run := conflictStore(t)
	run(`app.loadDownloads();`)
	want(t, run, `shown()`, "none")
}

func TestConflictDecisionOffersNextRow(t *testing.T) {
	run := conflictStore(t)
	run(`app.decideConflict(app.downloads[1]);`)
	run(`app.conflictDialog.remember = true; app.systemForm = {downloads: {on_conflict: 'ask'}};
		rows = [row(8, 'conflict', 'b.mkv'), row(7, 'processing', 'a.mkv')]; focused = '';
		app.resolveConflict('overwrite'); app.resolveConflict('overwrite');`)
	want(t, run, `calls.join()`, "7:overwrite:true") // the second click while busy is ignored
	want(t, run, `[shown(), app.conflictDialog.remember, focused, downloads].join('|')`, "8|false|conflict-keep-both|1")
	// An open settings form must not save the old value back.
	want(t, run, `app.systemForm.downloads.on_conflict`, "overwrite")
	run(`rows = []; app.resolveConflict('keep_both');`)
	want(t, run, `shown()`, "none")
	want(t, run, `calls.join()`, "7:overwrite:true,8:keep_both:false")
}

func TestConflictClosedDialogStaysClosedUntilDecide(t *testing.T) {
	run := conflictStore(t)
	run(`conflictEvent(7);`)
	want(t, run, `shown()`, "7")
	run(`app.closeConflict(); conflictEvent(8);`)
	want(t, run, `shown()`, "none")
	want(t, run, `app.decideConflict(app.downloads[0]); shown()`, "8")
	run(`rows = [row(7, 'conflict', 'a.mkv')]; app.resolveConflict('keep_both');`)
	want(t, run, `shown()`, "7")
}

func TestConflictRememberOnlyForAdminsAndUnlocked(t *testing.T) {
	run := conflictStore(t)
	run(`app.decideConflict(app.downloads[1]);`)
	want(t, run, `app.conflictDialog.canRemember`, "true")

	run = conflictStore(t)
	run(`locked = ['downloads.on_conflict']; app.decideConflict(app.downloads[1]);`)
	run(`app.conflictDialog.remember = true; app.resolveConflict('keep_both');`)
	want(t, run, `calls.join()`, "7:keep_both:false")

	run = conflictStore(t)
	run(`app.me.role = 'user'; api.getSettings = function() { calls.push('settings'); return Promise.resolve({}); };
		app.decideConflict(app.downloads[1]);`)
	run(`app.conflictDialog.remember = true; app.resolveConflict('overwrite');`)
	want(t, run, `calls.join()`, "") // users can't overwrite
	run(`app.resolveConflict('keep_both');`)
	want(t, run, `calls.join()`, "7:keep_both:false")
}

func TestConflictResolveErrors(t *testing.T) {
	run := conflictStore(t)
	run(`app.decideConflict(app.downloads[1]); answer = {status: 400, ok: false, data: {error: 'set by environment'}};`)
	run(`app.resolveConflict('keep_both');`)
	want(t, run, `[shown(), app.conflictDialog.error, app.conflictDialog.busy].join('|')`, "7|set by environment|false")

	run(`answer = {status: 409, ok: false, data: {error: 'not waiting'}}; app.resolveConflict('keep_both');`)
	want(t, run, `[shown(), downloads].join('|')`, "none|1")
	// Not closed by the user, so the next question may still open.
	run(`conflictEvent(8);`)
	want(t, run, `shown()`, "8")
}

func TestConflictCancelAsksFirst(t *testing.T) {
	run := conflictStore(t)
	run(`confirmed = false; app.cancelConflict(app.downloads[1]);`)
	want(t, run, `calls.join()`, "")
	want(t, run, `asked.indexOf('a.mkv') >= 0 && asked.indexOf('delete') >= 0`, "true")
	run(`confirmed = true; app.cancelConflict(app.downloads[1]);`)
	want(t, run, `calls.join()`, "cancel:7")
}

func TestResolveDownloadRequest(t *testing.T) {
	src, err := os.ReadFile("web/js/api.js")
	if err != nil {
		t.Fatal(err)
	}
	vm := goja.New()
	if _, err := vm.RunString(`var sent, got, window = {};
		function fetch(url, o) { sent = [o.method, url, o.headers['Content-Type'], o.body].join(' ');
			return Promise.resolve({status: 409, ok: false, json: function() { return Promise.resolve({error: 'gone'}); }}); }` +
		string(src) + `
		api.resolveDownload(7, 'overwrite', true).then(function(r) { got = [r.status, r.ok, r.data.error].join(); });`); err != nil {
		t.Fatal(err)
	}
	if got, want := vm.Get("sent").String(), `POST /api/downloads/resolve application/json {"download_id":7,"action":"overwrite","remember":true}`; got != want {
		t.Errorf("sent %q, want %q", got, want)
	}
	if got := vm.Get("got"); got == nil || got.String() != "409,false,gone" {
		t.Errorf("answer: %v", got)
	}
}

func TestConflictMarkup(t *testing.T) {
	src, err := os.ReadFile("web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	page := string(src)
	start := strings.Index(page, `<template x-if="conflictDialog">`)
	if start < 0 {
		t.Fatal("no conflict dialog")
	}
	dialog := page[start:]
	dialog = dialog[:strings.Index(dialog, "<!-- /File-exists dialog -->")+1]
	for _, needed := range []string{
		`id="conflict-dialog" role="dialog" aria-modal="true"`,
		`:aria-label="conflictDialog.path ? 'File already exists' : 'File could not be moved'"`,
		`@keydown.escape.window="closeConflict()"`,
		`x-text="conflictDialog.path"`,
		`deletes the existing file`,
		`x-show="isAdmin && conflictDialog.path && conflictDialog.canRemember"`,
		`x-show="conflictDialog.path">The new file is waiting, because this file is already there:`,
		`x-show="isAdmin && conflictDialog.path">"Overwrite" deletes the existing file.`,
		`x-show="!isAdmin && conflictDialog.path"`,
		`x-text="conflictDialog.path ? 'Keep both' : 'Try again'"`,
		`Always do this (changes the setting)`,
		`id="conflict-keep-both"`,
	} {
		if !strings.Contains(dialog, needed) {
			t.Errorf("dialog lacks %s", needed)
		}
	}
	if strings.Contains(dialog, "x-html") {
		t.Error("dialog uses x-html")
	}
	if !regexp.MustCompile(`(?s)<template x-if="isAdmin && conflictDialog\.path">\s*<button class="btn btn-sm btn-danger"[^\n]*resolveConflict\('overwrite'\)[^\n]*>Overwrite</button>\s*</template>`).MatchString(dialog) {
		t.Error("Overwrite is not an admin-only danger button")
	}
	for _, needed := range []string{
		`x-text="dl.status === 'conflict' ? (conflictPath(dl) ? 'file exists' : 'not moved') : dl.status"`,
		`@click="decideConflict(dl)">Decide…</button>`,
		`@click="cancelConflict(dl)"`,
		`x-model="systemForm.downloads.on_conflict"`,
		`systemLocked('downloads.on_conflict')`,
		`<option value="ask">Ask me</option>`,
		`<option value="keep_both">Keep both</option>`,
		`<option value="overwrite">Overwrite</option>`,
	} {
		if !strings.Contains(page, needed) {
			t.Errorf("index.html lacks %s", needed)
		}
	}
}

const moveFailed = "could not move to /srv/media: disk full, file left at /srv/tmp/a.mkv"

func TestConflictFailedMove(t *testing.T) {
	run := conflictStore(t)
	run(`rows[1].error_message = '` + moveFailed + `'; app.decideConflict(app.downloads[1]);`)
	// The message is an error, not the path of an existing file.
	want(t, run, `[app.conflictDialog.path, app.conflictDialog.error].join('|')`, "|"+moveFailed)
	run(`app.resolveConflict('overwrite');`)
	want(t, run, `calls.join()`, "") // there is no file to overwrite
	run(`app.resolveConflict('keep_both');`)
	want(t, run, `calls.join()`, "7:keep_both:false")

	run = conflictStore(t)
	run(`var went = '';
		app.setView = function() {};
		app.loadFileRoots = function() { return Promise.resolve(); };
		app.fileRootsList = ['/srv/Downloads'];
		app._fmLoadWithWalkUp = function(dir) { went = dir; return Promise.resolve(true); };
		rows[1].error_message = '` + moveFailed + `';
		app.openDownloadInFiles(rows[1]);`)
	want(t, run, `went`, "/srv/Downloads")
}

// slow makes the resolve request and every list reload wait until released.
const slow = `var release, loads = [];
	api.resolveDownload = function(id, action) { calls.push(id + ':' + action); return new Promise(function(r) { release = r; }); };
	app.loadDownloads = function() { return new Promise(function(r) {
		loads.push(function(list) { app.downloads = list; r(); }); }); };
	var ok = {status: 200, ok: true, data: {}};
	function asked(id, path) { var x = row(id, 'conflict', 'a.mkv'); x.error_message = 'already exists: ' + path; return x; }
	function question() { var d = app.conflictDialog; return d ? d.id + ' ' + (d.path || d.error) : 'none'; }`

func TestConflictSameRowAsksAgain(t *testing.T) {
	const again = "7 /srv/other/a.mkv"
	start := func() func(string) goja.Value {
		run := conflictStore(t)
		run(slow)
		run(`app.decideConflict(app.downloads[1]); app.resolveConflict('overwrite');`)
		return run
	}
	t.Run("event before the response", func(t *testing.T) {
		run := start()
		run(`conflictEvent(7);`)
		run(`loads[0]([rows[0], asked(7, '/srv/other/a.mkv')]);`)
		run(`release(ok);`)
		run(`loads[1]([rows[0], asked(7, '/srv/other/a.mkv')]);`)
		want(t, run, `question()`, again)
	})
	t.Run("event during the reload, which is stale", func(t *testing.T) {
		run := start()
		run(`release(ok);`)
		run(`conflictEvent(7);`)
		run(`loads[0]([rows[0], row(7, 'processing', 'a.mkv')]);`)
		run(`loads[1]([rows[0], asked(7, '/srv/other/a.mkv')]);`)
		want(t, run, `question()`, again) // not the other waiting row
	})
	t.Run("event during the reload, which finishes last", func(t *testing.T) {
		run := start()
		run(`release(ok);`)
		run(`conflictEvent(7);`)
		run(`loads[1]([rows[0], asked(7, '/srv/other/a.mkv')]);`)
		run(`loads[0]([rows[0], asked(7, '/srv/other/a.mkv')]);`)
		want(t, run, `question()`, again)
	})
	t.Run("same failure twice", func(t *testing.T) {
		run := conflictStore(t)
		run(`rows[1].error_message = '` + moveFailed + `'; app.decideConflict(rows[1]); app.resolveConflict('keep_both');`)
		want(t, run, `shown()`, "7")
	})
}

func TestConflictDialogClosesWhenRowHandledElsewhere(t *testing.T) {
	// The real loadDownloads, fed by the fake API.
	real := `var fresh = factory(); app.loadDownloads = fresh.loadDownloads;
		app.loadDownloadTargets = function() {}; app._predictDownloadTargets = function() {};
		api.getDownloads = function() { return Promise.resolve(rows); };
		app.decideConflict(app.downloads[1]);`

	run := conflictStore(t)
	run(real)
	run(`app.loadDownloads();`)
	want(t, run, `shown()`, "7") // still waiting
	run(`rows = [row(8, 'conflict', 'b.mkv'), row(7, 'cancelled', 'a.mkv')];
		app._handleWsEvent({type: 'download_status', data: {download_id: 7, status: 'cancelled'}});`)
	want(t, run, `shown()`, "none")
	// Not closed by the user, so the next question may still open.
	run(`conflictEvent(8);`)
	want(t, run, `shown()`, "8")

	run = conflictStore(t)
	run(real)
	run(`app._handleWsEvent({type: 'download_status', data: {download_id: 7, status: 'processing', phase: 'moving'}});`)
	want(t, run, `shown()`, "none")

	// Our own decision also reports "processing": keep the dialog until it answers.
	run = conflictStore(t)
	run(slow)
	run(`app.decideConflict(app.downloads[1]); app.resolveConflict('keep_both');
		app._handleWsEvent({type: 'download_status', data: {download_id: 7, status: 'processing'}});`)
	want(t, run, `shown()`, "7")
}

func TestConflictResolveFailsAfterClose(t *testing.T) {
	run := conflictStore(t)
	run(slow)
	run(`app.decideConflict(app.downloads[1]); app.resolveConflict('keep_both'); app.closeConflict();`)
	run(`release({status: 500, ok: false, data: {error: 'disk on fire'}});`)
	want(t, run, `[shown(), app.unreadErrors, app.errors[0] && app.errors[0].message].join('|')`,
		"none|1|a.mkv: disk on fire")
}

func TestDeleteServerRefusedIsShown(t *testing.T) {
	run := conflictStore(t)
	run(`var alerts = [], reloads = 0;
		function alert(m) { alerts.push(m); }
		api.deleteServer = function() { return Promise.reject(new Error('downloads of this server are waiting')); };
		app.loadSettingsData = app.loadServersAndRealms = function() { reloads++; };
		app.settingsServers = [{id: 1}];
		app.deleteServer(1);`)
	want(t, run, `[alerts.join(), app.settingsServers.length, reloads].join('|')`,
		"Delete failed: downloads of this server are waiting|1|0")
}

// The server's reason has to reach the caller of a refused DELETE.
func TestDeleteServerRequestKeepsReason(t *testing.T) {
	src, err := os.ReadFile("web/js/api.js")
	if err != nil {
		t.Fatal(err)
	}
	vm := goja.New()
	if _, err := vm.RunString(`var got, window = {};
		function fetch() { return Promise.resolve({status: 409, ok: false, json: function() { return Promise.resolve({error: 'files are waiting'}); }}); }` +
		string(src) + `
		api.deleteServer(1).then(function() { got = 'resolved'; }, function(e) { got = e.message; });`); err != nil {
		t.Fatal(err)
	}
	if got := vm.Get("got").String(); got != "files are waiting" {
		t.Errorf("got %q", got)
	}
}
