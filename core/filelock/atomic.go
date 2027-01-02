package filelock

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/shakestzd/wipnote/core/fsprobe"
)

// atomicWriteSeq makes each temp name unique within one process, so two
// goroutines writing the same path never share a temp file.
var atomicWriteSeq atomic.Int64

// tempMark is between the name of a file and what makes its temp name unique.
const tempMark = ".tmp."

// WriteFileAtomic replaces path with data so readers see either the old or
// the new content, never a partial file. It writes "<path>.tmp.<pid>.<seq>"
// in the same directory with perm, fsyncs it, renames it over path and syncs
// the directory; the temp file is removed on any failure. It takes no lock: callers that need
// writers serialised hold a Guard. The parent directory must exist.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp := fmt.Sprintf("%s%d.%d", path+tempMark, os.Getpid(), atomicWriteSeq.Add(1))
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return fmt.Errorf("open temp file: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := Replace(tmp, path); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("rename temp to target: %w", err)
	}
	return nil
}

// RemoveStaleTemps removes the temp files that killed writers of path left,
// those last changed before limit. A younger one can still be in use.
func RemoveStaleTemps(path string, limit time.Time) error {
	dir, name := filepath.Split(path)
	entries, err := os.ReadDir(filepath.Clean(dir))
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), name+tempMark) {
			continue
		}
		info, err := e.Info()
		if err == nil && info.ModTime().Before(limit) {
			err = os.Remove(filepath.Join(dir, e.Name()))
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) { // another writer can be first
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Replace renames tmp, whose content is already synced, over path and syncs
// the folder, so a power cut cannot bring the old file back.
func Replace(tmp, path string) error {
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	return SyncDir(filepath.Dir(path))
}

// SyncDir puts the names in dir on disk. Windows and some mounted file systems
// cannot sync a folder; there it does nothing.
func SyncDir(dir string) error {
	fsprobe.Touch(fsprobe.OpSync, dir)
	if runtime.GOOS == "windows" {
		return nil
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	if err := d.Sync(); err != nil && !errors.Is(err, syscall.EINVAL) && !errors.Is(err, errors.ErrUnsupported) {
		return fmt.Errorf("sync folder %s: %w", dir, err)
	}
	return nil
}
