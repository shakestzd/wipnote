package worktree

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ignoredLimit caps the ignored files one archive takes. A worktree with more
// is kept, never archived in part.
const ignoredLimit = 200 << 20

var errIgnoredTooLarge = errors.New("ignored files exceed 200 MB")

// cannotArchive starts every reason that keeps a worktree for its archive.
const cannotArchive = "cannot archive ignored files: "

// ignoredFile is an ignored file, link or folder, or a folder that holds one.
type ignoredFile struct {
	rel  string // slash path inside the worktree
	info fs.FileInfo
}

// ignoredFiles lists every gitignored file and folder in the worktree at path.
// Removing the worktree deletes them and git status does not show them, so none
// is judged disposable by its name. Folders are listed for their modes: one
// restored without its own would open private files to other users.
func ignoredFiles(path string) ([]ignoredFile, error) {
	l := ignoredList{root: path, seen: map[string]bool{}}
	// Only the second list names empty folders. The first is git's plain answer
	// for files, which does not depend on how git groups folders.
	for _, extra := range [][]string{nil, {"--directory"}} {
		args := append([]string{"-C", path, "ls-files", "-z", "--others", "--ignored", "--exclude-standard"}, extra...)
		out, err := exec.Command("git", args...).Output()
		if err != nil {
			return nil, fmt.Errorf("list ignored files: %w", err)
		}
		for name := range strings.SplitSeq(string(out), "\x00") {
			if name == "" {
				continue
			}
			if err := l.addTree(filepath.Clean(filepath.FromSlash(name))); err != nil {
				return nil, err
			}
		}
	}
	if l.size > ignoredLimit {
		return nil, errIgnoredTooLarge
	}
	return l.files, nil
}

// ignoredList collects ignored files, each folder before what it holds.
type ignoredList struct {
	root  string
	files []ignoredFile
	seen  map[string]bool
	size  int64
}

// addTree adds the entry at rel, the folders above it and, since an entry can
// be a folder, all it holds.
func (l *ignoredList) addTree(rel string) error {
	for i, c := range rel {
		if c != filepath.Separator {
			continue
		}
		info, err := os.Lstat(filepath.Join(l.root, rel[:i]))
		if err != nil {
			return err
		}
		if err := l.add(rel[:i], info); err != nil {
			return err
		}
	}
	return filepath.WalkDir(filepath.Join(l.root, rel), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(l.root, p)
		if err != nil || l.seen[rel] {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		return l.add(rel, info)
	})
}

func (l *ignoredList) add(rel string, info fs.FileInfo) error {
	if l.seen[rel] {
		return nil
	}
	l.seen[rel] = true
	switch mode := info.Mode(); {
	case mode.IsRegular():
		l.size += info.Size()
	case !mode.IsDir() && mode&fs.ModeSymlink == 0:
		return fmt.Errorf("%s is not a file, folder or link", rel)
	}
	l.files = append(l.files, ignoredFile{filepath.ToSlash(rel), info})
	return nil
}

// ignoredReason says why the ignored files keep the worktree, or "". It asks
// for a place to archive them and opens each file too, so a dry run promises no
// removal that would then be refused.
func ignoredReason(path, store string, linked []string) string {
	files, err := ignoredFiles(path)
	switch {
	case errors.Is(err, errIgnoredTooLarge):
		return err.Error()
	case err != nil:
		return "ignored file check failed: " + firstLine(err.Error())
	case len(files) == 0:
		return ""
	}
	if _, err := archivePlace(path, store, linked); err != nil {
		return cannotArchive + firstLine(err.Error())
	}
	if err := canOpen(path, files); err != nil {
		return cannotArchive + firstLine(err.Error())
	}
	return ""
}

// canOpen fails when a listed regular file in the worktree at root cannot be
// opened for reading.
func canOpen(root string, files []ignoredFile) error {
	for _, f := range files {
		if !f.info.Mode().IsRegular() {
			continue
		}
		in, err := openListed(filepath.Join(root, filepath.FromSlash(f.rel)), f.info)
		if err != nil {
			return err
		}
		_ = in.Close()
	}
	return nil
}

// archiveIgnored writes the worktree's ignored files to a new tar.gz in the
// store. It returns its path, or "" when there are none, and the file as
// written, for dropArchive. The caller must ask unarchived just before it
// removes the worktree.
func archiveIgnored(path, store string, linked []string) (dest string, wrote fs.FileInfo, err error) {
	files, err := ignoredFiles(path)
	if err != nil || len(files) == 0 {
		return "", nil, err
	}
	dir, err := archivePlace(path, store, linked)
	if err != nil {
		return "", nil, err
	}
	if err := makeArchiveFolder(dir); err != nil {
		return "", nil, err
	}
	dest = filepath.Join(dir, archiveName(path))
	wrote, err = placeArchive(dest, func(w io.Writer) error { return writeTarGz(w, path, files) })
	return dest, wrote, err
}

// dropArchive deletes the spare archive of a run that removed nothing. Another
// file put in its place, or a changed one, is not this run's and stays.
func dropArchive(archive string, wrote fs.FileInfo) {
	if archive != "" && sameArchive(archive, wrote) == nil {
		_ = os.Remove(archive)
	}
}

func archiveName(path string) string {
	return filepath.Base(path) + "-" + time.Now().UTC().Format("20060102T150405.000000000Z") + ".tar.gz"
}

