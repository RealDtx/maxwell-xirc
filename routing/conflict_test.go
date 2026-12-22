package routing

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func put(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func want(t *testing.T, path, content string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil || string(b) != content {
		t.Errorf("%s holds %q (err %v), want %q", path, b, err, content)
	}
}

func onlyEntry(t *testing.T, dir, name string) {
	t.Helper()
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Name() != name {
			t.Errorf("unexpected %q left in %s", e.Name(), dir)
		}
	}
}

func TestMoveUsesNameAndOverwrite(t *testing.T) {
	temp, dest := t.TempDir(), t.TempDir()
	put(t, filepath.Join(dest, "a.mkv"), "precious")

	got, err := Move(put(t, filepath.Join(temp, "a.1.mkv"), "new"), dest, "a.mkv", false)
	if err != nil || got != filepath.Join(dest, "a (1).mkv") {
		t.Fatalf("keep both: %q, %v", got, err)
	}
	want(t, filepath.Join(dest, "a.mkv"), "precious")

	got, err = Move(put(t, filepath.Join(temp, "a.1.mkv"), "newer"), dest, "a.mkv", true)
	if err != nil || got != filepath.Join(dest, "a.mkv") {
		t.Fatalf("overwrite: %q, %v", got, err)
	}
	want(t, got, "newer")
}

func TestMoveRefuses(t *testing.T) {
	temp, dest := t.TempDir(), t.TempDir()
	src := put(t, filepath.Join(temp, "a.mkv"), "new")
	os.Mkdir(filepath.Join(dest, "folder"), 0755)
	os.Symlink(filepath.Join(dest, "folder"), filepath.Join(dest, "link"))
	os.Symlink(src, filepath.Join(dest, "self"))

	for name, why := range map[string]string{
		"folder": "a directory", "link": "a link to a directory", "self": "the source itself",
		"../escape": "a path", "..": "the parent", "": "empty",
	} {
		if got, err := Move(src, dest, name, true); err == nil {
			t.Errorf("overwrote %s: %q", why, got)
			os.Rename(got, src)
		}
	}
	if got, err := Move(src, temp, "a.mkv", true); err == nil {
		t.Errorf("moved a file onto itself: %q", got)
	}
	want(t, src, "new")
}

// A copy that fails half way must not damage what it was about to replace.
func TestFailedCopyKeepsExisting(t *testing.T) {
	dest := t.TempDir()
	old := put(t, filepath.Join(dest, "a.mkv"), "precious")
	if err := copyFile(t.TempDir(), old); err == nil { // reading a directory fails
		t.Fatal("copy of a directory succeeded")
	}
	want(t, old, "precious")
	onlyEntry(t, dest, "a.mkv")
}

func TestOverwriteWithoutPermission(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores permissions")
	}
	dest := t.TempDir()
	old := put(t, filepath.Join(dest, "a.mkv"), "precious")
	src := put(t, filepath.Join(t.TempDir(), "a.mkv"), "new")
	os.Chmod(dest, 0500)
	defer os.Chmod(dest, 0700)
	if _, err := Move(src, dest, "a.mkv", true); err == nil {
		t.Fatal("moved into a read-only directory")
	}
	want(t, old, "precious")
	want(t, src, "new")
}

// otherFilesystem returns a directory on a different filesystem than dir.
func otherFilesystem(t *testing.T, dir string) string {
	t.Helper()
	other, err := os.MkdirTemp("/dev/shm", "xirc-test-*")
	if err != nil {
		t.Skip("no /dev/shm")
	}
	t.Cleanup(func() { os.RemoveAll(other) })
	var a, b syscall.Stat_t
	syscall.Stat(dir, &a)
	syscall.Stat(other, &b)
	if a.Dev == b.Dev {
		t.Skip("/dev/shm is on the same filesystem")
	}
	return other
}

func TestOverwriteAcrossFilesystems(t *testing.T) {
	dest := t.TempDir()
	temp := otherFilesystem(t, dest)
	old := put(t, filepath.Join(dest, "a.mkv"), "precious")

	src := put(t, filepath.Join(temp, "a.mkv"), "new")
	if os.Getuid() != 0 {
		os.Chmod(src, 0) // unreadable: the copy fails
		if _, err := Move(src, dest, "a.mkv", true); err == nil {
			t.Fatal("copied an unreadable file")
		}
		want(t, old, "precious")
		onlyEntry(t, dest, "a.mkv")
		os.Chmod(src, 0644)
	}

	if _, err := Move(src, dest, "a.mkv", true); err != nil {
		t.Fatal(err)
	}
	want(t, old, "new")
	onlyEntry(t, dest, "a.mkv")
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Errorf("source left behind: %v", err)
	}
	// The temporary file is created private; the result must not be.
	if fi, err := os.Stat(old); err != nil || fi.Mode().Perm() != 0644 {
		t.Errorf("mode %v (err %v), want 0644", fi.Mode().Perm(), err)
	}
}
