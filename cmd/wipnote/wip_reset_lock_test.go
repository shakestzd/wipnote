package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/workitem"
)

// The reset finds the item and then waits for the lock. What another process
// writes in between must stay.
func TestWipResetKeepsNoteWrittenAfterScan(t *testing.T) {
	store := wipResetFixture(t)
	path := filepath.Join(store, "features", "feat-dead1.html")
	without, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	p, err := workitem.Open(store, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if _, err := p.Features.Update("feat-dead1", func(n *models.Node) error {
		return n.AppendProgressNote(models.ProgressNote{Kind: "state", Text: "tested", Time: time.Now()})
	}); err != nil {
		t.Fatal(err)
	}
	with, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, without, 0o600); err != nil {
		t.Fatal(err)
	}

	release, err := workitem.LockFeatureForWrite(path)
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- runWipReset(true, wipResetScope{Dead: true}) }()
	time.Sleep(300 * time.Millisecond) // the scan is over, and the reset waits
	err = os.WriteFile(path, with, 0o600)
	release()
	if err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	node, err := htmlparse.ParseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	notes, err := node.ProgressNotes()
	if err != nil || len(notes) != 1 || node.Status != models.StatusTodo {
		t.Errorf("status %s, notes %v, %v, want a reset item with its note", node.Status, notes, err)
	}
}

func TestWipResetSkipsItemFinishedAfterScan(t *testing.T) {
	store := wipResetFixture(t)
	p, err := workitem.Open(store, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	path := filepath.Join(store, "features", "feat-dead1.html")
	open, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Features.Complete("feat-dead1"); err != nil {
		t.Fatal(err)
	}
	done, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, open, 0o600); err != nil {
		t.Fatal(err)
	}
	release, err := workitem.LockFeatureForWrite(path)
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- runWipReset(true, wipResetScope{Dead: true}) }()
	time.Sleep(300 * time.Millisecond)
	err = os.WriteFile(path, done, 0o600)
	release()
	if err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if got := wipResetStatuses(t, store)["feat-dead1"]; got != models.StatusDone {
		t.Errorf("status = %s, want the done item left alone", got)
	}
}

func TestWipResetReturnsWriteErrors(t *testing.T) {
	store := wipResetFixture(t)
	lock := filepath.Join(store, "features", "feat-dead1.html.lock")
	_ = os.Remove(lock)
	if err := os.Mkdir(lock, 0o755); err != nil {
		t.Fatal(err)
	}
	err := runWipReset(true, wipResetScope{Dead: true})
	if err == nil || !strings.Contains(err.Error(), "feat-dead1") {
		t.Errorf("err = %v, want the failed item", err)
	}
	if got := wipResetStatuses(t, store)["bug-dead2"]; got != models.StatusTodo {
		t.Errorf("bug-dead2 = %s, want the other item reset", got)
	}
}

// Older items have ids with no known prefix, so the item type picks the folder.
func TestWipResetHandlesOldIDs(t *testing.T) {
	store := wipResetFixture(t)
	writeWipResetNode(t, store, "bug", "old-item-7", "Old item", "")
	if err := runWipReset(true, wipResetScope{Orphaned: true}); err != nil {
		t.Fatal(err)
	}
	node, err := htmlparse.ParseFile(filepath.Join(store, "bugs", "old-item-7.html"))
	if err != nil || node.Status != models.StatusTodo {
		t.Errorf("node = %+v, %v, want status todo", node, err)
	}
}
