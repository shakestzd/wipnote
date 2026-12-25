package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/gitlink"
	"github.com/shakestzd/wipnote/core/worktree"
)

// A link that leads nowhere, such as one to an unmounted disk, hides live work.
func TestWorktreeCleanCmd_RefusesALinkThatLeadsNowhere(t *testing.T) {
	for _, rel := range []string{"features", "bugs", "spikes", delegationledger.FileName, gitlink.FileName} {
		t.Run(rel, func(t *testing.T) {
			root := guardRepo(t)
			wipnoteDir := filepath.Join(root, ".wipnote")
			guardItem(t, wipnoteDir, "feat-aaaaaaa2", "done")
			// A second marker, so the store stays one when features is the link.
			if err := os.MkdirAll(filepath.Join(wipnoteDir, "tracks"), 0o755); err != nil {
				t.Fatal(err)
			}
			link := filepath.Join(wipnoteDir, rel)
			if err := os.RemoveAll(link); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(root, "gone"), link); err != nil {
				t.Fatal(err)
			}
			if _, err := worktreeGuards(wipnoteDir); err == nil {
				t.Error("the guards read the link as absent data")
			}
			if _, _, err := runWorktreeCmd(worktreeCleanCmd(), "--yes"); err == nil {
				t.Error("clean ran, want a refusal")
			}
			if _, err := os.Stat(filepath.Join(root, "wt")); err != nil {
				t.Errorf("worktree removed: %v", err)
			}
		})
	}
}

// Where git may hold no ids, only the store ties the branch to its item.
func TestWorktreeCleanCmd_KeepsTheRecordedBranchOfAnUnfinishedItem(t *testing.T) {
	for status, kept := range map[string]bool{"in-progress": true, "done": false} {
		root := guardRepo(t)
		wipnoteDir := filepath.Join(root, ".wipnote")
		guardItem(t, wipnoteDir, "feat-aaaaaaa1", status)
		writeGuardFile(t, filepath.Join(wipnoteDir, gitlink.FileName), `[{"name":"scratch","item_id":"feat-aaaaaaa1"}]`)
		out, _, err := runWorktreeCmd(worktreeCleanCmd(), "--yes", "--json")
		if err != nil {
			t.Fatal(err)
		}
		var entries []worktree.Entry
		if err := json.Unmarshal([]byte(out), &entries); err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.Branch == "scratch" && e.WorkItem != "feat-aaaaaaa1" {
				t.Errorf("%s: work item = %q, want the recorded one", status, e.WorkItem)
			}
		}
		if _, err := os.Stat(filepath.Join(root, "wt")); (err == nil) != kept {
			t.Errorf("%s: worktree there = %v, want %v", status, err == nil, kept)
		}
	}
}

func TestWorktreeCleanCmd_RefusesABranchRecordItCannotRead(t *testing.T) {
	for _, body := range []string{"", "{", `[{"name":"scratch"}]`, `[{"item_id":"feat-aaaaaaa1"}]`} {
		root := guardRepo(t)
		writeGuardFile(t, filepath.Join(root, ".wipnote", gitlink.FileName), body)
		if _, _, err := runWorktreeCmd(worktreeCleanCmd(), "--yes"); err == nil {
			t.Errorf("record %q: clean ran, want a refusal", body)
		}
		if _, err := os.Stat(filepath.Join(root, "wt")); err != nil {
			t.Errorf("record %q: worktree removed: %v", body, err)
		}
	}
}
