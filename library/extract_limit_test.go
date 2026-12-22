package library

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// rawZip stores a zip holding the given entries in a new directory and
// returns its path and an empty directory to extract into.
func rawZip(t *testing.T, patch func([]byte), entries map[string][]byte) (archive, dest string) {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, content := range entries {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write(content)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if patch != nil {
		patch(buf.Bytes())
	}
	archive, dest = filepath.Join(t.TempDir(), "a.zip"), t.TempDir()
	if err := os.WriteFile(archive, buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	return archive, dest
}

func leftovers(t *testing.T, dir string) int {
	t.Helper()
	e, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return len(e)
}

func TestExtractZipLargerThanLimit(t *testing.T) {
	// Two entries that only together exceed the limit.
	archive, dest := rawZip(t, nil, map[string][]byte{"a": make([]byte, 600), "b": make([]byte, 600)})
	if _, _, err := extractZipLimit(archive, dest, 1000); err == nil {
		t.Error("1200 declared bytes extracted with a limit of 1000")
	}
	if n := leftovers(t, dest); n != 0 {
		t.Errorf("%d entries left in the destination", n)
	}
}

// A declared size near 2^64 must not wrap the sum around to a small number.
func TestExtractZipDeclaredSizeOverflow(t *testing.T) {
	archive, dest := filepath.Join(t.TempDir(), "a.zip"), t.TempDir()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, name := range []string{"a", "b"} {
		if _, err := w.CreateRaw(&zip.FileHeader{Name: name, Method: zip.Store, UncompressedSize64: 1<<63 + 1}); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(archive, buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	// The largest limit there is: only a wrapped sum would fit under it.
	if _, _, err := extractZipLimit(archive, dest, math.MaxUint64); err == nil || !strings.Contains(err.Error(), "bytes available") {
		t.Errorf("overflowing declared sizes: err = %v, want a size refusal", err)
	}
	if n := leftovers(t, dest); n != 0 {
		t.Errorf("%d entries left in the destination", n)
	}
}

func TestExtractZipTooManyEntries(t *testing.T) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for i := 0; i <= maxZipEntries; i++ {
		if _, err := w.Create("d/"); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	dir, dest := t.TempDir(), t.TempDir()
	archive := filepath.Join(dir, "a.zip")
	if err := os.WriteFile(archive, buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := extractZipLimit(archive, dest, 1<<30); err == nil {
		t.Errorf("more than %d entries accepted", maxZipEntries)
	}
	if n := leftovers(t, dest); n != 0 {
		t.Errorf("%d entries left in the destination", n)
	}
}

// archive/zip stops an entry that holds more than it declares; the up-front
// size check relies on that.
func TestExtractZipUnderstatedSize(t *testing.T) {
	archive, dest := rawZip(t, func(b []byte) {
		dir := bytes.Index(b, []byte("PK\x01\x02"))
		binary.LittleEndian.PutUint32(b[dir+24:], 10) // uncompressed size
	}, map[string][]byte{"a": make([]byte, 100_000)})
	if _, _, err := extractZipLimit(archive, dest, 1000); err == nil {
		t.Error("entry larger than declared extracted")
	}
	if n := leftovers(t, dest); n != 0 {
		t.Errorf("%d entries left in the destination", n)
	}
}
