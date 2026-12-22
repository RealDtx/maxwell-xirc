package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

type fakeEngine struct {
	steps   chan string
	release chan struct{}
}

func (f fakeEngine) Stop() {
	f.steps <- "engine stopping"
	<-f.release
	f.steps <- "engine stopped"
}

type fakeIRC struct{ steps chan string }

func (f fakeIRC) Shutdown() { f.steps <- "irc" }

func steps(ch chan string, n int) (out []string) {
	for range n {
		select {
		case s := <-ch:
			out = append(out, s)
		case <-time.After(time.Second):
			return append(out, "nothing")
		}
	}
	return out
}

func stopWith(grace time.Duration) (chan string, chan struct{}, chan struct{}) {
	ch, release, done := make(chan string, 8), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		stopEngineThenIRC(fakeEngine{ch, release}, fakeIRC{ch}, grace)
	}()
	return ch, release, done
}

// A passive offer being answered must not find IRC gone.
func TestEngineStopsBeforeIRC(t *testing.T) {
	ch, release, done := stopWith(time.Minute)
	if got := steps(ch, 1); got[0] != "engine stopping" {
		t.Fatalf("first step %q", got)
	}
	select {
	case s := <-ch:
		t.Fatalf("%q while the engine was still stopping", s)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	if got := steps(ch, 2); got[0] != "engine stopped" || got[1] != "irc" {
		t.Errorf("then %q", got)
	}
	<-done
}

// A long move or extraction must not cost IRC its QUIT.
func TestSlowEngineStillQuitsIRC(t *testing.T) {
	ch, release, done := stopWith(50 * time.Millisecond)
	if got := steps(ch, 2); got[0] != "engine stopping" || got[1] != "irc" {
		t.Errorf("steps %q", got)
	}
	select {
	case <-done:
		t.Error("returned before the engine had stopped")
	default:
	}
	close(release)
	<-done
}

func TestLogDirIsNotWorldReadable(t *testing.T) {
	root := t.TempDir()
	for name, c := range map[string]struct{ before, want os.FileMode }{
		"new":     {0, 0o750},
		"open":    {0o777, 0o750},
		"default": {0o755, 0o750},
		"private": {0o700, 0o700}, // never loosened
	} {
		dir := filepath.Join(root, name)
		if c.before != 0 {
			os.Mkdir(dir, c.before)
			os.Chmod(dir, c.before) // past the umask
		}
		if err := ensureLogDir(dir); err != nil {
			t.Fatal(err)
		}
		fi, err := os.Stat(dir)
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got&^c.want != 0 || got&0o700 != 0o700 {
			t.Errorf("%s: mode %v, want %v", name, got, c.want)
		}
	}
}
