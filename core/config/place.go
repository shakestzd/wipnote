package config

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

var (
	errOutside = errors.New("path outside the allowed folder")
	errLink    = errors.New("is a link, or was replaced while wipnote opened it; wipnote does not follow links here")
	errNotFile = errors.New("is not a regular file")
	errNotDir  = errors.New("is not a folder")
)

// place is a folder that config commands may read. Every settings file is
// opened through it, by a name relative to the folder. It opens one path part
// at a time and refuses a link at each one.
type place struct{ dir string }

// parent opens the folder that holds rel. The caller closes it. The next step
// uses this open folder, so swapping a parent for a link has no effect.
func (p place) parent(rel string) (*os.Root, string, error) {
	if !filepath.IsLocal(rel) || filepath.Clean(rel) == "." {
		return nil, "", errOutside
	}
	parts := strings.Split(filepath.Clean(rel), string(filepath.Separator))
	dir, err := os.OpenRoot(p.dir)
	if err != nil {
		return nil, "", err
	}
	for i, part := range parts[:len(parts)-1] {
		next, err := descend(dir, part)
		_ = dir.Close()
		if err != nil {
			return nil, "", fmt.Errorf("%s: %w", filepath.Join(parts[:i+1]...), err)
		}
		dir = next
	}
	return dir, parts[len(parts)-1], nil
}

func descend(dir *os.Root, name string) (*os.Root, error) {
	info, err := dir.Lstat(name)
	switch {
	case err != nil:
		return nil, err
	case info.Mode()&fs.ModeSymlink != 0:
		return nil, errLink
	case !info.IsDir():
		return nil, errNotDir
	}
	next, err := dir.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	// OpenRoot follows links. Comparing it with the entry above proves that
	// it followed none.
	if opened, err := next.Stat("."); err != nil || !os.SameFile(info, opened) {
		_ = next.Close()
		return nil, errLink
	}
	return next, nil
}

func regular(dir *os.Root, name string) (fs.FileInfo, error) {
	info, err := dir.Lstat(name)
	switch {
	case err != nil:
		return nil, err
	case info.Mode()&fs.ModeSymlink != 0:
		return nil, errLink
	case !info.Mode().IsRegular():
		return nil, errNotFile
	}
	return info, nil
}

func readIn(dir *os.Root, name string) ([]byte, error) {
	info, err := regular(dir, name)
	if err != nil {
		return nil, err
	}
	// The file can be a pipe by now, and opening one must not wait for its writer.
	f, err := dir.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if opened, err := f.Stat(); err != nil || !os.SameFile(info, opened) {
		return nil, errLink
	}
	return io.ReadAll(f)
}

func (p place) stat(rel string) error {
	dir, name, err := p.parent(rel)
	if err != nil {
		return err
	}
	defer dir.Close()
	_, err = regular(dir, name)
	return err
}

func (p place) read(rel string) ([]byte, error) {
	dir, name, err := p.parent(rel)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	return readIn(dir, name)
}

func (p place) list(rel string) ([]fs.DirEntry, error) {
	dir, name, err := p.parent(rel)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	sub, err := descend(dir, name)
	if err != nil {
		return nil, err
	}
	defer sub.Close()
	return fs.ReadDir(sub.FS(), ".")
}
