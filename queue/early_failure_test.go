package queue

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/RealDtx/maxwell-irc/irc"
)

// Every early failure marks the download failed, tells the UI and requests the
// next pack. /proc is an existing directory on a filesystem with no free space.
func TestEarlyFailures(t *testing.T) {
	offer := func(r *raceRig) { r.offer("a.bin", 4500) }
	message := func(r *raceRig, kind, text string) {
		r.e.handleMessage(irc.Event{Type: irc.EventIRCMessage, ServerID: r.server, Nick: "Bot", Channel: "Bot",
			Data: map[string]string{"type": kind, "message": text}})
	}
	pending := func(r *raceRig) *PendingRequest { return r.e.GetPendingRequest(r.server, "Bot") }

	for _, c := range []struct {
		name, want string // want: part of the recorded error
		run        func(r *raceRig)
	}{
		{"disk full", "insufficient disk space", func(r *raceRig) {
			r.e.storage.MinFreeSpace = "1000TB"
			offer(r)
		}},
		{"temp dir full", "insufficient disk space", func(r *raceRig) {
			r.e.storage.TempDir = "/proc"
			offer(r)
		}},
		{"downloads dir full on another filesystem", "insufficient disk space", func(r *raceRig) {
			r.e.storage.DownloadsDir = "/proc"
			offer(r)
		}},
		{"temp dir cannot be created", "temp dir", func(r *raceRig) {
			file := filepath.Join(r.t.TempDir(), "file")
			os.WriteFile(file, nil, 0644)
			r.e.storage.TempDir = filepath.Join(file, "sub")
			offer(r)
		}},
		{"unencrypted offer", "requires SSL", func(r *raceRig) {
			pending(r).SSLMode = "require"
			offer(r)
		}},
		{"passive answer fails", "IPv4", func(r *raceRig) {
			r.e.SetPassive("41000-41050", "::1")
			r.e.handleMessage(irc.Event{Type: irc.EventIRCMessage, ServerID: r.server, Nick: "Bot",
				Data: map[string]string{"type": "ctcp", "message": "DCC SEND a.bin 2130706433 0 5 7"}})
			r.e.wg.Wait()
		}},
		{"bot has no SSL", "requires SSL", func(r *raceRig) {
			pending(r).SSLMode, pending(r).SSLAsked = "require", true
			message(r, "notice", "unknown command")
		}},
		{"invalid pack", "Invalid Pack", func(r *raceRig) { message(r, "notice", "** Invalid Pack Number") }},
		{"server refused the message", "refused", func(r *raceRig) { message(r, "refused", "no such nick") }},
		{"no answer", "no response", func(r *raceRig) {
			pending(r).CreatedAt = time.Now().Add(-2 * pendingRequestTimeout)
			r.e.expirePendingRequests()
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRaceRig(t)
			a := r.add(1, "a.bin")
			r.e.RegisterPendingRequest(a.ID, r.server, "Bot")
			r.add(2, "b.bin")

			c.run(r)

			d, err := r.store.GetDownload(a.ID)
			if err != nil {
				t.Fatal(err)
			}
			if d.Status != "failed" || !strings.Contains(d.ErrorMessage, c.want) {
				t.Errorf("status %s (%q), want failed with %q", d.Status, d.ErrorMessage, c.want)
			}
			if !r.sawFailedEvent() {
				t.Error("no failed event")
			}
			got := r.sent()
			if !slices.ContainsFunc(got, func(l string) bool { return strings.HasSuffix(l, "send #2") }) {
				t.Errorf("sent %q, want the next pack requested", got)
			}
		})
	}
}
