package scratch

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// eachManifest calls fn for every session's manifest in the store, in name
// order. A manifest that cannot be read, or an error from fn, is reported and
// does not stop the others.
func eachManifest(storeDir string, fn func(session string, m Manifest) error) error {
	root := filepath.Join(storeDir, "scratch")
	dirs, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("scratch: list sessions: %w", err)
	}
	var problems []error
	for _, d := range dirs {
		if !d.IsDir() || !SafeSessionID(d.Name()) {
			continue
		}
		m, raw, err := load(ManifestPath(filepath.Join(root, d.Name())))
		if err == nil && raw != nil {
			err = fn(d.Name(), m)
		}
		if err != nil {
			problems = append(problems, fmt.Errorf("session %s: %w", d.Name(), err))
		}
	}
	return errors.Join(problems...)
}
