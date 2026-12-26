package retention

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	eventsName = "events.ndjson"
	// filesDir holds the archives of the sessions' other files. They can quote
	// prompts and tool calls, so git must not get them: the folder ignores
	// itself, and wipnote sync commits only the folders it knows.
	filesDir = "session-files"
)

// processState are files about a running process or its progress. They mean
// nothing once the session is archived, and a restored one would mislead: the
// index offset says that the events were read.
var processState = []string{".index-offset", ".collector-pid", ".session-pid"}

// beforeRemoval is a test seam: it runs once the archives are written.
var beforeRemoval = func() {}

// sessionEntry is a file or folder of a session's folder, as it was listed.
type sessionEntry struct {
	path, rel string
	info      fs.FileInfo
}

// listSessionDir lists sessDir and all below it, each folder before what it holds.
func listSessionDir(sessDir string) ([]sessionEntry, error) {
	var held []sessionEntry
	err := filepath.WalkDir(sessDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(sessDir, path)
		held = append(held, sessionEntry{path: path, rel: rel, info: info})
		return err
	})
	return held, err
}

// archiveListed writes the listed files to the session's archives. A session
// without events gets its private archive even when that is empty: without one
// the ID would be unknown afterwards, and the same command run again could take
// it for another session's alias.
func archiveListed(wipnoteDir, sessionID, archivePath string, held []sessionEntry) error {
	var events, others []sessionEntry
	for _, e := range held {
		switch {
		case e.rel == eventsName:
			events = append(events, e)
		case e.info.Mode().IsRegular() && !slices.Contains(processState, e.rel):
			others = append(others, e)
		}
	}
	filesPath := filesArchivePath(wipnoteDir, sessionID)
	if len(others) > 0 || archivePath == filesPath {
		if err := makeFilesDir(filepath.Dir(filesPath)); err != nil {
			return fmt.Errorf("create the folder for session files: %w", err)
		}
		if err := createArchive(sessionID, filesPath, 0o600, others); err != nil {
			return err
		}
	}
	if archivePath == filesPath {
		return nil
	}
	return createArchive(sessionID, archivePath, 0o644, events)
}

// makeFilesDir makes the private folder, with a .gitignore that covers all of it.
func makeFilesDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, ".gitignore"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = f.WriteString("*\n")
	return errors.Join(err, f.Close())
}

// removeListed removes what was listed, and nothing when a listed file changed
// since. A file written later stays, and so do the folders above it.
func removeListed(held []sessionEntry) error {
	changed := func(e sessionEntry) error {
		now, err := os.Lstat(e.path)
		if err != nil {
			return nil // gone already, or the removal reports it
		}
		same := now.IsDir() // a folder that got a file since is not empty, so it stays
		if !e.info.IsDir() {
			same = now.Size() == e.info.Size() && now.ModTime().Equal(e.info.ModTime()) && os.SameFile(now, e.info)
		}
		if !same {
			return fmt.Errorf("%s changed meanwhile", e.path)
		}
		return nil
	}
	for _, e := range held {
		if err := changed(e); err != nil {
			return err
		}
	}
	for _, e := range slices.Backward(held) {
		if err := changed(e); err != nil { // again: the removals before it took time
			return err
		}
		if err := os.Remove(e.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// filesArchivePath is where the files of a session other than its events go.
func filesArchivePath(wipnoteDir, sessionID string) string {
	return filepath.Join(wipnoteDir, filesDir, sessionID+".tar.gz")
}

// archivePathFor is where a session that completed at the given time is archived.
func archivePathFor(wipnoteDir, sessionID string, completedAt time.Time) string {
	return filepath.Join(wipnoteDir, "archive", completedAt.Format("2006-01"), sessionID+".tar.gz")
}

// createArchive writes files to the .tar.gz at path. It keeps the entries of an
// archive already there that files does not replace, and replaces that archive
// only when the new one is complete.
func createArchive(sessionID, path string, perm fs.FileMode, files []sessionEntry) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create archive dir: %w", err)
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".session-archive-*")
	if err != nil {
		return fmt.Errorf("create archive file: %w", err)
	}
	defer os.Remove(f.Name()) // gone already once it is renamed
	err = writeTarGz(f, sessionID, files, path)
	if err == nil {
		err = errors.Join(f.Chmod(perm), f.Sync())
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return fmt.Errorf("write archive: %w", err)
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return fmt.Errorf("write archive: %w", err)
	}
	return nil
}

// writeTarGz writes the .tar.gz that createArchive describes to w. An entry is
// called <sessionID>/<file>.
func writeTarGz(w io.Writer, sessionID string, files []sessionEntry, earlier string) error {
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	for _, e := range files {
		if err := addFile(tw, e.path, sessionID+"/"+filepath.ToSlash(e.rel)); err != nil {
			return err
		}
	}
	replaced := func(name string) bool {
		return slices.ContainsFunc(files, func(e sessionEntry) bool {
			now := sessionID + "/" + filepath.ToSlash(e.rel)
			// A folder can have taken the place of a file, and the other way round.
			if now == name || strings.HasPrefix(now, name+"/") || strings.HasPrefix(name, now+"/") {
				return true
			}
			// Where names ignore case, 'Notes' and 'notes' are one file.
			root := strings.TrimSuffix(e.path, e.rel)
			old, err := os.Lstat(filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(name, sessionID+"/"))))
			return err == nil && os.SameFile(old, e.info)
		})
	}
	if err := copyEntries(tw, earlier, replaced); err != nil {
		return fmt.Errorf("keep the earlier archive's files: %w", err)
	}
	if err := tw.Close(); err != nil {
		return fmt.Errorf("finalize tar: %w", err)
	}
	if err := gz.Close(); err != nil {
		return fmt.Errorf("finalize gzip: %w", err)
	}
	return nil
}

// copyEntries copies the entries of the archive at path to tw, except those
// that skip names. A missing archive has none.
func copyEntries(tw *tar.Writer, path string, skip func(name string) bool) error {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if skip(hdr.Name) {
			continue
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if _, err := io.Copy(tw, tr); err != nil {
			return err
		}
	}
}

// addFile adds the file at path to tw as name.
func addFile(tw *tar.Writer, path, name string) error {
	src, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open session file: %w", err)
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return fmt.Errorf("stat session file: %w", err)
	}
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: int64(info.Mode().Perm()), Size: info.Size(), ModTime: info.ModTime()}); err != nil {
		return fmt.Errorf("write tar header: %w", err)
	}
	if _, err := io.Copy(tw, src); err != nil {
		return fmt.Errorf("copy session file: %w", err)
	}
	return nil
}
