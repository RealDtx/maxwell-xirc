package server

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/RealDtx/maxwell-irc/db"
)

func TestServerAPI_TLSVerify(t *testing.T) {
	srv, _, _ := newSettingsTestServer(t, 2)
	store := srv.store
	const base = `"name":"s","host":"irc.example.com","port":6697,"ssl":true,"nickname":"n"`
	stored := func(id int64) bool {
		s, err := store.GetServer(id)
		if err != nil {
			t.Fatal(err)
		}
		return s.TLSVerify
	}
	create := func(extra string) int64 {
		w := adminDo(t, srv, "POST", "/api/servers", "{"+base+extra+"}")
		if w.Code != 201 {
			t.Fatalf("create: %d %s", w.Code, w.Body.String())
		}
		var s db.Server
		json.Unmarshal(w.Body.Bytes(), &s)
		return s.ID
	}
	update := func(id int64, extra string) {
		if w := adminDo(t, srv, "PUT", fmt.Sprintf("/api/servers/%d", id), "{"+base+extra+"}"); w.Code != 200 {
			t.Fatalf("update: %d %s", w.Code, w.Body.String())
		}
	}

	id := create("")
	if !stored(id) {
		t.Error("new server without the field: verification off")
	}
	if off := create(`,"tls_verify":false`); stored(off) {
		t.Error("new server with tls_verify false: verification on")
	}
	for _, want := range []bool{false, true} {
		update(id, fmt.Sprintf(`,"tls_verify":%v`, want))
		if stored(id) != want {
			t.Errorf("update to %v not stored", want)
		}
		update(id, "")
		if stored(id) != want {
			t.Errorf("update without the field changed %v", want)
		}
	}
}

func TestConfigTransfer_TLSVerify(t *testing.T) {
	srv, _, _ := newSettingsTestServer(t, 2)
	store := srv.store
	kept := db.Server{Name: "kept", Host: "irc.example.com", Port: 6697, SSL: true, TLSVerify: true, Nickname: "n", AuthMethod: "none", Enabled: true}
	if err := store.CreateServer(&kept); err != nil {
		t.Fatal(err)
	}
	export := adminDo(t, srv, "GET", "/api/config/export", "").Body.String()
	if !strings.Contains(strings.ReplaceAll(export, " ", ""), `"tls_verify":true`) {
		t.Errorf("export lacks tls_verify: %s", export)
	}

	file := func(servers ...string) string {
		return `{"format":"` + configFormat + `","version":1,"servers":[` + strings.Join(servers, ",") + `]}`
	}
	entry := func(name, extra string) string {
		return `{"name":"` + name + `","host":"irc.example.com","port":6697,"ssl":true,"nickname":"n2","auth_method":"none","enabled":true` + extra + `}`
	}

	// A file from before the setting: new servers come in unverified, and
	// overwriting a server does not silently switch its verification off.
	old := file(entry("kept", ""), entry("fromOld", ""))
	items := previewItems(t, srv, old)
	for _, c := range items["kept"].Changes {
		if c == "tls_verify" {
			t.Errorf("preview claims tls_verify changes: %v", items["kept"].Changes)
		}
	}
	applyImport(t, srv, old, "overwrite", "")
	if s := serverByName(t, store, "fromOld"); s == nil || s.TLSVerify {
		t.Errorf("server from an old file: %+v, want verification off", s)
	}
	if s := serverByName(t, store, "kept"); s.Nickname != "n2" || !s.TLSVerify {
		t.Errorf("overwritten by an old file: nick %s verify %v", s.Nickname, s.TLSVerify)
	}

	applyImport(t, srv, file(entry("kept", `,"tls_verify":false`), entry("fromNew", `,"tls_verify":true`)), "overwrite", "")
	if serverByName(t, store, "kept").TLSVerify {
		t.Error("tls_verify false in the file was not applied")
	}
	if s := serverByName(t, store, "fromNew"); s == nil || !s.TLSVerify {
		t.Errorf("server from a new file: %+v, want verification on", s)
	}
}
