package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/internal/commitqueue"
)

// dropHeldIntents removes the queued project commits that the app store makes
// needless: it holds each of their files with the same content,
// and its own repository commits them. Every other queued commit stays, and a
// queued store commit that stays is printed with its checkout.
func dropHeldIntents(w io.Writer, p storeMovePlan) {
	// Each checkout keeps its own queue.
	for _, top := range projectCheckouts(p.code) {
		dropped, kept, err := dropHeldIntentsOf(top, p)
		if err != nil {
			fmt.Fprintf(w, "  could not read the queued store commits of %s: %v\n", top, err)
			continue
		}
		if dropped > 0 {
			fmt.Fprintf(w, "  dropped %d queued store commit(s) of %s\n", dropped, top)
		}
		for _, i := range kept {
			fmt.Fprintf(w, "  still queued in %s, because wipnote did not find its version in the app store: %s\n", top, strings.Join(i.RelPaths, ", "))
		}
	}
}

func dropHeldIntentsOf(top string, p storeMovePlan) (dropped int, kept []commitqueue.Intent, err error) {
	outbox, err := openCommitOutbox(top)
	if err != nil {
		return 0, nil, err
	}
	drop := func(commitqueue.Intent) error { return nil }
	res, err := outbox.FlushMatching(drop, commitqueue.MaxAttempts, func(i commitqueue.Intent) bool {
		files, inside := intentStoreFiles(i, top, p.rel)
		if !inside {
			return false
		}
		// A writer saves its file before it queues the commit, so a look at the
		// folders after the queue was read sees every queued file.
		folders, skipped := oldStoreFolders(top, p.rel, p.src)
		if len(skipped) > 0 { // one of them can hold another version
			kept = append(kept, i)
			return false
		}
		for _, f := range files {
			if !holdsVersion(folders, f, p.storeDir()) {
				kept = append(kept, i)
				return false
			}
		}
		return true
	})
	return res.Committed, kept, err
}

// holdsVersion reports whether the store in storeDir holds the checkout's
// version of the store file rel. Each old folder that has the file must agree,
// because any of them can hold the version that the commit was queued for. A
// file that no folder has gives nothing to compare, so the answer is no: it can
// be deleted, but a folder can also be out of reach.
func holdsVersion(folders []string, rel, storeDir string) bool {
	in, found := filepath.Join(storeDir, rel), false
	if _, err := os.Stat(in); err != nil {
		return false
	}
	for _, folder := range folders {
		old := filepath.Join(folder, rel)
		if _, err := os.Lstat(old); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if same, err := sameContent(old, in); err != nil || !same {
			return false
		}
		found = true
	}
	return found
}

// intentStoreFiles is the intent's files relative to the store folder rel. It
// reports false for an intent of another checkout than top, or one that names
// a path outside the store.
func intentStoreFiles(i commitqueue.Intent, top, rel string) ([]string, bool) {
	if !sameFolder(i.RepoRoot, top) {
		return nil, false
	}
	var files []string
	for _, p := range i.RelPaths {
		below, err := filepath.Rel(rel, filepath.FromSlash(p))
		if err != nil || !filepath.IsLocal(below) {
			return nil, false
		}
		files = append(files, below)
	}
	return files, len(files) > 0
}
