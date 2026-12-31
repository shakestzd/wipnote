package config

import (
	"bytes"
	"crypto/rand"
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
	errOutside  = errors.New("path outside the allowed folder")
	errLink     = errors.New("is a link, or was replaced while wipnote opened it; wipnote does not follow links here")
	errHardLink = errors.New("has a second name (a hard link); wipnote does not write it")
	errNotFile  = errors.New("is not a regular file")
	errNotDir   = errors.New("is not a folder")
)

// place is a folder that config commands may touch. Every settings file, the
// history and the backups are opened through it, by a name relative to the
// folder. It opens one path part at a time and refuses a link at each one.
type place struct{ dir string }

// parent opens the folder that holds rel. The caller closes it. All later
// steps use this open folder, so swapping a parent for a link has no effect.
func (p place) parent(rel string, create bool) (*os.Root, string, error) {
	if !filepath.IsLocal(rel) || filepath.Clean(rel) == "." {
		return nil, "", errOutside
	}
	parts := strings.Split(filepath.Clean(rel), string(filepath.Separator))
	dir, err := os.OpenRoot(p.dir)
	if err != nil {
		return nil, "", err
	}
	for i, part := range parts[:len(parts)-1] {
		next, err := descend(dir, part, create)
		_ = dir.Close()
		if err != nil {
			return nil, "", fmt.Errorf("%s: %w", filepath.Join(parts[:i+1]...), err)
		}
		dir = next
	}
	return dir, parts[len(parts)-1], nil
}

func descend(dir *os.Root, name string, create bool) (*os.Root, error) {
	info, err := dir.Lstat(name)
	if create && errors.Is(err, fs.ErrNotExist) {
		if err = dir.Mkdir(name, 0o700); err == nil || errors.Is(err, fs.ErrExist) {
			info, err = dir.Lstat(name)
		}
	}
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

// writable is regular for a file that wipnote is about to change.
func writable(dir *os.Root, name string) (fs.FileInfo, error) {
	info, err := regular(dir, name)
	if err == nil && hardLinked(info) {
		return nil, errHardLink
	}
	return info, err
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
	_, err := p.mode(rel)
	return err
}

// mode is the permissions of a regular file.
func (p place) mode(rel string) (fs.FileMode, error) {
	dir, name, err := p.parent(rel, false)
	if err != nil {
		return 0, err
	}
	defer dir.Close()
	info, err := regular(dir, name)
	if err != nil {
		return 0, err
	}
	return info.Mode().Perm(), nil
}

func (p place) read(rel string) ([]byte, error) {
	dir, name, err := p.parent(rel, false)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	return readIn(dir, name)
}

func (p place) list(rel string) ([]fs.DirEntry, error) {
	return p.folder(rel, false)
}

// folder lists rel, and makes it first when create is set.
func (p place) folder(rel string, create bool) ([]fs.DirEntry, error) {
	dir, name, err := p.parent(rel, create)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	sub, err := descend(dir, name, create)
	if err != nil {
		return nil, err
	}
	defer sub.Close()
	return fs.ReadDir(sub.FS(), ".")
}

// create makes rel, and its folders, and never replaces a file.
func (p place) create(rel string, data []byte, mode fs.FileMode) error {
	dir, name, err := p.parent(rel, true)
	if err != nil {
		return err
	}
	defer dir.Close()
	tmp, err := writeNew(dir, data, mode)
	if err != nil {
		return err
	}
	if err := linkFile(dir, tmp, name); err != nil {
		return errors.Join(err, dir.Remove(tmp))
	}
	err = dir.Remove(tmp)
	if err == nil || missing(err) {
		return nil
	}
	// A file with two names cannot be changed or undone here, so it does not stay.
	if holds(dir, name, data) {
		err = errors.Join(err, dir.Remove(name))
	}
	return fmt.Errorf("remove the temporary name of the new file: %v", err) // %w would show only the last part
}

// privateMode is for a new file: only this user can read it.
const privateMode fs.FileMode = 0o600

func tempName() string { return ".wipnote-config-" + rand.Text() }

func writeNew(dir *os.Root, data []byte, mode fs.FileMode) (string, error) {
	name := tempName()
	f, err := dir.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return "", errors.Join(err, dir.Remove(name))
	}
	return name, nil
}

func holds(dir *os.Root, name string, want []byte) bool {
	got, err := readIn(dir, name)
	return err == nil && bytes.Equal(got, want)
}
