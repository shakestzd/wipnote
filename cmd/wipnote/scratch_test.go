package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/scratch"
)

const (
	scratchSessA = "sess-aaaa"
	scratchSessB = "sess-bbbb"
)

// scratchFixture is a store and the scratchpads of its sessions.
type scratchFixture struct {
	t    *testing.T
	root string // the project
	dir  string // its .wipnote
	tmp  string // holds one scratchpad per session
}

func newScratchFixture(t *testing.T) *scratchFixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &scratchFixture{t: t, root: root, dir: filepath.Join(root, ".wipnote"), tmp: tmp}
	if err := os.MkdirAll(filepath.Join(f.dir, "features"), 0o755); err != nil {
		t.Fatal(err)
	}
	orig := projectDirFlag
	projectDirFlag = root
	t.Cleanup(func() { projectDirFlag = orig })
	return f
}

func testItemID(n int) string { return fmt.Sprintf("feat-%08x", n) }

func (f *scratchFixture) pad(session string) string {
	return filepath.Join(f.tmp, session, "scratchpad")
}

// write puts a file in the session's scratchpad, last changed age ago.
func (f *scratchFixture) write(session, rel, content string, age time.Duration) string {
	f.t.Helper()
	return writeAged(f.t, filepath.Join(f.pad(session), filepath.FromSlash(rel)), content, age)
}

func writeAged(t *testing.T, path, content string, age time.Duration) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	when := time.Now().Add(-age)
	if err := os.Chtimes(path, when, when); err != nil {
		t.Fatal(err)
	}
	return path
}

func (f *scratchFixture) capture(session, item string) {
	f.t.Helper()
	if _, err := scratch.Capture(scratch.Request{
		StoreDir: f.dir, SessionID: session, ScratchpadDir: f.pad(session), WorkItem: item,
	}); err != nil {
		f.t.Fatal(err)
	}
}

// run executes `wipnote scratch args...`.
func (f *scratchFixture) run(args ...string) (string, error) {
	f.t.Helper()
	cmd := scratchCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func (f *scratchFixture) mustRun(args ...string) string {
	f.t.Helper()
	out, err := f.run(args...)
	if err != nil {
		f.t.Fatalf("scratch %v: %v\n%s", args, err, out)
	}
	return out
}

// seed captures two sessions: A has an old draft for item 1 and a script, B
// has a new draft for item 2.
func (f *scratchFixture) seed() {
	f.write(scratchSessA, "old.md", "old body\n", 72*time.Hour)
	f.write(scratchSessA, "run.sh", "echo\n", 72*time.Hour)
	f.capture(scratchSessA, testItemID(1))
	f.write(scratchSessB, "notes/new.md", "new body\n", time.Hour)
	f.capture(scratchSessB, testItemID(2))
}

func TestScratchList_Project(t *testing.T) {
	f := newScratchFixture(t)
	f.seed()
	out := f.mustRun("list")
	newAt, oldAt := strings.Index(out, "notes/new.md"), strings.Index(out, "old.md")
	if newAt < 0 || oldAt < 0 || newAt > oldAt {
		t.Errorf("want new.md before old.md:\n%s", out)
	}
	_, unsaved, ok := strings.Cut(out, "Unsaved files")
	if !ok || !strings.Contains(strings.Join(strings.Fields(unsaved), " "), scratchSessA+" 1") || strings.Contains(unsaved, scratchSessB) {
		t.Errorf("want one unsaved file counted for %s only:\n%s", scratchSessA, out)
	}
}

func TestScratchList_WorkItem(t *testing.T) {
	f := newScratchFixture(t)
	f.seed()
	out := f.mustRun("list", "--work-item", testItemID(1))
	date := time.Now().Add(-72 * time.Hour).UTC().Format("2006-01-02")
	for _, want := range []string{scratchSessA, date, "9 B", filepath.Join(f.dir, "scratch", scratchSessA, "files", "old.md")} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "new.md") || strings.Contains(out, "run.sh") {
		t.Errorf("lists a draft of another item or an unsaved file:\n%s", out)
	}
	if out := f.mustRun("list", "--work-item", testItemID(9)); !strings.Contains(out, "No saved drafts") {
		t.Errorf("an item with no draft printed:\n%s", out)
	}
}

func TestScratchList_Session(t *testing.T) {
	f := newScratchFixture(t)
	f.seed()
	out := f.mustRun("list", "--session", scratchSessA)
	for _, want := range []string{"old.md", "run.sh", "not-authored"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "new.md") {
		t.Errorf("lists another session's draft:\n%s", out)
	}
	if _, err := f.run("list", "--session", "sess-none"); err == nil {
		t.Error("want an error for a session with no manifest")
	}
}

func TestScratchShow(t *testing.T) {
	f := newScratchFixture(t)
	f.seed()
	if out := f.mustRun("show", scratchSessB, "notes/new.md"); out != "new body\n" {
		t.Errorf("show = %q, want the saved copy only", out)
	}
	_, err := f.run("show", scratchSessA, "run.sh")
	if err == nil || !strings.Contains(err.Error(), filepath.Join(f.pad(scratchSessA), "run.sh")) {
		t.Errorf("err = %v, want the original path of an unsaved file", err)
	}
	if _, err := f.run("show", scratchSessA, "nope.md"); err == nil {
		t.Error("want an error for a path with no row")
	}
}

func TestScratchKeep(t *testing.T) {
	f := newScratchFixture(t)
	f.seed()
	out := f.mustRun("keep", filepath.Join(f.pad(scratchSessA), "run.sh"))
	if !strings.Contains(out, "run.sh") || !strings.Contains(out, scratchSessA) {
		t.Errorf("keep printed:\n%s", out)
	}
	if got := f.mustRun("show", scratchSessA, "run.sh"); got != "echo\n" {
		t.Errorf("kept copy = %q", got)
	}
	if out := f.mustRun("list"); !strings.Contains(out, "[pinned]") {
		t.Errorf("list does not mark the pinned draft:\n%s", out)
	}
}

func TestScratchKeep_Refusals(t *testing.T) {
	f := newScratchFixture(t)
	f.seed()
	secret := f.write(scratchSessA, "env.sh", "export API_TOKEN=abcdef1234567890\n", 0)
	_, err := f.run("keep", secret)
	if err == nil || !strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "abcdef") {
		t.Errorf("err = %v, want a secret refusal that does not print the secret", err)
	}
	early := f.write("sess-early", "x.sh", "x\n", 0)
	if _, err := f.run("keep", early); err == nil || !strings.Contains(err.Error(), "turn ends") {
		t.Errorf("err = %v, want advice to retry after the turn ends", err)
	}
	keep := findSubcommand(scratchCmd(), "keep")
	if keep.Flags().Lookup("force") != nil || keep.Flags().HasFlags() {
		t.Error("keep must have no flag that could override a refusal")
	}
}

func TestShellArg(t *testing.T) {
	for in, want := range map[string]string{
		"notes/a-1.md": "notes/a-1.md",
		"my draft.md":  "'my draft.md'",
		"$(id).md":     "'$(id).md'",
		"it's.md":      `$'it\'s.md'`,
		"a\nb`c.md":    `$'a\nb\x60c.md'`,
		"-x.md":        "./-x.md",
	} {
		if got := shellArg(in); got != want {
			t.Errorf("shellArg(%q) = %s, want %s", in, got, want)
		}
	}
}
