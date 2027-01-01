package scratch

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/shakestzd/wipnote/core/secretscan"
)

// ErrNotInScratchpad means no manifest of the project records a scratchpad
// that holds the file.
var ErrNotInScratchpad = errors.New("not inside a scratchpad that this project has recorded; " +
	"if the session is in its first turn, retry after the turn ends")

// Keep saves the scratch file at the absolute path file and pins it, whatever
// capture thought of its name or folder. The scratchpad that a manifest
// records names the session. The size caps of a capture pass apply, and a
// file that holds a secret, or that cannot be checked for one, is refused.
func Keep(storeDir, file string) (Draft, error) {
	if !filepath.IsAbs(file) {
		return Draft{}, fmt.Errorf("%s: give the absolute path", file)
	}
	info, err := os.Lstat(file)
	if err != nil {
		return Draft{}, err
	}
	if !info.Mode().IsRegular() { // a link, too: capture never follows one
		return Draft{}, fmt.Errorf("%s: not a regular file", file)
	}
	m, rel, err := ownerOf(storeDir, file)
	if err != nil {
		return Draft{}, fmt.Errorf("%s: %w", file, err)
	}
	data, err := readKeepable(file, info)
	if err != nil {
		return Draft{}, fmt.Errorf("%s: %w", file, err)
	}
	return pin(storeDir, m.SessionID, rel, info, data)
}

// ownerOf finds the session whose scratchpad holds file, and file's path in
// it. Both sides are resolved, so a link cannot lead out of the scratchpad.
// The deepest scratchpad wins; of equals, the one that lists the file.
func ownerOf(storeDir, file string) (owner Manifest, rel string, err error) {
	all, loadErr := LoadAll(storeDir)
	real, err := filepath.EvalSymlinks(file)
	if err != nil {
		return Manifest{}, "", err
	}
	best, listed := "", false
	for _, m := range all {
		if !filepath.IsAbs(m.ScratchpadDir) {
			continue
		}
		root, err := filepath.EvalSymlinks(m.ScratchpadDir)
		if err != nil {
			continue
		}
		r, err := filepath.Rel(root, real)
		if err != nil || r == "." || !filepath.IsLocal(r) {
			continue
		}
		r = filepath.ToSlash(r)
		_, has := m.Find(r)
		if len(root) > len(best) || (root == best && has && !listed) {
			owner, rel, best, listed = m, r, root, has
		}
	}
	if best == "" {
		return Manifest{}, "", errors.Join(ErrNotInScratchpad, loadErr)
	}
	return owner, rel, nil
}

// readKeepable reads file when it passes every guard.
func readKeepable(file string, info fs.FileInfo) ([]byte, error) {
	data, ok := readRegular(file, info, MaxFileBytes)
	switch {
	case !ok:
		return nil, errors.New("cannot be read")
	case len(data) > MaxFileBytes:
		return nil, fmt.Errorf("larger than the %d KiB limit for one draft", MaxFileBytes>>10)
	case isBinary(data):
		return nil, errors.New("a binary file, which cannot be checked for a secret")
	case secretscan.Match(data):
		return nil, errors.New("it matches a secret pattern, so it is never saved")
	}
	return data, nil
}

// pin writes the copy and its pinned row under the manifest lock.
func pin(storeDir, sessionID, rel string, info fs.FileInfo, data []byte) (Draft, error) {
	path, err := CopyPath(storeDir, sessionID, rel)
	if err != nil {
		return Draft{}, err
	}
	d := Draft{SessionID: sessionID, StorePath: path}
	err = Update(storeDir, sessionID, func(m *Manifest) error {
		old, at, used := Row{}, -1, int64(0)
		for i := range m.Files {
			used += savedSize(&m.Files[i])
			if m.Files[i].Path == rel {
				old, at = m.Files[i], i
			}
		}
		if used-savedSize(&old)+int64(len(data)) > MaxSessionBytes {
			return fmt.Errorf("the session already holds its %d MiB of saved drafts", MaxSessionBytes>>20)
		}
		if err := writeCopy(path, data); err != nil {
			return err
		}
		d.Row = savedRow(rel, info, data, old.WorkItems)
		d.Pinned = true
		if at < 0 {
			m.Files = append(m.Files, d.Row)
		} else {
			m.Files[at] = d.Row
		}
		return nil
	})
	return d, err
}
