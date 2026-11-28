package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// storeRescueDir is the folder in a store's shadow root, beside .wipnote/,
// that keeps old-folder files the app store could not take.
const storeRescueDir = "rescued"

// oldStoreReconciler makes sure no file is lost when a moved store's old
// folder leaves a project (feat-b153fe64). The folder can hold more than the
// move copied: records tracked only on another branch, a linked worktree's
// own files, and files written after the copy.
type oldStoreReconciler struct {
	w       io.Writer
	owner   string // the moved store's shadow root
	rescue  string // this run's rescue folder, made on first use
	folders int    // old folders seen so far in this run
	// settled holds the content hash of each old file that differs from the
	// app store's copy and is already kept, by git history or the rescue folder.
	settled map[string][sha256.Size]byte
	// live is set while a process from before the move still writes to the
	// old folder. Then a differing file is left for a later launch.
	live bool
}

// reconcile accounts for every file of the old store folder src before the
// caller untracks or deletes it. gitTop is the checkout that holds src, or ""
// outside git. A file the app store lacks is copied in. A file it holds with
// other content is left to git history when HEAD has exactly that content,
// and is copied to the rescue folder otherwise. The app store's copy is never
// overwritten. On an error the caller must leave src and the index alone.
func (r *oldStoreReconciler) reconcile(gitTop, src string) error {
	r.folders++
	label := fmt.Sprintf("%d-%s", r.folders, filepath.Base(filepath.Dir(src)))
	if _, err := os.Stat(src); err != nil {
		// Only the index holds the store. Git history keeps what HEAD has, and
		// a staged version is in no commit.
		return r.keepStagedVersions(gitTop, src, label, storeFileCounts{})
	}
	files, err := storeMoveFiles(src)
	if err != nil {
		return err
	}
	var inHead map[string]bool
	var n storeFileCounts
	for _, rel := range files {
		from, to := filepath.Join(src, rel), filepath.Join(r.owner, ".wipnote", rel)
		state, err := copyOrCompare(from, to)
		if err != nil {
			return fmt.Errorf("store move: copy %s into the app store: %w; %s and the git index were left as they are", rel, err, src)
		}
		if n.count(state); state != storeFileDiffers || r.live {
			continue
		}
		if inHead == nil {
			inHead = unmodifiedTrackedFiles(gitTop, src)
		}
		if inHead[filepath.ToSlash(rel)] {
			r.settle(from)
			continue
		}
		if err := r.rescueFile(from, filepath.Join(label, rel)); err != nil {
			return fmt.Errorf("store move: keep %s in the rescue folder: %w; %s and the git index were left as they are", rel, err, src)
		}
		r.settle(from)
		n.rescued++
	}
	return r.keepStagedVersions(gitTop, src, label, n)
}

// keepStagedVersions ends a reconcile of src: it rescues the staged versions
// that no file holds, then reports n. A folder that a process still writes to
// is left for the launch that removes it.
func (r *oldStoreReconciler) keepStagedVersions(gitTop, src, label string, n storeFileCounts) error {
	if !r.live {
		var err error
		if n.staged, err = r.rescueStagedVersions(gitTop, src, label+"-staged"); err != nil {
			return fmt.Errorf("store move: keep a staged version in the rescue folder: %w; %s and the git index were left as they are", err, src)
		}
	}
	r.report(src, n)
	return nil
}

// storeFileState is what copyOrCompare found and did for one old file.
type storeFileState int

const (
	storeFileSame    storeFileState = iota // the app store holds the same bytes
	storeFileCopied                        // the app store lacked the file
	storeFileGrown                         // the app store's copy took the old file's tail
	storeFileDiffers                       // the two files differ and nothing changed
)

// storeFileCounts counts the old files of one folder by what happened to them.
type storeFileCounts struct{ added, grown, rescued, staged int }

func (n *storeFileCounts) count(s storeFileState) {
	switch s {
	case storeFileCopied:
		n.added++
	case storeFileGrown:
		n.grown++
	}
}

func (r *oldStoreReconciler) report(src string, n storeFileCounts) {
	if n.added > 0 {
		fmt.Fprintf(r.w, "Added %d file(s) from %s that the app store did not have.\n", n.added, src)
	}
	if n.grown > 0 {
		fmt.Fprintf(r.w, "Appended to %d file(s) in the app store what %s had gained since the copy.\n", n.grown, src)
	}
	if n.added+n.grown > 0 {
		if err := commitStoreFiles(r.owner, "Add records found in the project's old store folder"); err != nil {
			fmt.Fprintf(r.w, "warning: the files are copied but the store commit failed: %v\n", err)
		}
	}
	if n.rescued > 0 {
		fmt.Fprintf(r.w, "Kept %d file(s) from %s that differ from the app store's copies in %s. The app store's copies were not changed.\n", n.rescued, src, r.rescue)
	}
	if n.staged > 0 {
		fmt.Fprintf(r.w, "Kept the staged version of %d file(s) from %s in %s. No file on disk held it.\n", n.staged, src, r.rescue)
	}
}

