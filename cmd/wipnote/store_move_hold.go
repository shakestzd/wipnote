package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Taking a moved store's old folder off the disk without losing a record
// (feat-b153fe64). A wipnote process that started before the move can still
// write to the old folder. A launch once deleted the folder whole, and with it
// every record written after the reconcile had listed the folder's files
// (PR 390 review, suspicion 9). Now the launch renames the folder aside in one
// step, so no process can add to it, accounts for each file, then deletes it.

// storeHoldPrefix starts the name of an old store folder that was renamed
// aside, beside where the folder was.
const storeHoldPrefix = ".wipnote-moving-"

// holdOldStore renames the old store folder src aside and returns the new
// path, or "" when src is gone or the rename failed.
func holdOldStore(src string) string {
	if _, err := os.Lstat(src); err != nil {
		return ""
	}
	hold, err := os.MkdirTemp(filepath.Dir(src), storeHoldPrefix)
	if err != nil {
		return ""
	}
	// MkdirTemp only picks a free name. Windows cannot rename onto a folder.
	if os.Remove(hold) != nil || os.Rename(src, hold) != nil {
		return ""
	}
	return hold
}

// settle records that the old file at path is kept as it is now.
func (r *oldStoreReconciler) settle(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	if r.settled == nil {
		r.settled = map[string][sha256.Size]byte{}
	}
	r.settled[path] = sha256.Sum256(data)
}

// accountHold copies into the app store each file of hold that it lacks, and
// rescues each file that differs and that reconcile did not settle. src is
// where hold was before the rename. It then deletes hold. On an error hold
// stays, and a later launch takes it in.
func (r *oldStoreReconciler) accountHold(hold, src string) error {
	files, err := storeMoveFiles(hold)
	if err != nil {
		return err
	}
	r.folders++
	label := fmt.Sprintf("%d-%s-late", r.folders, filepath.Base(filepath.Dir(src)))
	added, rescued := 0, 0
	for _, rel := range files {
		from := filepath.Join(hold, rel)
		copied, differs, err := copyOrCompare(from, filepath.Join(r.owner, ".wipnote", rel))
		if err != nil {
			return fmt.Errorf("store move: copy %s into the app store: %w; the old store's files wait in %s and a later launch takes them in", rel, err, hold)
		}
		if copied {
			added++
		}
		if !differs {
			continue
		}
		if data, rerr := os.ReadFile(from); rerr == nil && r.settled[filepath.Join(src, rel)] == sha256.Sum256(data) {
			continue
		}
		if err := r.rescueFile(from, filepath.Join(label, rel)); err != nil {
			return fmt.Errorf("store move: keep %s in the rescue folder: %w; the old store's files wait in %s and a later launch takes them in", rel, err, hold)
		}
		rescued++
	}
	r.report(src, added, rescued)
	if err := os.RemoveAll(hold); err != nil {
		fmt.Fprintf(r.w, "Could not delete all of %s (%v). The app store holds its records, so you can delete it.\n", hold, err)
	}
	return nil
}

// recoverHolds takes in the folders a stopped run left renamed aside beside
// src.
func (r *oldStoreReconciler) recoverHolds(src string) error {
	holds, _ := filepath.Glob(filepath.Join(filepath.Dir(src), storeHoldPrefix+"*"))
	for _, hold := range holds {
		if err := r.accountHold(hold, src); err != nil {
			return err
		}
	}
	return nil
}

// takeOldStoreFolder finishes the removal of the old store folder src. hold is
// where holdOldStore put it, or "" when the rename failed. Then the folder is
// deleted in place, as before, and a file written in that moment can be lost.
func (r *oldStoreReconciler) takeOldStoreFolder(src, hold string) error {
	if hold == "" {
		return deleteOldStoreFolder(r.w, src)
	}
	if err := r.accountHold(hold, src); err != nil {
		return err
	}
	if _, err := os.Lstat(src); err == nil {
		fmt.Fprintf(r.w, "A wipnote process started before the move wrote to %s again. wipnote no longer reads it. A later launch copies its files and deletes it.\n", src)
		return nil
	}
	fmt.Fprintf(r.w, "Deleted %s.\n", src)
	return nil
}

// untrackInRepoStore removes the tracked .wipnote/ files of the checkout at
// top in one commit limited to that path, then takes what is left of the
// folder. `git commit -- <path>` records the working tree's state of the path,
// so the folder leaves the working tree first. The caller has reconciled the
// folder with the app store. The commit runs no hook: it only deletes store
// files, and a project's commit checks have nothing to say about it.
func (r *oldStoreReconciler) untrackInRepoStore(top, rel string) error {
	src := filepath.Join(top, rel)
	n := len(trackedStoreFiles(top, rel))
	hold := holdOldStore(src)
	if n > 0 {
		// --no-verify skips only pre-commit and commit-msg. An empty hooks path
		// also keeps prepare-commit-msg and post-commit from running.
		out, err := storeMoveGitBatch(top,
			[]string{"rm", "-r", "-q", "-f", "--", rel},
			[]string{"-c", "core.hooksPath=" + os.DevNull, "commit", "-q", "--no-verify", "-m", untrackStoreMessage, "--", rel})
		if err != nil {
			return r.untrackFailed(top, rel, hold, err, out)
		}
		fmt.Fprintf(r.w, "Committed the removal of %d tracked wipnote store file(s) from %s.\n", n, top)
	}
	excludeStoreFolder(top, rel)
	return r.takeOldStoreFolder(src, hold)
}

// untrackFailed puts the index and the tracked store files back after a failed
// untrack commit, so no staged deletion rides on the user's next commit
// (PR 390 finding 4). It returns the error to report.
func (r *oldStoreReconciler) untrackFailed(top, rel, hold string, cause error, out []byte) error {
	src, why := filepath.Join(top, rel), strings.TrimSpace(string(out))
	if hold != "" && os.Rename(hold, src) != nil {
		// A process made the folder again in the meantime. git puts the tracked
		// files back below, and the rest of the old folder goes to the app store.
		if err := r.accountHold(hold, src); err != nil {
			fmt.Fprintf(r.w, "wipnote: %v\n", err)
		}
	}
	if _, err := storeMoveGitBatch(top, []string{"reset", "-q", "--", rel}, []string{"checkout", "--", rel}); err != nil {
		return fmt.Errorf("store move: untrack %s: %v: %s (the app store keeps a copy; `git reset -q -- %s && git checkout -- %s` puts the tracked files back)", src, cause, why, rel, rel)
	}
	return fmt.Errorf("store move: untrack %s: %v: %s (wipnote put the index and the tracked files back, and the app store keeps a copy)", src, cause, why)
}

// deleteOldStoreFolder deletes what is left of a moved store's old folder. The
// caller has reconciled the folder with the app store first.
func deleteOldStoreFolder(w io.Writer, src string) error {
	if _, err := os.Stat(src); err != nil {
		return nil
	}
	if err := os.RemoveAll(src); err != nil {
		// A wipnote process started before the move can still write files here.
		fmt.Fprintf(w, "Could not delete all of %s (%v). wipnote no longer reads it. A wipnote session started before the move still writes there. Exit that session, then delete the folder.\n", src, err)
		return nil
	}
	fmt.Fprintf(w, "Deleted %s.\n", src)
	return nil
}
