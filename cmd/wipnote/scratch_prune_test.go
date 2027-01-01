package main

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/graph"
	"github.com/shakestzd/wipnote/core/models"
)

const month = 31 * 24 * time.Hour

func (e *scratchEnv) hasCopy(session, rel string) bool {
	_, err := os.Stat(e.copyPath(session, rel))
	return err == nil
}

func (e *scratchEnv) itemPath(id string) string {
	return filepath.Join(e.store, "features", id+".html")
}

// pruneCases saves one draft for each state an item can be in, and returns
// whether prune must keep it.
func pruneCases(e *scratchEnv) map[string]bool {
	old := time.Now().Add(-month)
	done := e.item(1, models.StatusDone, old)
	recent := e.item(2, models.StatusDone, time.Now())
	reopened := e.item(3, models.StatusInProgress, old)
	undated := e.item(4, models.StatusDone, old)
	stripUpdated(e.t, e.itemPath(undated))
	archived := e.item(5, models.StatusDone, old)
	e.archive(archived)

	keep := map[string]bool{}
	for name, c := range map[string]struct {
		item string
		keep bool
	}{
		"done": {done, false}, "recent": {recent, true}, "reopened": {reopened, true},
		"undated": {undated, true}, "archived": {archived, false}, "deleted": {done[:5] + "ffffffff", true},
	} {
		e.write("sess-"+name, "d.md", name+"\n", 2*month)
		e.capture("sess-"+name, c.item)
		keep["sess-"+name] = c.keep
	}
	return keep
}

// stripUpdated removes the one field prune reads as the completion date.
func stripUpdated(t *testing.T, path string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cut := regexp.MustCompile(`data-updated="[^"]*"`).ReplaceAll(raw, nil)
	if len(cut) == len(raw) {
		t.Fatal("the item file has no data-updated to remove")
	}
	if err := os.WriteFile(path, cut, 0o644); err != nil {
		t.Fatal(err)
	}
}

// archive moves an item file into the archive ledger.
func (e *scratchEnv) archive(id string) {
	e.t.Helper()
	candidates, _, err := collectArchiveCandidates(e.store, "features", time.Now().Add(-month/2))
	if err != nil {
		e.t.Fatal(err)
	}
	for _, c := range candidates {
		if c.id != id {
			continue
		}
		if err := appendToLedger(graph.ArchiveLedgerPath(e.store, "features"), []archiveCandidate{c}); err != nil {
			e.t.Fatal(err)
		}
		if err := os.Remove(c.filePath); err != nil {
			e.t.Fatal(err)
		}
		return
	}
	e.t.Fatalf("%s is no archive candidate", id)
}

func TestScratchPrune_ItemStates(t *testing.T) {
	e := newScratchEnv(t)
	if err := os.MkdirAll(filepath.Join(e.store, "archive"), 0o755); err != nil {
		t.Fatal(err)
	}
	keep := pruneCases(e)

	out := e.mustRun("prune", "--dry-run")
	wantAll(t, out, "Would remove 2", e.copyPath("sess-done", "d.md"), e.copyPath("sess-archived", "d.md"))
	for session := range keep {
		if !e.hasCopy(session, "d.md") {
			t.Errorf("dry run removed the draft of %s", session)
		}
	}

	wantAll(t, e.mustRun("prune"), "Removed 2")
	for session, want := range keep {
		if got := e.hasCopy(session, "d.md"); got != want {
			t.Errorf("%s: draft kept = %v, want %v", session, got, want)
		}
	}
	wantAll(t, e.mustRun("prune"), "No saved drafts to remove")
}

func TestScratchPrune_KeptFileStays(t *testing.T) {
	e := newScratchEnv(t)
	path := e.write("sess-a", "probe.py", "print()\n", 2*month)
	e.capture("sess-a", "")
	e.mustRun("keep", path)
	e.mustRun("prune")
	if !e.hasCopy("sess-a", "probe.py") {
		t.Error("prune removed a pinned file")
	}
}

func TestCleanup_RunsScratchPrune(t *testing.T) {
	e := newScratchEnv(t)
	e.write("sess-a", "old.md", "old\n", 2*month)
	e.capture("sess-a", "")
	run := func(args ...string) error {
		cmd := cleanupCmd()
		cmd.SilenceUsage, cmd.SilenceErrors = true, true
		cmd.SetOut(io.Discard)
		cmd.SetArgs(args)
		return cmd.Execute()
	}
	if err := run("--dry-run"); err != nil || !e.hasCopy("sess-a", "old.md") {
		t.Errorf("cleanup --dry-run: %v, or it removed the draft", err)
	}
	if err := run("orphan-sesions"); err == nil || !e.hasCopy("sess-a", "old.md") {
		t.Errorf("a misspelled subcommand must fail and remove nothing: %v", err)
	}
	if err := run(); err != nil || e.hasCopy("sess-a", "old.md") {
		t.Errorf("cleanup: %v, or it kept the draft", err)
	}
}
