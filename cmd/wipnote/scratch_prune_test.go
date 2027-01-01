package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/workitem"
)

const day = 24 * time.Hour

// finish completes the item and dates its data-updated days ago; "" days
// removes the attribute.
func (f *scratchFixture) finish(id string, updated string) {
	f.t.Helper()
	p, err := workitem.Open(f.dir, "wipnote-cli")
	if err != nil {
		f.t.Fatal(err)
	}
	defer p.Close()
	if _, err := p.Features.Complete(id); err != nil {
		f.t.Fatal(err)
	}
	path := workitem.NodePath(f.dir, id)
	data, err := os.ReadFile(path)
	if err != nil {
		f.t.Fatal(err)
	}
	attr := ""
	if updated != "" {
		attr = `data-updated="` + updated + `"`
	}
	data = regexp.MustCompile(`data-updated="[^"]*"`).ReplaceAll(data, []byte(attr))
	if err := os.WriteFile(path, data, 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func ago(days int) string { return time.Now().UTC().AddDate(0, 0, -days).Format(time.RFC3339) }

func (f *scratchFixture) hasCopy(session, rel string) bool {
	_, err := os.Stat(filepath.Join(f.dir, "scratch", session, "files", rel))
	return err == nil
}

// seedPrune saves one draft per case, each in its own session, and returns
// the sessions whose draft must go.
func (f *scratchFixture) seedPrune() (gone, kept []string) {
	f.t.Helper()
	save := func(session, item string) {
		f.write(session, "d.md", session, time.Hour)
		f.capture(session, item)
	}
	old := f.seedItem("done long ago")
	save("s-done-old", old.ID)
	f.finish(old.ID, ago(31))
	recent := f.seedItem("done lately")
	save("s-done-new", recent.ID)
	f.finish(recent.ID, ago(29))
	undated := f.seedItem("done with no date")
	save("s-undated", undated.ID)
	f.finish(undated.ID, "")
	open := f.seedItem("open")
	save("s-open", open.ID)
	reopened := f.seedItem("reopened")
	save("s-reopened", reopened.ID)
	f.finish(reopened.ID, ago(60))
	f.reopen(reopened.ID)
	save("s-unknown", testItemID(7))
	f.write("s-no-item", "d.md", "s-no-item", 31*day)
	f.capture("s-no-item", "")
	return []string{"s-done-old", "s-no-item"}, []string{"s-done-new", "s-undated", "s-open", "s-reopened", "s-unknown"}
}

func (f *scratchFixture) reopen(id string) {
	f.t.Helper()
	p, err := workitem.Open(f.dir, "wipnote-cli")
	if err != nil {
		f.t.Fatal(err)
	}
	defer p.Close()
	if _, err := p.Features.Start(id); err != nil {
		f.t.Fatal(err)
	}
}

func (f *scratchFixture) checkPruned(gone, kept []string) {
	f.t.Helper()
	for _, s := range gone {
		if f.hasCopy(s, "d.md") {
			f.t.Errorf("%s: the draft stayed", s)
		}
	}
	for _, s := range kept {
		if !f.hasCopy(s, "d.md") {
			f.t.Errorf("%s: the draft was removed", s)
		}
	}
}

func TestScratchPrune(t *testing.T) {
	f := newScratchFixture(t)
	gone, kept := f.seedPrune()

	out := f.mustRun("prune", "--dry-run")
	f.checkPruned(nil, append(kept, gone...))
	for _, s := range gone {
		if !strings.Contains(out, s) {
			t.Errorf("dry run does not list %s:\n%s", s, out)
		}
	}
	if !strings.Contains(out, "Would remove 2") {
		t.Errorf("dry run printed:\n%s", out)
	}

	if out := f.mustRun("prune"); !strings.Contains(out, "Removed 2") {
		t.Errorf("prune printed:\n%s", out)
	}
	f.checkPruned(gone, kept)
	if out := f.mustRun("list", "--session", "s-done-old"); !strings.Contains(out, "expired") {
		t.Errorf("list does not show the expired row:\n%s", out)
	}
	if out := f.mustRun("prune"); !strings.Contains(out, "No saved drafts to remove") {
		t.Errorf("second prune printed:\n%s", out)
	}
}

// An archived item has no file of its own; its date comes from the ledger.
func TestScratchPrune_ArchivedItem(t *testing.T) {
	f := newScratchFixture(t)
	item := f.seedItem("archived")
	f.write(scratchSessA, "d.md", "x\n", time.Hour)
	f.capture(scratchSessA, item.ID)
	f.finish(item.ID, ago(40))
	captureStdout(t, func() {
		if _, err := archiveCollection(f.dir, "features", time.Now().AddDate(0, 0, -30), true); err != nil {
			t.Fatal(err)
		}
	})
	if workitem.NodePath(f.dir, item.ID) != "" {
		t.Fatal("the fixture did not archive the item")
	}
	f.mustRun("prune")
	f.checkPrunedCopy(scratchSessA, "d.md")
}

func (f *scratchFixture) checkPrunedCopy(session, rel string) {
	f.t.Helper()
	if f.hasCopy(session, rel) {
		f.t.Errorf("%s/%s stayed", session, rel)
	}
}

func TestCleanup_RunsScratchPrune(t *testing.T) {
	f := newScratchFixture(t)
	gone, kept := f.seedPrune()
	run := func(args ...string) (string, error) {
		cmd := cleanupCmd()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(args)
		err := cmd.Execute()
		return out.String(), err
	}
	if out, err := run("--dry-run"); err != nil || !strings.Contains(out, "Would remove 2") {
		t.Errorf("cleanup --dry-run = %v:\n%s", err, out)
	}
	if _, err := run("orphan-sesions"); err == nil { // a typo must not prune
		t.Error("want an error for an unknown subcommand")
	}
	f.checkPruned(nil, append(kept, gone...))
	if _, err := run(); err != nil {
		t.Fatal(err)
	}
	f.checkPruned(gone, kept)
}