// placeArchive puts what fill writes at dest, complete and synced, or nothing,
// and returns the file it wrote. The file is read-only, so a program that means
// another one does not write into it. Git must ignore the temporary file too, so
// its real name is checked while it is empty.
func placeArchive(dest string, fill func(io.Writer) error) (fs.FileInfo, error) {
	tmp, err := os.CreateTemp(filepath.Dir(dest), tempPrefix+"*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name()) // a no-op once renamed
	defer tmp.Close()
	if err := checkIgnored(filepath.Dir(dest), filepath.Base(dest), filepath.Base(tmp.Name())); err != nil {
		return nil, err
	}
	if err := fill(tmp); err != nil {
		return nil, err
	}
	if err := tmp.Chmod(0o400); err != nil {
		return nil, err
	}
	syncErr := tmp.Sync()
	wrote, statErr := tmp.Stat()
	if err := errors.Join(syncErr, statErr, tmp.Close()); err != nil {
		return nil, err
	}
	return wrote, os.Rename(tmp.Name(), dest)
}

// unarchived says why removing the worktree at path would lose an ignored
// file, or "". It reads the archive back and compares content, because a file
// can change and keep its size and time. No archive means no file may be there.
// read is the archive file it read, for sameArchive.
func unarchived(path, archive string) (read fs.FileInfo, why string) {
	files, err := ignoredFiles(path)
	if err != nil {
		return nil, cannotArchive + firstLine(err.Error())
	}
	archived := map[string]fileContent{}
	if archive != "" {
		if archived, read, err = readArchive(archive); err != nil {
			return nil, cannotArchive + "the archive is gone or damaged: " + firstLine(err.Error())
		}
	}
	same := len(files) == len(archived)
	for _, f := range files {
		was, ok := archived[f.rel]
		if !ok || !same {
			same = false
			break
		}
		now, err := contentOf(path, f)
		if err != nil {
			return nil, cannotArchive + firstLine(err.Error())
		}
		same = now == was
	}
	if !same {
		return nil, cannotArchive + "they changed before removal"
	}
	return read, ""
}

var errArchiveLost = errors.New("the archive is gone or changed")

// sameArchive fails unless the file at archive is still the one that was read
// or written.
// The comparison can take a while, and the archive is the only other copy.
func sameArchive(archive string, read fs.FileInfo) error {
	if archive == "" {
		return nil
	}
	now, err := os.Lstat(archive)
	if err != nil {
		return fmt.Errorf("%w: %w", errArchiveLost, err)
	}
	if !sameVersion(now, read) {
		return fmt.Errorf("%w: %s", errArchiveLost, archive)
	}
	return nil
}

// fileContent is what an archive must hold of one file.
type fileContent struct {
	mode fs.FileMode
	link string
	sum  [sha256.Size]byte
}

// contentOf reads the listed file f of the worktree at root.
func contentOf(root string, f ignoredFile) (fileContent, error) {
	path := filepath.Join(root, filepath.FromSlash(f.rel))
	c := fileContent{mode: f.info.Mode()}
	if c.mode.IsDir() {
		return c, nil
	}
	if !c.mode.IsRegular() {
		var err error
		c.link, err = os.Readlink(path)
		return c, err
	}
	in, err := openListed(path, f.info)
	if err != nil {
		return c, err
	}
	defer in.Close()
	c.sum, err = sum(in)
	return c, err
}

// readArchive reads the whole archive, so a cut or damaged one is an error. read
// is the file as it was before the first byte.
func readArchive(path string) (files map[string]fileContent, read fs.FileInfo, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	if read, err = f.Stat(); err != nil {
		return nil, nil, err
	}
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, nil, err
	}
	files = map[string]fileContent{}
	for tr := tar.NewReader(gz); ; {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			_, err = io.Copy(io.Discard, gz) // to the end, where the checksum is
			return files, read, err
		}
		if err != nil {
			return nil, nil, err
		}
		c := fileContent{mode: h.FileInfo().Mode(), link: h.Linkname}
		if c.mode.IsRegular() {
			if c.sum, err = sum(tr); err != nil {
				return nil, nil, err
			}
		}
		files[strings.TrimSuffix(h.Name, "/")] = c
	}
}

func sum(r io.Reader) (total [sha256.Size]byte, err error) {
	h := sha256.New()
	_, err = io.Copy(h, r)
	h.Sum(total[:0])
	return total, err
}

func writeTarGz(w io.Writer, root string, files []ignoredFile) error {
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	for _, f := range files {
		if err := addToTar(tw, filepath.Join(root, filepath.FromSlash(f.rel)), f); err != nil {
			return err
		}
	}
	return errors.Join(tw.Close(), gz.Close())
}

func addToTar(tw *tar.Writer, path string, f ignoredFile) error {
	var link string
	if f.info.Mode()&fs.ModeSymlink != 0 {
		var err error
		if link, err = os.Readlink(path); err != nil {
			return err
		}
	}
	header, err := tar.FileInfoHeader(f.info, link)
	if err != nil {
		return err
	}
	header.Name = f.rel
	if f.info.IsDir() {
		header.Name += "/" // how tar names a folder
	}
	if err := tw.WriteHeader(header); err != nil || !f.info.Mode().IsRegular() {
		return err
	}
	in, err := openListed(path, f.info)
	if err != nil {
		return err
	}
	defer in.Close()
	// A file that changed size fails here or at Close, never cut short.
	_, err = io.Copy(tw, in)
	return err
}

// openListed opens the regular file that was listed at path, and fails when
// something else is there now, a link to another file included.
func openListed(path string, listed fs.FileInfo) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|openFlags, 0)
	if err != nil {
		return nil, err
	}
	opened, openedErr := f.Stat()
	now, nowErr := os.Lstat(path)
	if openedErr != nil || nowErr != nil || !now.Mode().IsRegular() ||
		!os.SameFile(opened, now) || !os.SameFile(opened, listed) {
		_ = f.Close()
		return nil, fmt.Errorf("%s is no longer the file that was listed", path)
	}
	return f, nil
}
