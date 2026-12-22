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
		`id="conflict-dialog" role="dialog" aria-modal="true" aria-label="File already exists"`,
		`@keydown.escape.window="closeConflict()"`,
		`x-text="conflictDialog.path"`,
		`deletes the existing file`,
		`x-show="isAdmin && conflictDialog.canRemember"`,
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
	if !regexp.MustCompile(`(?s)<template x-if="isAdmin">\s*<button class="btn btn-sm btn-danger"[^\n]*resolveConflict\('overwrite'\)[^\n]*>Overwrite</button>\s*</template>`).MatchString(dialog) {
		t.Error("Overwrite is not an admin-only danger button")
	}
	for _, needed := range []string{
		`x-text="dl.status === 'conflict' ? 'file exists' : dl.status"`,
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
