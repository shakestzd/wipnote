package retention

import (
	"fmt"
	"os"
	"path/filepath"
)

// writeArchivePart writes the events of a session to path, or to the next free
// part name when path is taken. It returns the name it used. The file gets that
// name only when it is complete and on disk, so a process that dies here leaves
// a temporary file that no reader takes for an archive.
func writeArchivePart(path, id, events string) (string, error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+id+".tmp-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if err := compressEvents(tmp, id, events); err != nil {
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		return "", fmt.Errorf("sync archive file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("close archive file: %w", err)
	}
	return publish(tmp.Name(), path, id)
}

// publish names a complete file. A link, unlike a rename, never replaces a file
// that is already there.
func publish(tmp, path, id string) (string, error) {
	for n := 1; ; n++ {
		err := os.Link(tmp, path)
		if err == nil {
			return path, syncDir(filepath.Dir(path))
		}
		if !os.IsExist(err) {
			return "", err
		}
		path = filepath.Join(filepath.Dir(path), fmt.Sprintf("%s.part-%06d.tar.gz", id, n))
	}
}

// syncDir puts the new name on disk before the caller removes the live file.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
