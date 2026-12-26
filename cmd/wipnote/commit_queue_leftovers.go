package main

import (
	"fmt"
	"io"

	"github.com/shakestzd/wipnote/internal/commitqueue"
)

// commit_queue_leftovers.go names the store files a flush had no intent for, so
// that they are not passed over in silence (bug-9967732a).

// maxUncommittedShown bounds the file names one flush prints.
const maxUncommittedShown = 10

// uncommittedStoreFiles lists the store files under repoRoot that differ from
// HEAD and that covered does not name. A file git ignores is not listed: in a
// repo that ignores the store, that would be all of it.
func uncommittedStoreFiles(repoRoot string, covered []string) ([]string, error) {
	dirty, err := dirtyStoreFiles(repoRoot)
	if err != nil {
		return nil, err
	}
	skip := make(map[string]bool, len(covered))
	for _, rel := range covered {
		skip[commitqueue.NormalizeRelPath(rel)] = true
	}
	var files []string
	for _, rel := range dirty {
		if !skip[rel] {
			files = append(files, rel)
		}
	}
	return files, nil
}

// printUncommittedStoreFiles names the store files a flush leaves uncommitted
// because no intent, queued or dead-lettered, covers them. It only reports:
// they may belong to another work item or session, so committing them is the
// operator's decision. A git error is reported too, since silence here would
// read as "nothing left".
func printUncommittedStoreFiles(w io.Writer, ob *commitqueue.Outbox, repoRoot string) {
	if !isGitRepo(repoRoot) {
		return
	}
	pending, _ := ob.Pending()
	dead, _ := ob.DeadLettered()
	var covered []string
	for _, i := range append(pending, dead...) {
		covered = append(covered, i.RelPaths...)
	}
	files, err := uncommittedStoreFiles(repoRoot, covered)
	if err != nil {
		fmt.Fprintf(w, "  could not check for uncommitted store files: %v\n", err)
		return
	}
	if len(files) == 0 {
		return
	}
	fmt.Fprintf(w, "  not committed: %d .wipnote file(s) changed with no commit intent queued\n", len(files))
	for i, f := range files {
		if i == maxUncommittedShown {
			fmt.Fprintf(w, "    ... and %d more\n", len(files)-i)
			break
		}
		fmt.Fprintf(w, "    %s\n", f)
	}
	fmt.Fprintln(w, "  review them with `wipnote sync --dry-run`, then commit them all with `wipnote sync`")
}
