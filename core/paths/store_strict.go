package paths

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// StoreOwnerStrict is StoreOwnerFor the main checkout root, for a caller that
// deletes on what the store does not list. StoreOwnerFor reads a store it
// cannot look into as no store. Here that is an error, and so is a .wipnote
// entry that no store explains.
func StoreOwnerStrict(root string) (string, error) {
	owner := StoreOwnerFor(root)
	if owner != "" && realDir(owner) == realDir(root) {
		return owner, nil
	}
	store := filepath.Join(root, ".wipnote")
	there, err := Present(store)
	if err != nil {
		return "", err
	}
	if there && owner == "" {
		return "", fmt.Errorf("%s exists but is not a store wipnote can read", store)
	}
	if there { // its store would win over owner, if it is one
		for _, m := range storeMarkers {
			if _, err := Present(filepath.Join(store, m)); err != nil {
				return "", err
			}
		}
	}
	if owner != "" {
		return owner, nil
	}
	return "", noShadowRoot(root)
}

// noShadowRoot is an error when a folder that can be root's shadow root exists
// and is not plainly another project's.
func noShadowRoot(root string) error {
	real := realDir(root)
	for _, dir := range shadowCandidates(real) {
		there, err := Present(dir)
		if err != nil {
			return err
		}
		if !there {
			continue
		}
		if pf, ok := readProjectFile(dir); !ok || realDir(pf.CodeRoot) == real {
			return fmt.Errorf("%s exists but is not a store wipnote can read", dir)
		}
	}
	return nil
}

// Present reports whether path has an entry that can be reached. Only a plain
// "not found" is a no. A link that leads nowhere, at path or above it, is an
// error: what it should lead to is unread, not absent.
func Present(path string) (bool, error) {
	_, err := os.Stat(path)
	if !errors.Is(err, fs.ErrNotExist) {
		return err == nil, err
	}
	for p := path; ; p = filepath.Dir(p) {
		_, err := os.Lstat(p)
		if err == nil {
			if _, err := os.Stat(p); err != nil {
				return false, fmt.Errorf("%s is a link that cannot be followed", p)
			}
			return false, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return false, err
		}
		if p == filepath.Dir(p) {
			return false, nil
		}
	}
}