// copyOrCompare copies from to to when to does not exist. When to holds the
// first bytes of from and nothing else, it appends the rest: a process from
// before the move appended to the old file after the copy, as the telemetry
// collector does with events.ndjson (PR 390 review, suspicion 9). An empty
// to is left alone, because every file starts with nothing. Otherwise it says
// whether the two files differ, and changes neither.
func copyOrCompare(from, to string) (storeFileState, error) {
	if copied, err := copyNewFile(from, to); err != nil || copied {
		return storeFileCopied, err
	}
	a, err := os.ReadFile(from)
	if err != nil {
		return storeFileSame, err
	}
	b, err := os.ReadFile(to)
	if err != nil {
		return storeFileSame, err
	}
	switch {
	case bytes.Equal(a, b):
		return storeFileSame, nil
	case len(b) == 0 || !bytes.HasPrefix(a, b):
		return storeFileDiffers, nil
	}
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return storeFileSame, err
	}
	if _, err := out.Write(a[len(b):]); err != nil {
		out.Close()
		return storeFileSame, err
	}
	return storeFileGrown, out.Close()
}

// rescueDir is this run's rescue folder, made on first use.
func (r *oldStoreReconciler) rescueDir() (string, error) {
	if r.rescue == "" {
		parent := filepath.Join(r.owner, storeRescueDir)
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return "", err
		}
		dir, err := os.MkdirTemp(parent, time.Now().UTC().Format("20060102T150405Z")+"-")
		if err != nil {
			return "", err
		}
		r.rescue = dir
	}
	return r.rescue, nil
}

// rescueFile copies from into this run's rescue folder at rel.
func (r *oldStoreReconciler) rescueFile(from, rel string) error {
	dir, err := r.rescueDir()
	if err != nil {
		return err
	}
	copied, err := copyNewFile(from, filepath.Join(dir, rel))
	if err == nil && !copied {
		err = fmt.Errorf("%s already exists", filepath.Join(dir, rel))
	}
	return err
}

// unmodifiedTrackedFiles is the set of files under src, relative to src with
// forward slashes, that git tracks in the checkout at top and whose working
// copy and index entry both match HEAD. It is empty outside git and whenever
// git cannot answer, so a file in doubt is rescued.
func unmodifiedTrackedFiles(top, src string) map[string]bool {
	set := map[string]bool{}
	rel, err := filepath.Rel(top, src)
	if top == "" || err != nil {
		return set
	}
	changed, err := storeMoveGit(top, "diff", "--name-only", "-z", "HEAD", "--", rel)
	if err != nil {
		return set
	}
	prefix := filepath.ToSlash(rel)
	for _, f := range trackedStoreFiles(top, rel) {
		if below, rerr := filepath.Rel(prefix, f); rerr == nil {
			set[path.Clean(filepath.ToSlash(below))] = true
		}
	}
	for _, f := range strings.FieldsFunc(string(changed), func(c rune) bool { return c == 0 }) {
		if below, rerr := filepath.Rel(prefix, f); rerr == nil {
			delete(set, path.Clean(filepath.ToSlash(below)))
		}
	}
	return set
}

// projectCheckouts lists the checkouts of the project's own repository that a
// run may take the old store out of. From a linked worktree that is only the
// worktree: a commit on the main checkout's branch would land where the user
// is not working (PR 390 finding 10). A launch in the main checkout removes
// its folder. A checkout of another repository (a submodule, a nested clone)
// is never touched. One notice names its store folder.
func projectCheckouts(w io.Writer, p storeMovePlan) []string {
	top := checkoutTop(p.cwd)
	if top == p.code {
		return []string{p.code}
	}
	mine, merr := storeMoveCommonDir(p.code)
	if theirs, terr := storeMoveCommonDir(top); merr == nil && terr == nil && mine == theirs {
		return []string{top}
	}
	if store := nearestStoreFolder(p.cwd, top, p.rel); store != "" {
		fmt.Fprintf(w, "%s belongs to another git repository than %s. wipnote did not move it: it made no commit there and deleted nothing.\n", store, p.code)
	}
	return []string{p.code}
}

// nearestStoreFolder is the first .wipnote folder from cwd up to top, else the
// folder at rel in top, else "".
func nearestStoreFolder(cwd, top, rel string) string {
	for dir := cwd; ; dir = filepath.Dir(dir) {
		if store := filepath.Join(dir, ".wipnote"); isDirPath(store) {
			return store
		}
		if dir == top || dir == filepath.Dir(dir) {
			break
		}
	}
	if store := filepath.Join(top, rel); isDirPath(store) {
		return store
	}
	return ""
}
