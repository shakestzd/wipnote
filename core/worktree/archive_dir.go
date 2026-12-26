package worktree

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// tempPrefix starts the name of an archive that is still being written.
const tempPrefix = ".tmp-"

// archivePlace is the folder an archive of the worktree at path goes to, or why
// none can be written there. It writes nothing, so a dry run can ask it.
func archivePlace(path, store string, linked []string) (string, error) {
	dir, err := archiveFolder(store, linked)
	if err != nil {
		return "", err
	}
	existing := dir
	info, err := os.Stat(existing)
	for errors.Is(err, fs.ErrNotExist) && existing != filepath.Dir(existing) {
		existing = filepath.Dir(existing)
		info, err = os.Stat(existing)
	}
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a folder", existing)
	}
	if err := writable(existing); err != nil {
		return "", fmt.Errorf("cannot write into %s: %w", existing, err)
	}
	if existing != dir {
		return dir, nil // makeArchiveFolder gives a new folder its own ignore rule
	}
	// Names of the same form as the real ones, since a rule can match by name.
	return dir, checkIgnored(dir, archiveName(path), tempPrefix+strconv.Itoa(int(rand.Uint32())))
}

// archiveFolder is store's folder for worktree archives. It is checked before
// anything is written: it must resolve under the store, and outside every
// linked worktree, since removing one would take the archive with it. The main
// checkout is not in linked: a store there is a supported layout, and
// checkIgnored guards it.
func archiveFolder(store string, linked []string) (string, error) {
	if store == "" {
		return "", errors.New("no wipnote store to archive into")
	}
	dir := filepath.Join(store, "archive", "worktrees")
	resolved, err := resolveNew(dir)
	if err != nil {
		return "", err
	}
	root, err := resolveNew(store)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(resolved, root+string(filepath.Separator)) {
		return "", fmt.Errorf("archive folder %s is not under the store %s", resolved, root)
	}
	for _, wt := range linked {
		if insideFolder(resolved, wt) {
			return "", fmt.Errorf("archive folder %s is inside the git worktree %s", resolved, wt)
		}
	}
	return dir, nil
}

// checkIgnored refuses files called names in dir unless the repo that holds
// dir, the project's own or an app-owned store's, ignores each: the store is
// committed, and ignored files can hold secrets.
func checkIgnored(dir string, names ...string) error {
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	if out, err := git(dir, "rev-parse", "--git-dir"); err != nil {
		if strings.Contains(out, "not a git repository") {
			return nil // nothing can commit it
		}
		return fmt.Errorf("cannot tell whether git ignores the archive folder %s: %w %s", dir, err, out)
	}
	for _, name := range names {
		if out, err := git(dir, "check-ignore", "-q", "--", filepath.Join(dir, name)); err != nil {
			return fmt.Errorf("git does not ignore the archive folder %s: %w %s", dir, err, out)
		}
	}
	return nil
}

// resolveNew resolves the links in a path that may not exist yet.
func resolveNew(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	rest := ""
	for {
		_, err := os.Lstat(path)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrNotExist) || path == filepath.Dir(path) {
			return "", err
		}
		rest = filepath.Join(filepath.Base(path), rest)
		path = filepath.Dir(path)
	}
	real, err := filepath.EvalSymlinks(path)
	return filepath.Join(real, rest), err
}

// insideFolder reports whether dir is root or inside it, by file identity.
func insideFolder(dir, root string) bool {
	rootInfo, err := os.Stat(root)
	if err != nil {
		return false // a folder that is gone holds nothing
	}
	for d := dir; ; d = filepath.Dir(d) {
		if fi, err := os.Stat(d); err == nil && os.SameFile(fi, rootInfo) {
			return true
		}
		if d == filepath.Dir(d) {
			return false
		}
	}
}

// makeArchiveFolder creates dir. A new one gets a .gitignore, because the
// store is committed and ignored files can hold secrets. An existing folder's
// files are left as they are.
func makeArchiveFolder(dir string) error {
	_, err := os.Lstat(dir)
	isNew := errors.Is(err, fs.ErrNotExist)
	if err := os.MkdirAll(dir, 0o700); err != nil || !isNew {
		return err
	}
	return writeStarIgnore(filepath.Join(dir, ".gitignore"))
}

// writeStarIgnore creates a .gitignore that ignores everything. A file already
// there is success: it is never overwritten or removed.
func writeStarIgnore(path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = f.WriteString("*\n")
	return errors.Join(err, f.Close())
}
