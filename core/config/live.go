package config

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func checkPath(root, path string) error {
	rel, _ := filepath.Rel(root, path)
	if !filepath.IsLocal(rel) {
		return errors.New("path outside config root")
	}
	p := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		p = filepath.Join(p, part)
		info, err := os.Lstat(p)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return errors.New("refusing config symlink")
		}
	}
	return nil
}

func (e Entry) raw() ([]byte, error) {
	rel, err := filepath.Rel(e.root, e.Path)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(e.root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.ReadFile(rel)
}

func (e Entry) apply(verb string, live, next []byte) error {
	if err := checkPath(e.root, e.Path); err != nil {
		return err
	}
	root, err := os.OpenRoot(e.root)
	if err != nil {
		return err
	}
	defer root.Close()
	rel, err := filepath.Rel(e.root, e.Path)
	if err != nil {
		return err
	}
	dir := filepath.Dir(rel)
	mode, err := prepareTarget(root, rel, verb == "create")
	if err != nil {
		return err
	}
	if verb == "delete" {
		if err := checkBytes(root, rel, live, "before delete"); err != nil {
			return err
		}
		return root.Remove(rel)
	}
	tmp := filepath.Join(dir, ".config-"+rand.Text())
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	if err = writeTemp(f, next, mode); err != nil {
		return err
	}
	if verb == "create" {
		return root.Link(tmp, rel)
	}
	return checkedRename(root, tmp, rel, live, next)
}

func prepareTarget(root *os.Root, rel string, create bool) (os.FileMode, error) {
	if create {
		return 0600, root.MkdirAll(filepath.Dir(rel), 0700)
	}
	info, err := root.Lstat(rel)
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() {
		return 0, errors.New("expected regular config file")
	}
	return info.Mode().Perm(), nil
}

func writeTemp(f *os.File, next []byte, mode os.FileMode) error {
	_, err := f.Write(next)
	if err == nil {
		err = f.Chmod(mode)
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}

type replacementRoot interface {
	ReadFile(string) ([]byte, error)
	Rename(string, string) error
}

func checkBytes(root replacementRoot, path string, want []byte, when string) error {
	got, err := root.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(got, want) {
		return fmt.Errorf("%s changed %s", path, when)
	}
	return nil
}

func checkedRename(root replacementRoot, tmp, path string, live, next []byte) error {
	if err := checkBytes(root, path, live, "before rename"); err != nil {
		return err
	}
	// Another writer can still change the file between this comparison and rename.
	// The backup holds the bytes we compared. It cannot capture that intervening edit.
	if err := root.Rename(tmp, path); err != nil {
		return err
	}
	return checkBytes(root, path, next, "after rename")
}
