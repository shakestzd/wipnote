package hooks

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func savedDraft(t *testing.T, dir, text string) (file string) {
	t.Helper()
	file, err := SaveDraft(dir, "old", text)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func TestSaveDraft_IsPrivate(t *testing.T) {
	dir := usageTestProject(t)
	const text = "second\nline 'two' $HOME"
	file := savedDraft(t, dir, text)
	fi, err := os.Stat(filepath.Join(dir, ".wipnote", "sessions", "old", file))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("stat = %v, %v, want mode 0600", fi, err)
	}
	if got, err := ClaimDraft(dir, "old", file); err != nil || got != text {
		t.Errorf("claimed %q, %v", got, err)
	}
}

func TestClaimDraft_OnlyOneSessionGetsIt(t *testing.T) {
	dir := usageTestProject(t)
	file := savedDraft(t, dir, "next task")
	other := savedDraft(t, dir, "of another launch")
	var wg sync.WaitGroup
	got := make([]string, 8)
	for i := range got {
		wg.Add(1)
		go func() { defer wg.Done(); got[i], _ = ClaimDraft(dir, "old", file) }()
	}
	wg.Wait()
	n := 0
	for _, text := range got {
		if text == "next task" {
			n++
		} else if text != "" {
			t.Errorf("claimed %q", text)
		}
	}
	if n != 1 {
		t.Fatalf("%d claims got the text, want 1", n)
	}
	if text, err := ClaimDraft(dir, "old", other); err != nil || text != "of another launch" {
		t.Errorf("the other launch's draft = %q, %v", text, err)
	}
}

func TestDraft_TouchesOnlyADraftFile(t *testing.T) {
	dir := usageTestProject(t)
	savedDraft(t, dir, "next task")
	for _, name := range []string{"handoff.md", "draft-notes.md"} {
		if err := writeSessionFile(dir, "old", name, []byte("brief")); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{"", "handoff.md", "draft-notes.md", "../old/handoff.md", "draft-prompt.x/../handoff.md", "draft-prompt."} {
		if _, err := ClaimDraft(dir, "old", bad); err == nil {
			t.Errorf("ClaimDraft(%q) was accepted", bad)
		}
		if err := DropDraft(dir, "old", bad, false); err == nil {
			t.Errorf("DropDraft(%q) was accepted", bad)
		}
	}
	m, _ := filepath.Glob(filepath.Join(dir, ".wipnote", "sessions", "old", "*.md"))
	if len(m) < 3 {
		t.Errorf("files left = %q", m)
	}
	if _, err := ClaimDraft(dir, "../old", "draft-prompt.x.md"); err == nil {
		t.Error("a bad session id was accepted")
	}
}
