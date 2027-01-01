package scratch

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/shakestzd/wipnote/core/secretscan"
)

// Reasons Keep refuses a file.
var (
	ErrNotAbsolute       = errors.New("the path is not absolute")
	ErrNotRegular        = errors.New("not a regular file")
	ErrOutsideScratchpad = errors.New("the file is not inside a recorded scratchpad of this project")
	ErrSecret            = errors.New("the file matches a secret pattern")
	ErrTooLarge          = errors.New("the file is over the size limit for one draft")
	ErrSessionFull       = errors.New("the session's saved drafts are at their size limit")
)

// Keep saves one scratch file that the classifier skipped, and pins it. The
// file names its session: it must be inside the scratchpad that the session's
// manifest records. The secret check and both size limits of a capture pass
// apply, and no option turns them off.
func Keep(storeDir, file string) (Draft, error) {
	if !filepath.IsAbs(file) {
		return Draft{}, ErrNotAbsolute
	}
	info, err := os.Lstat(file)
	if err != nil {
		return Draft{}, err
	}
	if !info.Mode().IsRegular() {
		return Draft{}, ErrNotRegular
	}
	owner, rel, err := ownerOf(storeDir, file)
	if err != nil {
		return Draft{}, err
	}
	data, err := readKept(file, info)
	if err != nil {
		return Draft{}, err
	}
	var kept Draft
	err = Update(storeDir, owner.SessionID, func(m *Manifest) error {
		row, err := keepRow(storeDir, m, rel, info, data)
		if err != nil {
			return err
		}
		kept, err = newDraft(storeDir, *m, row)
		return err
	})
	return kept, err
}

// readKept reads file and applies the size limit and the secret check.
func readKept(file string, info fs.FileInfo) ([]byte, error) {
	if info.Size() > MaxFileBytes {
		return nil, ErrTooLarge
	}
	data, ok := readRegular(file, info, MaxFileBytes)
	switch {
	case !ok:
		return nil, errors.New("the file cannot be read, or changed during the read")
	case len(data) > MaxFileBytes:
		return nil, ErrTooLarge
	case secretscan.Match(data):
		return nil, ErrSecret
	}
	return data, nil
}

// keepRow copies data into the session of m and sets rel's row to a saved,
// pinned one.
func keepRow(storeDir string, m *Manifest, rel string, info fs.FileInfo, data []byte) (Row, error) {
	dir, err := SessionDir(storeDir, m.SessionID)
	if err != nil {
		return Row{}, err
	}
	var old *Row
	var used int64
	for i := range m.Files {
		if m.Files[i].Path == rel {
			old = &m.Files[i]
			continue
		}
		used += savedSize(&m.Files[i])
	}
	if used+int64(len(data)) > MaxSessionBytes {
		return Row{}, ErrSessionFull
	}
	if err := writeCopy(dir, rel, data); err != nil {
		return Row{}, err
	}
	row := savedRow(rel, info, data, old)
	row.Pinned = true
	if old != nil {
		*old = row
	} else {
		m.Files = append(m.Files, row)
	}
	return row, nil
}

// ownerOf finds the session whose recorded scratchpad holds file, and the
// file's path inside it. Links are resolved on both sides, so a link inside a
// scratchpad cannot bring in a file from outside.
func ownerOf(storeDir, file string) (owner Manifest, rel string, err error) {
	manifests, readErr := readManifests(storeDir, "")
	parent, err := filepath.EvalSymlinks(filepath.Dir(file))
	if err != nil {
		return Manifest{}, "", err
	}
	real := filepath.Join(parent, filepath.Base(file))
	longest := 0
	for _, m := range manifests {
		pad, err := filepath.EvalSymlinks(m.ScratchpadDir)
		if err != nil || !filepath.IsAbs(pad) || len(pad) <= longest {
			continue
		}
		if r, err := filepath.Rel(pad, real); err == nil && filepath.IsLocal(r) {
			owner, rel, longest = m, filepath.ToSlash(r), len(pad)
		}
	}
	if longest == 0 {
		return Manifest{}, "", errors.Join(ErrOutsideScratchpad, readErr)
	}
	return owner, rel, nil
}

// hashOf is the hex sha256 of data, as a manifest row holds it.
func hashOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
