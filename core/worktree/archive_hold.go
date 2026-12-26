package worktree

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// heldArchive is the archive of a worktree that is being removed. It stays open
// during the removal, so it can be written again when something deletes it
// before git is done. The zero value, with no path, holds nothing.
type heldArchive struct {
	path string
	read fs.FileInfo // the file that was compared with the worktree
	file *os.File
}

// duringRemoval is a test seam: it runs when nothing can stop the removal.
var duringRemoval = func() {}

// hold is the last check before the removal: the archive must still be the file
// that was compared.
func (h *heldArchive) hold() error {
	beforeLastCheck()
	if h.path != "" {
		if err := sameArchive(h.path, h.read); err != nil {
			return err
		}
		f, err := os.OpenFile(h.path, os.O_RDONLY|openFlags, 0)
		if err != nil {
			return fmt.Errorf("%w: %w", errArchiveLost, err)
		}
		if now, err := f.Stat(); err != nil || !sameVersion(now, h.read) {
			_ = f.Close()
			return fmt.Errorf("%w: %s", errArchiveLost, h.path)
		}
		h.file = f
	}
	duringRemoval()
	return nil
}

// settle ends the hold after the removal and returns where the archive is. One
// that is gone, or replaced by another file, is written again from the open one.
// lost says why the only copy of the files is not safe, or "".
func (h *heldArchive) settle() (at, lost string) {
	if h.file == nil {
		return h.path, ""
	}
	defer h.file.Close()
	if sameArchive(h.path, h.read) == nil {
		return h.path, ""
	}
	if now, err := h.file.Stat(); err != nil || !sameVersion(now, h.read) {
		return h.path, "something changed the archive " + h.path + " during the removal"
	}
	dest := h.path
	if _, err := os.Lstat(dest); !errors.Is(err, fs.ErrNotExist) {
		dest = strings.TrimSuffix(dest, ".tar.gz") + "-again-" + rand.Text()[:8] + ".tar.gz" // the other file is not ours
	}
	if err := makeArchiveFolder(filepath.Dir(dest)); err != nil {
		return "", "the archive went during the removal and cannot be written again: " + firstLine(err.Error())
	}
	if _, err := placeArchive(dest, func(w io.Writer) error {
		_, err := io.Copy(w, io.NewSectionReader(h.file, 0, h.read.Size()))
		return err
	}); err != nil {
		return "", "the archive went during the removal and cannot be written again: " + firstLine(err.Error())
	}
	return dest, ""
}

// sameVersion reports that now is the file was, not written to since.
func sameVersion(now, was fs.FileInfo) bool {
	return os.SameFile(now, was) && now.Size() == was.Size() && now.ModTime().Equal(was.ModTime())
}
