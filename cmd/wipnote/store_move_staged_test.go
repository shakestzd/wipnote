package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/paths"
)

// A store record has three versions: in HEAD, in the index and in the working
// tree. The untrack drops the index entry, so the staged version must reach
// the rescue folder first (feat-b153fe64; Codex review of PR 390).
func stagedThenEdited(t *testing.T, remove func(t *testing.T) string) {
	p := inRepoStoreProject(t)
	extGit(t, p.code, "stash", "-q")
	rel := ".wipnote/features/feat-55555555.html"
	write := func(mark string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(p.code, rel), []byte(featureRecord("feat-55555555", " data-status=\""+mark+"\"")), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("in-head")
	extGit(t, p.code, "add", rel)
	extGit(t, p.code, "commit", "-q", "-m", "record")
	write("staged-only")
	extGit(t, p.code, "add", rel)
	write("working-tree")
	out := remove(t)
	root := paths.ShadowRootFor(p.code)
	if got := mustRead(t, filepath.Join(root, ".wipnote", "features", "feat-55555555.html")); !strings.Contains(got, "working-tree") {
		t.Errorf("the app store does not hold the working tree version:\n%s", got)
	}
	kept, _ := filepath.Glob(filepath.Join(root, storeRescueDir, "*", "*-staged", "features", "feat-55555555.html"))
	if len(kept) != 1 || !strings.Contains(mustRead(t, kept[0]), "staged-only") {
		t.Errorf("the staged version is not in the rescue folder (%d file(s)):\n%s", len(kept), out)
	}
	if tracked := extGit(t, p.code, "ls-files", ".wipnote"); tracked != "" {
		t.Errorf("the project still tracks store files:\n%s", tracked)
	}
}

func TestStoreMove_UntrackKeepsAStagedVersion(t *testing.T) {
	stagedThenEdited(t, func(t *testing.T) string {
		out, err := runCLI(t, "store", "move", "--untrack")
		if err != nil {
			t.Fatalf("store move --untrack: %v\n%s", err, out)
		}
		return out
	})
}

func TestAutoMoveStore_LaunchKeepsAStagedVersion(t *testing.T) {
	stagedThenEdited(t, func(*testing.T) string {
		var out bytes.Buffer
		autoMoveStore(&out, true)
		return out.String()
	})
}

// A staged version that the working tree file also holds needs no rescue copy.
func TestAutoMoveStore_StagedVersionOnDiskIsNotRescued(t *testing.T) {
	p := inRepoStoreProject(t)
	extGit(t, p.code, "stash", "-q")
	rel := ".wipnote/features/feat-66666666.html"
	if err := os.WriteFile(filepath.Join(p.code, rel), []byte(featureRecord("feat-66666666", "")), 0o644); err != nil {
		t.Fatal(err)
	}
	extGit(t, p.code, "add", rel)
	var out bytes.Buffer
	autoMoveStore(&out, true)
	if kept, _ := filepath.Glob(filepath.Join(paths.ShadowRootFor(p.code), storeRescueDir, "*", "*-staged")); len(kept) > 0 {
		t.Errorf("a staged version that is on disk went to the rescue folder:\n%s", out.String())
	}
}

// A delegate run that started before the move records its end in the app
// store, and does not make the old folder again.
func TestDelegationLedger_RunThatEndsAfterTheMoveIsClosed(t *testing.T) {
	p := inRepoStoreProject(t)
	extGit(t, p.code, "stash", "-q")
	old := filepath.Join(p.code, ".wipnote")
	ledger := delegationledger.NewStore(old) // resolved before the move, as a running delegate command holds it
	row, err := ledger.Open(delegationledger.Record{Mode: delegationledger.ModeOneshot, Harness: "claude-print", Started: time.Now().Add(-time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	autoMoveStore(&out, true)
	if _, err := os.Stat(old); err == nil {
		t.Fatalf("setup: the launch kept the old folder:\n%s", out.String())
	}
	if open, ok := ledger.ReadOpen(); !ok || len(open.Interactive())+len(mustAll(t, ledger)) == 0 {
		t.Error("a read through the old path finds no row after the move")
	}
	if _, ok, _ := ledger.Get(row.ID); !ok {
		t.Error("Get through the old path does not find the row after the move")
	}
	if err := ledger.Close(row.ID, delegationledger.CloseInfo{Reason: delegationledger.EndStop}); err != nil {
		t.Fatalf("close after the move: %v", err)
	}
	moved := delegationledger.NewStore(filepath.Join(paths.ShadowRootFor(p.code), ".wipnote"))
	got, ok, err := moved.Get(row.ID)
	if err != nil || !ok || got.IsOpen() {
		t.Errorf("the app store's ledger does not hold the closed row: ok=%v open=%v err=%v", ok, got.IsOpen(), err)
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("the close made the old store folder again")
	}
	// A run that starts through the old path lands in the app store too.
	late, err := ledger.Open(delegationledger.Record{Mode: delegationledger.ModeOneshot, Harness: "claude-print"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := moved.Get(late.ID); !ok {
		t.Error("a run opened after the move is not in the app store's ledger")
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("the open made the old store folder again")
	}
}

func mustAll(t *testing.T, s *delegationledger.Store) []delegationledger.Record {
	t.Helper()
	recs, err := s.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

// A staged version is kept when the old folder is already gone from disk and
// only the index holds the store.
func TestAutoMoveStore_StagedVersionIsKeptWhenTheFolderIsGone(t *testing.T) {
	p := inRepoStoreProject(t)
	extGit(t, p.code, "stash", "-q")
	var out bytes.Buffer
	autoMoveStore(&out, false)
	rel := ".wipnote/features/feat-77777777.html"
	if err := os.WriteFile(filepath.Join(p.code, rel), []byte(featureRecord("feat-77777777", " data-status=\"staged-only\"")), 0o644); err != nil {
		t.Fatal(err)
	}
	extGit(t, p.code, "add", rel)
	if err := os.RemoveAll(filepath.Join(p.code, ".wipnote")); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	autoMoveStore(&out, true)
	kept, _ := filepath.Glob(filepath.Join(paths.ShadowRootFor(p.code), storeRescueDir, "*", "*-staged", "features", "feat-77777777.html"))
	if len(kept) != 1 || !strings.Contains(mustRead(t, kept[0]), "staged-only") {
		t.Errorf("the staged version is not in the rescue folder (%d file(s)):\n%s", len(kept), out.String())
	}
	if tracked := extGit(t, p.code, "ls-files", ".wipnote"); tracked != "" {
		t.Errorf("the project still tracks store files:\n%s", tracked)
	}
}
