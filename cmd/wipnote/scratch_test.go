package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/scratch"
	"github.com/shakestzd/wipnote/core/workitem"
)

// scratchEnv is a temp project with a store, and a folder for scratchpads.
type scratchEnv struct {
	t     *testing.T
	root  string
	store string
	pads  string
}

func newScratchEnv(t *testing.T) *scratchEnv {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e := &scratchEnv{t: t, root: filepath.Join(base, "app"), pads: filepath.Join(base, "pads")}
	e.store = filepath.Join(e.root, ".wipnote")
	if err := os.MkdirAll(filepath.Join(e.store, "features"), 0o755); err != nil {
		t.Fatal(err)
	}
	isolateProjectDir(t, e.root)
	prev := projectDirFlag
	projectDirFlag = e.root
	t.Cleanup(func() { projectDirFlag = prev })
	return e
}

func (e *scratchEnv) pad(session string) string { return filepath.Join(e.pads, session) }

// write puts a scratch file in the session's scratchpad, age old.
func (e *scratchEnv) write(session, rel, content string, age time.Duration) string {
	e.t.Helper()
	return writeAged(e.t, filepath.Join(e.pad(session), rel), content, age)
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

// capture runs the Stop pass for the session.
func (e *scratchEnv) capture(session, item string) {
	e.t.Helper()
	_, err := scratch.Capture(scratch.Request{StoreDir: e.store, SessionID: session, ScratchpadDir: e.pad(session), WorkItem: item})
	if err != nil {
		e.t.Fatal(err)
	}
}

// item writes a feature and returns its id.
func (e *scratchEnv) item(n int, status models.NodeStatus, updated time.Time) string {
	e.t.Helper()
	id := fmt.Sprintf("feat-%08x", n)
	node := &models.Node{ID: id, Title: "An item", Type: "feature", Status: status, Priority: "medium", CreatedAt: updated, UpdatedAt: updated}
	if _, err := workitem.WriteNodeHTML(filepath.Join(e.store, "features"), node); err != nil {
		e.t.Fatal(err)
	}
	return id
}

// copyPath is where the saved copy of rel lives.
func (e *scratchEnv) copyPath(session, rel string) string {
	return filepath.Join(e.store, "scratch", session, "files", rel)
}

func (e *scratchEnv) run(args ...string) (string, error) {
	e.t.Helper()
	cmd := scratchCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func (e *scratchEnv) mustRun(args ...string) string {
	e.t.Helper()
	out, err := e.run(args...)
	if err != nil {
		e.t.Fatalf("scratch %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

func wantAll(t *testing.T, out string, want ...string) {
	t.Helper()
	for _, s := range want {
		if !strings.Contains(out, s) {
			t.Errorf("output lacks %q:\n%s", s, out)
		}
	}
}

func wantNone(t *testing.T, out string, not ...string) {
	t.Helper()
	for _, s := range not {
		if strings.Contains(out, s) {
			t.Errorf("output must not hold %q:\n%s", s, out)
		}
	}
}

// twoSessions has one item's draft in sess-a, and another draft plus two
// unsaved files in sess-b.
func twoSessions(t *testing.T) (*scratchEnv, string) {
	e := newScratchEnv(t)
	item := e.item(1, models.StatusInProgress, time.Now())
	e.write("sess-a", "plan.md", "the plan\n", 48*time.Hour)
	e.capture("sess-a", item)
	e.write("sess-b", "notes.md", "the notes\n", time.Hour)
	e.write("sess-b", "probe.py", "print()\n", time.Hour)
	e.write("sess-b", "out.json", "{}\n", time.Hour)
	e.capture("sess-b", "")
	return e, item
}

func TestScratchList_WorkItem(t *testing.T) {
	e, item := twoSessions(t)
	day := time.Now().Add(-48 * time.Hour).UTC().Format("2006-01-02")
	for _, id := range []string{item, item[:len(item)-1]} {
		out := e.mustRun("list", "--work-item", id)
		wantAll(t, out, "sess-a", day, "9 B", e.copyPath("sess-a", "plan.md"))
		wantNone(t, out, "notes.md", "probe.py")
	}
	if _, err := e.run("list", "--work-item", "nothing-like-it"); err == nil {
		t.Error("an unknown item must be an error")
	}
}

func TestScratchList_ProjectNewestFirstAndCountsUnsaved(t *testing.T) {
	e, _ := twoSessions(t)
	out := e.mustRun("list")
	wantAll(t, out, "plan.md", "notes.md", "sess-b: 2")
	wantNone(t, out, "probe.py", "sess-a: ")
	if strings.Index(out, "notes.md") > strings.Index(out, "plan.md") {
		t.Errorf("want the newer notes.md first:\n%s", out)
	}
}

func TestScratchList_Session(t *testing.T) {
	e, _ := twoSessions(t)
	out := e.mustRun("list", "--session", "sess-b")
	wantAll(t, out, "notes.md", "probe.py", "out.json", scratch.SkipNotAuthored)
	wantNone(t, out, "plan.md")
	if _, err := e.run("list", "--session", "sess-none"); err == nil {
		t.Error("an unknown session must be an error")
	}
}

func TestScratchList_Empty(t *testing.T) {
	e := newScratchEnv(t)
	wantAll(t, e.mustRun("list"), "No saved drafts")
}

func TestScratchList_BadManifestIsAWarning(t *testing.T) {
	e, _ := twoSessions(t)
	if err := os.WriteFile(filepath.Join(e.store, "scratch", "sess-a", "manifest.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	wantAll(t, e.mustRun("list"), "notes.md", "warning", "sess-a")
}

func TestScratchShow(t *testing.T) {
	e, _ := twoSessions(t)
	if err := os.Remove(filepath.Join(e.pad("sess-a"), "plan.md")); err != nil {
		t.Fatal(err)
	}
	if out := e.mustRun("show", "sess-a", "plan.md"); out != "the plan\n" {
		t.Errorf("show = %q, want the saved text alone", out)
	}
	_, err := e.run("show", "sess-b", "probe.py")
	if err == nil || !strings.Contains(err.Error(), filepath.Join(e.pad("sess-b"), "probe.py")) {
		t.Errorf("err = %v, want it to name the original path", err)
	}
	for _, args := range [][]string{{"show", "sess-b", "none.md"}, {"show", "../sess-b", "notes.md"}, {"show", "sess-b", "../manifest.json"}} {
		if out, err := e.run(args...); err == nil {
			t.Errorf("%v printed %q, want an error", args, out)
		}
	}
}

func TestScratchKeep(t *testing.T) {
	e, _ := twoSessions(t)
	path := filepath.Join(e.pad("sess-b"), "probe.py")
	wantAll(t, e.mustRun("keep", path), "pinned", e.copyPath("sess-b", "probe.py"))
	out := e.mustRun("list", "--session", "sess-b")
	wantAll(t, out, e.copyPath("sess-b", "probe.py"))
	wantAll(t, e.mustRun("show", "sess-b", "probe.py"), "print()")
}

func TestScratchKeep_Refuses(t *testing.T) {
	e, _ := twoSessions(t)
	secret := e.write("sess-b", "env.sh", "export DB_PASSWORD=hunter2hunter2\n", 0)
	if _, err := e.run("keep", secret); err == nil || !strings.Contains(err.Error(), "secret") {
		t.Errorf("err = %v, want a secret refusal", err)
	}
	if _, err := e.run("keep", "--force", secret); err == nil || !strings.Contains(err.Error(), "unknown flag") {
		t.Errorf("err = %v, want no override flag", err)
	}
	early := e.write("sess-new", "plan.py", "x\n", 0)
	if _, err := e.run("keep", early); err == nil || !strings.Contains(err.Error(), "retry after the turn ends") {
		t.Errorf("err = %v, want it to say when to retry", err)
	}
}
