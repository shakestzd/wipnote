package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/paths"
)

// importFixture points the temp root at the fixture and makes the store know
// the sessions.
func newImportFixture(t *testing.T, known ...string) *scratchFixture {
	t.Helper()
	f := newScratchFixture(t)
	t.Setenv("CLAUDE_CODE_TMPDIR", f.tmp)
	for _, id := range known {
		if err := os.MkdirAll(filepath.Join(f.dir, "sessions", id), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

// builtPad is the documented scratchpad path of a session that ran in folder.
func (f *scratchFixture) builtPad(folder, session string) string {
	return filepath.Join(f.tmp, fmt.Sprintf("claude-%d", os.Getuid()), paths.EncodeProjectPath(folder), session, "scratchpad")
}

func (f *scratchFixture) storeFiles() string {
	f.t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(f.dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		fmt.Fprintln(&b, p, info.Size(), info.ModTime().UnixNano())
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return b.String()
}

func TestScratchImport(t *testing.T) {
	f := newImportFixture(t, scratchSessA, scratchSessB, "sess-gone")
	writeAged(t, filepath.Join(f.builtPad(f.root, scratchSessA), "plan.md"), "plan\n", day)
	writeAged(t, filepath.Join(f.builtPad(f.root, scratchSessA), "run.sh"), "x\n", day)
	writeAged(t, filepath.Join(f.builtPad(f.root+"/.claude/worktrees/x", scratchSessB), "tree.md"), "tree\n", day)
	writeAged(t, filepath.Join(f.builtPad(f.root, "sess-foreign"), "foreign.md"), "no\n", day)

	before := f.storeFiles()
	out := f.mustRun("import", "--dry-run")
	for _, want := range []string{"plan.md", "tree.md", "Would save 2", "sess-gone"} {
		if !strings.Contains(out, want) {
			t.Errorf("dry run misses %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "foreign") {
		t.Errorf("dry run read an unknown session:\n%s", out)
	}
	if f.storeFiles() != before {
		t.Error("dry run changed the store")
	}

	out = f.mustRun("import")
	for _, want := range []string{scratchSessA + ": saved 1, skipped 1", scratchSessB + ": saved 1, skipped 0", "sess-gone", "Saved 2"} {
		if !strings.Contains(out, want) {
			t.Errorf("import misses %q:\n%s", want, out)
		}
	}
	if got := f.mustRun("show", scratchSessB, "tree.md"); got != "tree\n" {
		t.Errorf("imported copy = %q", got)
	}
	ignore, _ := os.ReadFile(filepath.Join(f.dir, ".gitignore"))
	if !strings.Contains(string(ignore), "scratch/") {
		t.Error("import saved drafts that git would track")
	}
	after := f.storeFiles()
	if out := f.mustRun("import"); !strings.Contains(out, "Saved 0") || f.storeFiles() != after {
		t.Errorf("second import saved something:\n%s", out)
	}
}

func TestScratchImport_NoScratchpadWritesNothing(t *testing.T) {
	f := newImportFixture(t, scratchSessA)
	before := f.storeFiles()
	out := f.mustRun("import")
	if !strings.Contains(out, scratchSessA) || !strings.Contains(out, "gone") || !strings.Contains(out, f.tmp) {
		t.Errorf("import does not report the missing scratchpad and where it looked:\n%s", out)
	}
	if f.storeFiles() != before {
		t.Error("import with no scratchpad changed the store")
	}
}

func TestScratchImport_ProjectFlag(t *testing.T) {
	f := newImportFixture(t, scratchSessA)
	writeAged(t, filepath.Join(f.builtPad(f.root, scratchSessA), "plan.md"), "plan\n", day)
	projectDirFlag = ""
	t.Chdir(t.TempDir())
	if out := f.mustRun("import", "--project", f.root); !strings.Contains(out, "Saved 1") {
		t.Errorf("import --project printed:\n%s", out)
	}
	if _, err := f.run("import", "--project", t.TempDir()); err == nil {
		t.Error("want an error for a folder with no store")
	}
}

// A worktree outside the project folder is one of its worktrees too.
func TestScratchImport_OutsideWorktree(t *testing.T) {
	f := newImportFixture(t, scratchSessA)
	tree := filepath.Join(filepath.Dir(f.tmp), "outside-tree")
	runGitBatchTest(t, f.root, "init", "-q", "-b", "main")
	runGitBatchTest(t, f.root, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "first")
	runGitBatchTest(t, f.root, "worktree", "add", "-q", "-b", "topic", tree)
	writeAged(t, filepath.Join(f.builtPad(tree, scratchSessA), "plan.md"), "plan\n", day)
	if out := f.mustRun("import"); !strings.Contains(out, "Saved 1") {
		t.Errorf("import missed a worktree outside the project:\n%s", out)
	}
}
