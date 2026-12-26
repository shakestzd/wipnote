package main

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/gitlink"
	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/worktree"
	"github.com/shakestzd/wipnote/internal/delegate/oneshot"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/delegate/session"
)

// finishedStatuses are the item statuses whose worktrees clean may remove.
var finishedStatuses = map[string]bool{"done": true, "completed": true, "archived": true, "abandoned": true}

// worktreeGuards reads the unfinished work items, the recorded branches and the
// folders of open delegate runs. It only reads: unlike delegate list, it closes
// no run. Any read failure is returned, so clean removes nothing it could not
// check.
func worktreeGuards(wipnoteDir string) (worktree.Guards, error) {
	items, err := unfinishedItems(wipnoteDir)
	if err != nil {
		return worktree.Guards{}, err
	}
	workers, err := workerDirs(wipnoteDir)
	if err != nil {
		return worktree.Guards{}, err
	}
	branches, err := branchItems(wipnoteDir)
	if err != nil {
		return worktree.Guards{}, err
	}
	return worktree.Guards{
		StoreDir:    wipnoteDir,
		ItemStatus:  func(id string) string { return items[id] },
		BranchItems: func(branch string) []string { return branches[branch] },
		WorkerHolding: func(path string) string {
			possible := ""
			for dir, name := range workers {
				switch within, known := dirWithin(dir, path); {
				case !known:
					possible = name
				case within:
					return name
				}
			}
			return possible
		},
	}, nil
}

// unfinishedItems maps each unfinished item id to its status. The track of an
// unfinished item is listed too: its worktree is where the item is worked.
// Unlike the WIP view's scan, a file that cannot be read or parsed, or whose
// id is not its file name, is an error.
func unfinishedItems(wipnoteDir string) (map[string]string, error) {
	unfinished := map[string]string{}
	for _, sub := range []string{"features", "bugs", "spikes"} {
		dir := filepath.Join(wipnoteDir, sub)
		there, err := paths.Present(dir)
		if err == nil && !there {
			continue
		}
		var entries []os.DirEntry
		if err == nil {
			entries, err = os.ReadDir(dir)
		}
		if err != nil {
			return nil, fmt.Errorf("read work items: %w", err)
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".html") {
				continue
			}
			path := filepath.Join(dir, entry.Name())
			node, err := htmlparse.ParseFile(path)
			if err != nil {
				return nil, fmt.Errorf("read work item %s: %w", path, err)
			}
			if node.ID == "" || node.ID != strings.TrimSuffix(entry.Name(), ".html") {
				return nil, fmt.Errorf("work item %s: its id %q is not its file name", path, node.ID)
			}
			if status := string(node.Status); !finishedStatuses[status] {
				unfinished[node.ID] = status
				if node.TrackID != "" && (unfinished[node.TrackID] == "" || status == "in-progress") {
					unfinished[node.TrackID] = status
				}
			}
		}
	}
	return unfinished, nil
}

// branchItems maps each branch the store records to its work items. Where git
// may hold no ids, only this record ties a worktree to its item.
func branchItems(wipnoteDir string) (map[string][]string, error) {
	there, err := paths.Present(filepath.Join(wipnoteDir, gitlink.FileName))
	if err == nil && !there {
		return nil, nil
	}
	var all []gitlink.Branch
	if err == nil {
		all, err = gitlink.Branches(filepath.Dir(wipnoteDir))
	}
	if err != nil {
		return nil, fmt.Errorf("read recorded branches: %w", err)
	}
	items := map[string][]string{}
	for _, b := range all {
		if b.Name == "" || b.ItemID == "" {
			return nil, fmt.Errorf("%s: a record lacks its branch or its item", gitlink.FileName)
		}
		items[b.Name] = append(items[b.Name], b.ItemID)
	}
	return items, nil
}

// workerDirs maps each folder an open delegate run works in to its worker.
func workerDirs(wipnoteDir string) (map[string]string, error) {
	recs, err := delegationledger.NewStore(wipnoteDir).ReadAllStrict()
	if err != nil {
		return nil, fmt.Errorf("read delegation ledger: %w", err)
	}
	store, err := runstore.New(filepath.Dir(wipnoteDir))
	if err != nil {
		return nil, err
	}
	dirs := map[string]string{}
	for _, r := range recs {
		if !r.IsOpen() {
			continue
		}
		name := r.Name
		if name == "" {
			name = r.ID
		}
		found, err := runDirs(store, r.ID)
		if err != nil {
			return nil, fmt.Errorf("cannot tell which worktree open run %s (%s) holds: %w", r.ID, name, err)
		}
		for _, dir := range found {
			dirs[dir] = name
		}
	}
	return dirs, nil
}

// runDirs is the folders the run folder records: session.json's, or for a
// one-shot run, which writes none, its job's.
func runDirs(store *runstore.Store, run string) ([]string, error) {
	rf, err := store.Run(run)
	if err != nil {
		return nil, err
	}
	info, err := session.ReadInfo(rf)
	if errors.Is(err, os.ErrNotExist) {
		return oneshot.JobDirs(rf)
	}
	if err != nil {
		return nil, err
	}
	dirs := slices.DeleteFunc([]string{info.Worktree, info.WorkDir, info.Cwd}, func(dir string) bool { return dir == "" })
	if len(dirs) == 0 {
		return nil, errors.New("the run records no folder")
	}
	cwd := cmp.Or(info.WorkDir, info.Cwd, info.Worktree)
	return append(dirs, oneshot.ArgvDirs(slices.Concat(info.Flags, info.Args), cwd)...), nil
}

// sameDir reports whether a and b are one existing folder.
func sameDir(a, b string) bool {
	aInfo, aErr := os.Stat(a)
	bInfo, bErr := os.Stat(b)
	return aErr == nil && bErr == nil && os.SameFile(aInfo, bInfo)
}

// dirWithin reports whether dir is root or inside it, comparing folders by
// file identity so another spelling of root matches. known is false when
// either path cannot be resolved; the caller then keeps the worktree.
func dirWithin(dir, root string) (within, known bool) {
	dir, dirErr := filepath.EvalSymlinks(dir)
	rootInfo, rootErr := os.Stat(root)
	if dirErr != nil || rootErr != nil {
		return false, false
	}
	for d := dir; ; d = filepath.Dir(d) {
		fi, err := os.Stat(d)
		if err != nil {
			return false, false
		}
		if os.SameFile(fi, rootInfo) {
			return true, true
		}
		if d == filepath.Dir(d) {
			return false, true
		}
	}
}
