package routing

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
)

// MoveFile moves srcPath into destDir under its own name, never replacing a
// file. See Move.
func MoveFile(srcPath, destDir string) (string, error) {
	return Move(srcPath, destDir, filepath.Base(srcPath), false)
}

// Move moves srcPath to destDir/name, creating destDir if needed, and returns
// the final path. With overwrite a file of that name is replaced (never a
// directory); without it the new one is saved as "stem (n)ext". Rename first,
// copy+delete across filesystems. Also when it fails, the destination holds
// either the old file or the complete new one.
// If the copy succeeds but the source can't be removed, the path is returned
// together with the error: the destination is valid.
func Move(srcPath, destDir, name string, overwrite bool) (string, error) {
	if name != filepath.Base(name) || name == "." || name == ".." || name == "/" {
		return "", fmt.Errorf("invalid file name %q", name)
	}
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return "", fmt.Errorf("creating destination dir: %w", err)
	}

	destPath := filepath.Join(destDir, name)
	var err error
	if overwrite {
		err = replaceable(srcPath, destPath)
	} else {
		destPath, err = freePath(destDir, name)
	}
	if err != nil {
		return "", err
	}

	// Try atomic rename first
	err = os.Rename(srcPath, destPath)
	if err == nil {
		return destPath, nil
	}

	// Only a cross-device rename (EXDEV) is worth a copy; anything else
	// (permission denied, missing dir) would fail the copy the same way.
	if !errors.Is(err, syscall.EXDEV) {
		return "", err
	}
	size := int64(-1)
	if info, statErr := os.Stat(srcPath); statErr == nil {
		size = info.Size()
	}
	log.Printf("rename %q -> %q crosses filesystems, falling back to copy (size=%d bytes)", srcPath, destPath, size)

	// Fall back to copy + delete (cross-filesystem)
	if err := copyFile(srcPath, destPath); err != nil {
		return "", err
	}
	if err := os.Remove(srcPath); err != nil {
		return destPath, fmt.Errorf("removing source after copy: %w", err)
	}
	return destPath, nil
}

// replaceable returns why dst must not be overwritten with src, if it mustn't.
func replaceable(src, dst string) error {
	old, err := os.Stat(dst) // follows links: a link to a directory counts
	if os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	if old.IsDir() {
		return fmt.Errorf("%s is a directory", dst)
	}
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if os.SameFile(info, old) {
		return fmt.Errorf("%s and %s are the same file", src, dst)
	}
	return nil
}

// freePath returns dir/name, or dir/"stem (n)ext" when that name is taken, so
// a move never replaces a file the user already has.
// ponytail: Lstat-then-Rename is racy against another writer in the same
// folder; renameat2(RENAME_NOREPLACE) if that ever matters.
func freePath(dir, name string) (string, error) {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	p := filepath.Join(dir, name)
	for n := 1; ; n++ {
		if _, err := os.Lstat(p); os.IsNotExist(err) {
			return p, nil
		} else if err != nil {
			return "", err
		}
		p = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, n, ext))
	}
}

// DefaultSubdirDepth and MaxSubdirDepth bound how many folder levels below a
// destination root are listed as download targets and allowed for isValidTargetDir.
const (
	DefaultSubdirDepth = 3
	MaxSubdirDepth     = 5
)

// ListSubdirs returns every non-hidden directory below root down to depth
// levels, breadth-first (shallower dirs first). root itself is not included.
func ListSubdirs(root string, depth int) []string {
	var out []string
	level := []string{root}
	for d := 0; d < depth && len(level) > 0; d++ {
		var next []string
		for _, dir := range level {
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
					next = append(next, filepath.Join(dir, e.Name()))
				}
			}
		}
		out = append(out, next...)
		level = next
	}
	return out
}

// copyFile copies src to dst through a hidden temporary file beside dst, so
// dst stays as it was until the complete copy takes its place.
// ponytail: a crash mid-copy leaves the hidden file until that file is moved
// into the folder again.
func copyFile(src, dst string) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}

	dir := filepath.Dir(dst)
	hidden := hiddenName(src, dir)
	if _, busy := copying.LoadOrStore(hidden, true); busy {
		return fmt.Errorf("%s is already being copied", src)
	}
	defer copying.Delete(hidden)
	out, err := createHidden(hidden)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			out.Close()
			os.Remove(out.Name())
		}
	}()
	if _, err = io.Copy(out, in); err != nil {
		return err
	}
	// The file was created private; keep the source's mode. Best effort:
	// some network mounts refuse chmod.
	if chmodErr := out.Chmod(info.Mode().Perm()); chmodErr != nil {
		log.Printf("copying %q: %v", src, chmodErr)
	}
	if err = out.Sync(); err != nil {
		return err
	}
	if err = out.Close(); err != nil {
		return err
	}
	if err = os.Rename(out.Name(), dst); err != nil {
		return err
	}
	// Make the rename durable before the caller removes the source (best effort).
	if d, dirErr := os.Open(dir); dirErr == nil {
		d.Sync()
		d.Close()
	}
	return nil
}

// hiddenName is where copyFile builds its copy of src in dir. It depends on
// src alone, so the next attempt after a crash writes over what that one left.
func hiddenName(src, dir string) string {
	if abs, err := filepath.Abs(src); err == nil {
		src = abs
	}
	sum := sha256.Sum256([]byte(src))
	return filepath.Join(dir, fmt.Sprintf(".xirc-%x.part", sum[:8]))
}

// copying holds the hidden names in use: two moves of one file at once must
// not write over each other.
var copying sync.Map

// createHidden creates path anew. A regular file there is what an interrupted
// copy left; anything else isn't ours, and O_EXCL neither follows nor
// replaces it.
func createHidden(path string) (*os.File, error) {
	if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
}
