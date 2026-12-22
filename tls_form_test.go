package main

import (
	"os"
	"testing"

	"github.com/dop251/goja"
)

// New servers verify certificates; an existing server shows what it has stored.
func TestServerFormVerifiesCertificatesForNewServers(t *testing.T) {
	vm := goja.New()
	run := func(code string) goja.Value {
		t.Helper()
		v, err := vm.RunString(code)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	run(`var boot, factory, sent;
		var window = {}, document = { addEventListener: function(_, f) { boot = f; } };
		var Alpine = { data: function(_, f) { factory = f; } };
		var localStorage = { getItem: function() { return null; } };
		var api = { createServer: function(s) { sent = s; return new Promise(function() {}); } };`)
	for _, f := range []string{"web/js/search-results.js", "web/js/app.js"} { // parseIrcUrl, then the app
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		run(string(src))
	}
	run(`boot(); var app = factory();`)

	check := func(what, code string, want bool) {
		t.Helper()
		if got := run(code).Export(); got != want {
			t.Errorf("%s: tls_verify = %v, want %v", what, got, want)
		}
	}
	check("initial form", `app.serverForm.tls_verify`, true)
	check("new server form", `app.openServerForm(); app.serverForm.tls_verify`, true)
	check("existing server", `app.openServerForm({id: 1, ssl: true, tls_verify: false}); app.serverForm.tls_verify`, false)
	check("quick add", `app.servers = []; app.quickAdd = {url: 'ircs://irc.example.com/#c', nick: 'n'};
		app.quickAddIrc(); sent.tls_verify`, true)
}
