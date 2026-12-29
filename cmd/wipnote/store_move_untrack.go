package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/worktree"
)

// How `wipnote store move --untrack` takes the old store folder out of the
// way: it stages the removal from the git index and renames the folder. It
// deletes no store record and makes no commit in the project.

// renamedStoreMark goes between ".wipnote" and the time in a renamed folder.
const renamedStoreMark = ".moved-"

// untrackSteps plans --untrack for the checkout at top. Everything that can
// refuse does so here, before any step of the move runs.
func untrackSteps(w io.Writer, p storeMovePlan, top string) ([]storeMoveStep, error) {
	old := filepath.Join(top, p.rel)
	if err := staysInside(top, old); err != nil {
		return nil, err
	}
	var steps []storeMoveStep
	staged := false
	if p.inGit {
		step, err := indexStep(top, p.rel)
		if err != nil {
			return nil, err
		}
		if staged = step != nil; staged {
			steps = append(steps, *step)
		}
	}
	if _, err := os.Lstat(old); err == nil {
		steps = append(steps, storeMoveStep{
			what: fmt.Sprintf("rename %s to %s<time>", old, old+renamedStoreMark),
			do:   func() error { return renameOldStore(w, top, p, staged) },
		})
	}
	if len(steps) == 0 {
		steps = append(steps, storeMoveStep{what: top + " does not hold the old store folder, so --untrack has nothing to do there"})
	}
	return steps, nil
}

// indexStep takes the store at rel out of the index of the checkout at top.
// It is nil when the index holds none of it. git's own dry run decides whether
// the removal is safe: without -f, git refuses to drop a staged version that
// neither HEAD nor the file on disk holds.
func indexStep(top, rel string) (*storeMoveStep, error) {
	spec := ":(literal)" + filepath.ToSlash(rel)
	out, err := gitOut(top, "ls-files", "-t", "-z", "--", spec)
	if err != nil {
		return nil, fmt.Errorf("list the tracked store files of %s: %w", top, err)
	}
	tracked := strings.FieldsFunc(out, func(r rune) bool { return r == 0 })
	if len(tracked) == 0 {
		return nil, nil
	}
	for _, entry := range tracked {
		if strings.HasPrefix(entry, "S ") { // git rm would skip it and still take the others
			return nil, fmt.Errorf("the sparse checkout of %s leaves store files out; add them with `git sparse-checkout add %s` first", top, filepath.ToSlash(rel))
		}
	}
	refused := func(out []byte, err error) error {
		if err != nil {
			return fmt.Errorf("git left the index of %s as it is: %s (%w)", top, strings.TrimSpace(string(out)), err)
		}
		return nil
	}
	remove := []string{"rm", "-r", "-q", "--cached", "--", spec}
	// Without wipnote's own lock, which would leave a lock file behind.
	if err := refused(runGitWithLockRetry(top, slices.Insert(slices.Clone(remove), 1, "--dry-run")...)); err != nil {
		return nil, err
	}
	return &storeMoveStep{
		what: fmt.Sprintf("take %d file(s) under %s out of the git index of %s; the removal is staged, and you commit it", len(tracked), rel, top),
		do:   func() error { return refused(runGitMutationBatch(top, remove)) },
	}, nil
}

