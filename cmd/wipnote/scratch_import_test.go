package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/scratch"
)

// importEnv is a project whose harness temp root is a test folder.
type importEnv struct {
	*scratchEnv
	temp string // <CLAUDE_CODE_TMPDIR>/claude-<uid>
}

func newImportEnv(t *testing.T) *importEnv {
	e := newScratchEnv(t)
	root := filepath.Join(filepath.Dir(e.root), "tmproot")
	t.Setenv("CLAUDE_CODE_TMPDIR", root)
	return &importEnv{scratchEnv: e, temp: filepath.Join(root, "claude-"+strconv.Itoa(os.Getuid()))}
}

// know records a session in the store's sessions folder, in either form.
func (e *importEnv) know(session string, asFile bool) {
	e.t.Helper()
	path := filepath.Join(e.store, "sessions", session)
	if asFile {
		writeAged(e.t, path+".html", "<html></html>", 0)
		return
	}
	if err := os.MkdirAll(path, 0o755); err != nil {
		e.t.Fatal(err)
	}
}

// harnessFile puts a file in the scratchpad the harness would use for a
// session that ran in dir.
func (e *importEnv) harnessFile(dir, session, rel, content string) {
	e.t.Helper()
	writeAged(e.t, filepath.Join(e.temp, paths.EncodeProjectPath(dir), session, "scratchpad", rel), content, time.Hour)
}

func TestScratchImport(t *testing.T) {
	e := newImportEnv(t)
	worktreeDir := filepath.Join(e.root, ".claude", "worktrees", "x")
	e.know("sess-main", false)
	e.know("sess-tree", true)
	e.know("sess-gone", true)
	e.harnessFile(e.root, "sess-main", "plan.md", "plan\n")
	e.harnessFile(e.root, "sess-main", "probe.py", "print()\n")
	e.harnessFile(e.root, "sess-main", "key.md", "export DB_PASSWORD=hunter2hunter2\n")
	e.harnessFile(worktreeDir, "sess-tree", "notes.md", "notes\n")
	e.harnessFile(e.root, "sess-stranger", "stranger.md", "no\n")
	e.harnessFile(e.root+"le", "sess-gone", "other-project.md", "no\n")

	out := e.mustRun("import", "--dry-run")
	wantAll(t, out, "plan.md", "notes.md", "Would save 2")
	if _, err := os.Stat(filepath.Join(e.store, "scratch")); !os.IsNotExist(err) {
		t.Errorf("dry run wrote to the store: %v", err)
	}
	if _, err := os.Stat(filepath.Join(e.store, ".gitignore")); !os.IsNotExist(err) {
		t.Errorf("dry run wrote an ignore file: %v", err)
	}

	out = e.mustRun("import")
	wantAll(t, out, "sess-main: saved 1, skipped 2", "sess-tree: saved 1, skipped 0", "Saved 2", "sess-gone")
	wantNone(t, out, "stranger", "other-project")
	if !e.hasCopy("sess-main", "plan.md") || !e.hasCopy("sess-tree", "notes.md") || e.hasCopy("sess-main", "key.md") {
		t.Error("import must save the two drafts and not the secret")
	}
	if raw, _ := os.ReadFile(filepath.Join(e.store, ".gitignore")); !strings.Contains(string(raw), "scratch/") {
		t.Error("the store must ignore scratch/ before a draft lands in it")
	}
	m, err := scratch.Load(e.store, "sess-main")
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := m.Find("plan.md"); len(r.WorkItems) != 0 {
		t.Errorf("work items = %v, want none for an import", r.WorkItems)
	}
	wantAll(t, e.mustRun("import"), "Saved 0")
}

func TestScratchImport_UsesTheRecordedScratchpad(t *testing.T) {
	e := newImportEnv(t)
	e.write("sess-a", "one.md", "one\n", time.Hour)
	e.capture("sess-a", "")
	e.write("sess-a", "two.md", "two\n", time.Hour)
	wantAll(t, e.mustRun("import"), "sess-a: saved 1", "two.md")
}

func TestScratchImport_NoScratchpadFolder(t *testing.T) {
	e := newImportEnv(t)
	e.know("sess-a", true)
	wantAll(t, e.mustRun("import"), "No scratchpad", e.temp, "Nothing was written", "sess-a")
	if _, err := os.Stat(filepath.Join(e.store, "scratch")); !os.IsNotExist(err) {
		t.Errorf("import wrote to the store: %v", err)
	}
}

func TestScratchImport_ProjectFlag(t *testing.T) {
	e := newImportEnv(t)
	e.know("sess-a", true)
	e.harnessFile(e.root, "sess-a", "plan.md", "plan\n")
	projectDirFlag = ""
	elsewhere := t.TempDir()
	isolateProjectDir(t, elsewhere)
	wantAll(t, e.mustRun("import", "--project", e.root), "Saved 1")
	if _, err := e.run("import", "--project", elsewhere); err == nil {
		t.Error("a folder with no store must be an error")
	}
}
