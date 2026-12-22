package routing

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestHiddenName(t *testing.T) {
	a, b := hiddenName("/a/x.mkv", "/lib"), hiddenName("/b/x.mkv", "/lib")
	if a == b {
		t.Errorf("two sources share %s", a)
	}
	if again := hiddenName("/a/x.mkv", "/lib"); again != a {
		t.Errorf("not stable: %s, then %s", a, again)
	}
	long := filepath.Base(hiddenName("/a/"+strings.Repeat("x", 250), "/lib"))
	if len(long) > 255 || !strings.HasPrefix(long, ".xirc-") || !strings.HasSuffix(long, ".part") {
		t.Errorf("name %q", long)
	}
}

// What a killed copy left behind is written over, not added to.
func TestCopyReusesLeftover(t *testing.T) {
	dir := t.TempDir()
	src := put(t, filepath.Join(t.TempDir(), "a.mkv"), "new")
	put(t, hiddenName(src, dir), "left by a crash, and longer than the file")

	if err := copyFile(src, filepath.Join(dir, "a.mkv")); err != nil {
		t.Fatal(err)
	}
	want(t, filepath.Join(dir, "a.mkv"), "new")
	onlyEntry(t, dir, "a.mkv")
}

func TestCopyLeavesForeignEntryAlone(t *testing.T) {
	for name, make := range map[string]func(path, precious string){
		"symlink":   func(path, precious string) { os.Symlink(precious, path) },
		"directory": func(path, _ string) { os.Mkdir(path, 0755) },
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			src := put(t, filepath.Join(t.TempDir(), "a.mkv"), "new")
			precious := put(t, filepath.Join(t.TempDir(), "keep"), "precious")
			path := hiddenName(src, dir)
			make(path, precious)
			before, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}

			if err := copyFile(src, filepath.Join(dir, "a.mkv")); err == nil {
				t.Error("copied over something that isn't a leftover")
			}
			want(t, precious, "precious")
			if after, err := os.Lstat(path); err != nil || after.Mode() != before.Mode() {
				t.Errorf("entry changed: %v", err)
			}
		})
	}
}

// The file manager and the engine can move the same file at the same time.
func TestSameFileCopiedTwice(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(src, 0644); err != nil {
		t.Skip("no named pipes:", err)
	}
	first := make(chan error, 1)
	go func() { first <- copyFile(src, filepath.Join(dir, "a")) }()
	w, err := os.OpenFile(src, os.O_WRONLY, 0) // once the first copy reads
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	w.WriteString("first half, ")

	second := make(chan error, 1)
	go func() { second <- copyFile(src, filepath.Join(dir, "b")) }()
	select {
	case err := <-second:
		if err == nil {
			t.Error("second copy of a file being copied succeeded")
		}
	case <-time.After(time.Second):
		t.Error("second copy runs alongside the first")
	}
	w.WriteString("second half")
	w.Close()
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	want(t, filepath.Join(dir, "a"), "first half, second half")
}