// renameOldStore gives the old store folder a name that wipnote does not read,
// and keeps that name out of git status.
func renameOldStore(w io.Writer, top string, p storeMovePlan, staged bool) error {
	rel := p.rel + renamedStoreMark + time.Now().UTC().Format("20060102T150405.000000000Z")
	to := filepath.Join(top, rel)
	if err := os.Rename(filepath.Join(top, p.rel), to); err != nil {
		note := ""
		if staged {
			note = "; its removal from the git index is staged"
		}
		return fmt.Errorf("the old store folder stays where it is: %w%s", err, note)
	}
	describeRenamedStore(w, to, p.storeDir())
	if !p.inGit {
		return nil
	}
	pattern := strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`).Replace(filepath.ToSlash(rel))
	if err := worktree.AddInfoExclude(top, "/"+pattern); err != nil {
		fmt.Fprintf(w, "  warning: git status will show it: %v\n", err)
	}
	return nil
}

// describeRenamedStore says where the old store folder is now, and names what
// only it can hold. Whether it can go is for the person to decide.
func describeRenamedStore(w io.Writer, folder, storeDir string) {
	fmt.Fprintf(w, "  It is now %s. wipnote no longer needs it for the records it copied. Look at it before you delete it.\n", folder)
	files, runtime, err := storeMoveFiles(folder)
	var differ, missing []string
	for _, rel := range append(files, runtime...) {
		same, cerr := sameContent(filepath.Join(folder, rel), filepath.Join(storeDir, rel))
		switch {
		case errors.Is(cerr, fs.ErrNotExist), errors.Is(cerr, errNotRegular):
			missing = append(missing, rel)
		case cerr != nil:
			err = cerr
		case !same:
			differ = append(differ, rel)
		}
	}
	if len(differ) > 0 {
		fmt.Fprintf(w, "  Differ from the app store's copy: %s\n", strings.Join(differ, ", "))
	}
	if len(missing) > 0 {
		fmt.Fprintf(w, "  Not copied: %s\n", strings.Join(missing, ", "))
	}
	if err != nil {
		fmt.Fprintf(w, "  warning: could not compare every file with the app store: %v\n", err)
	}
}

// oldStoreFolders lists the folders of the checkout at top that can hold
// records of the moved store: the one at rel and each folder --untrack
// renamed, the newest first. Anyone can make a link with such a name, so only
// a real folder inside the checkout counts. The one at rel may be a link out of
// it only when it is live, the store folder in use until now. The others are in
// skipped, with each folder that cannot be read.
func oldStoreFolders(top, rel, live string) (folders, skipped []string) {
	old := filepath.Join(top, rel)
	if _, err := os.Lstat(old); !errors.Is(err, fs.ErrNotExist) {
		if isDirPath(old) && (old == live || staysInside(top, old) == nil) {
			folders = append(folders, old)
		} else {
			skipped = append(skipped, old)
		}
	}
	entries, err := os.ReadDir(filepath.Dir(old)) // sorted by name, so by time
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		skipped = append(skipped, filepath.Dir(old))
	}
	for _, e := range slices.Backward(entries) {
		if !strings.HasPrefix(e.Name(), filepath.Base(old)+renamedStoreMark) {
			continue
		}
		path := filepath.Join(filepath.Dir(old), e.Name())
		if e.IsDir() && staysInside(top, path) == nil {
			folders = append(folders, path)
		} else {
			skipped = append(skipped, path)
		}
	}
	return folders, skipped
}

// staysInside is an error when a symbolic link takes path, or a folder between
// it and top, out of top. It compares the folders themselves, because one folder
// has many spellings on a file system that ignores case.
func staysInside(top, path string) error {
	realTop, err := filepath.EvalSymlinks(top)
	if err != nil {
		return err
	}
	for at := path; at != top; at = filepath.Dir(at) {
		if _, err := os.Lstat(at); errors.Is(err, fs.ErrNotExist) {
			continue // only the index holds it, so its parent decides
		}
		real, err := filepath.EvalSymlinks(at)
		if err != nil {
			return fmt.Errorf("follow %s: %w", at, err)
		}
		for dir := real; !sameFolder(dir, realTop); dir = filepath.Dir(dir) {
			if dir == filepath.Dir(dir) {
				return fmt.Errorf("%s leads out of %s to %s, so --untrack leaves it alone", at, top, real)
			}
		}
		return nil
	}
	return nil
}

// projectCheckout is the checkout of the project's own repository that a run
// acts on. From a linked worktree that is the worktree, because a change to
// the main checkout would land where the user is not working. A checkout of
// another repository (a submodule, a nested clone) is never touched. One
// notice names its store folder.
func projectCheckout(w io.Writer, p storeMovePlan) string {
	if !p.inGit {
		return p.code
	}
	top := checkoutTop(p.cwd)
	if top == p.code {
		return p.code
	}
	mine, merr := gitCommonDir(p.code)
	if theirs, terr := gitCommonDir(top); merr == nil && terr == nil && mine == theirs {
		return top
	}
	for dir := p.cwd; ; dir = filepath.Dir(dir) {
		if paths.HasStore(dir) {
			fmt.Fprintf(w, "%s belongs to another git repository than %s. wipnote did not move it and changes nothing there.\n", filepath.Join(dir, ".wipnote"), p.code)
			break
		}
		if dir == top || dir == filepath.Dir(dir) {
			break
		}
	}
	return p.code
}

// checkoutTop is the top of the git checkout that holds dir, or dir.
func checkoutTop(dir string) string {
	if top, err := gitOut(dir, "rev-parse", "--show-toplevel"); err == nil {
		return strings.TrimSpace(top)
	}
	return dir
}

// projectCheckouts lists every checkout of the repo at code: the main one and
// each linked worktree. It is only code when git cannot say.
func projectCheckouts(code string) []string {
	out, err := gitOut(code, "worktree", "list", "--porcelain")
	if err != nil {
		return []string{code}
	}
	var tops []string
	for _, line := range strings.Split(out, "\n") {
		if top, ok := strings.CutPrefix(line, "worktree "); ok && top != "" {
			tops = append(tops, top)
		}
	}
	return tops
}
