package routing

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMoveKeepsExisting(t *testing.T) {
	src, dst := filepath.Join(t.TempDir(), "a.mkv"), t.TempDir()
	os.WriteFile(src, []byte("new"), 0644)
	os.WriteFile(filepath.Join(dst, "a.mkv"), []byte("precious"), 0644)
	moved, err := MoveFile(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "a.mkv")); string(b) != "precious" {
		t.Errorf("existing file replaced by %q", b)
	}
	if filepath.Base(moved) != "a (1).mkv" {
		t.Errorf("moved to %q, want a (1).mkv", moved)
	}
	if b, _ := os.ReadFile(moved); string(b) != "new" {
		t.Errorf("moved file contains %q, want new", b)
	}
}
