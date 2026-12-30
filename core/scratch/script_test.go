package scratch

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// sessionPad makes the scratchpad of another session, <id>/scratchpad, with the
// files given as name, content.
func (e *env) sessionPad(session string, files ...string) string {
	e.t.Helper()
	dir := filepath.Join(filepath.Dir(e.pad), session, "scratchpad")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.t.Fatal(err)
	}
	for i := 0; i < len(files); i += 2 {
		if err := os.WriteFile(filepath.Join(dir, files[i]), []byte(files[i+1]), 0o644); err != nil {
			e.t.Fatal(err)
		}
	}
	return dir
}

func TestCapture_SavesScripts(t *testing.T) {
	e := newEnv(t)
	names := []string{"tool.py", "run.sh", "sub/check.mjs"}
	for _, n := range names {
		e.write(n, "body of "+n+"\n")
	}
	m, res := e.capture("feat-1")
	if res.Saved != 3 {
		t.Errorf("saved %d, want 3", res.Saved)
	}
	for _, n := range names {
		r := row(t, m, n)
		if !r.Saved || r.Kind != KindScript || r.SkipReason != "" || strings.Join(r.WorkItems, ",") != "feat-1" {
			t.Errorf("row %q = %+v", n, r)
		}
		if got, err := os.ReadFile(e.copyPath(n)); err != nil || string(got) != "body of "+n+"\n" {
			t.Errorf("copy of %q = %q, %v", n, got, err)
		}
	}
	before := snapshot(t, e.store)
	if _, res := e.capture("feat-1"); res.Wrote || res.Saved != 0 {
		t.Errorf("a second pass wrote: %+v", res)
	}
	if after := snapshot(t, e.store); fmt.Sprint(before) != fmt.Sprint(after) {
		t.Error("a second pass changed the store")
	}
}

func TestCapture_ScriptLimits(t *testing.T) {
	e := newEnv(t)
	e.write("big.py", strings.Repeat("x", MaxFileBytes+1))
	e.write("creds.sh", "export T=ghp_abcdefghijklmnopqrstuvwxyz0123\n")
	e.write("bin.js", "a\x00b")
	e.write("bundle/package.json", "{}")
	e.write("bundle/app.js", "x\n")
	e.write("a/b/c/deep.py", "x\n")
	if err := os.Symlink(e.write("real.txt", "x\n"), filepath.Join(e.pad, "link.py")); err != nil {
		t.Fatal(err)
	}
	m, _ := e.capture("")
	e.wantSkipped(m, "big.py", KindScript, SkipOversize)
	e.wantSkipped(m, "creds.sh", KindScript, SkipSecret)
	e.wantSkipped(m, "bin.js", KindScript, SkipBinary)
	e.wantSkipped(m, "link.py", KindScript, SkipSymlink)
	e.wantSkipped(m, "bundle", KindTree, SkipTree)
	if e.hasCopy("bundle/app.js") || e.hasCopy("a/b/c/deep.py") {
		t.Error("a bundle's file or a deep script was saved")
	}
}

// Every manifest written before scripts were saved lists them as not-authored,
// with the size and time the file still has.
func TestCapture_SavesAScriptAnOlderReleaseOnlyListed(t *testing.T) {
	e := newEnv(t)
	info, err := os.Stat(e.write("tool.py", "print(1)\n"))
	if err != nil {
		t.Fatal(err)
	}
	err = Update(e.store, testSession, func(m *Manifest) error {
		m.Files = []Row{{Path: "tool.py", Kind: KindScript, Size: info.Size(), MTime: stamp(info.ModTime()), SkipReason: SkipNotAuthored, State: StatePresent, WorkItems: []string{"feat-9"}}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	m, _ := e.capture("")
	if r := row(t, m, "tool.py"); !r.Saved || !e.hasCopy("tool.py") || strings.Join(r.WorkItems, ",") != "feat-9" {
		t.Errorf("row = %+v, want it saved with its work item kept", r)
	}
}

// Each session keeps its own copy. If a session skipped content that another one
// holds, that content would be lost when the other session changed its file.
func TestCapture_SessionsKeepTheirOwnCopies(t *testing.T) {
	e := newEnv(t)
	e.write("tool.py", "print(1)\n")
	e.capture("")
	pad := e.sessionPad("sess-0002", "tool.py", "print(1)\n")
	res, err := capture(Request{StoreDir: e.store, SessionID: "sess-0002", ScratchpadDir: pad}, e.lim)
	if err != nil || res.Saved != 1 {
		t.Fatalf("capture = %+v, %v; want the second session's copy saved", res, err)
	}
	e.write("tool.py", "print(2)\n")
	e.touch("tool.py")
	e.capture("")
	kept := filepath.Join(e.store, "scratch", "sess-0002", "files", "tool.py")
	if got, err := os.ReadFile(kept); err != nil || string(got) != "print(1)\n" {
		t.Errorf("the second session's copy = %q, %v", got, err)
	}
	if entries, err := os.ReadDir(filepath.Join(e.store, "scratch")); err != nil || len(entries) != 2 {
		t.Errorf("scratch/ holds %v, %v; want the two session folders only", entries, err)
	}
}

// A copy that cannot be written is reported, gets no row that claims it, and is
// saved by a later pass.
func TestCapture_ReportsAFailedWrite(t *testing.T) {
	e := newEnv(t)
	e.write("tool.py", "print(1)\n")
	e.write("plan.md", "plan\n")
	blocker := filepath.Join(e.sessionDir(), "files")
	if err := os.MkdirAll(e.sessionDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	m, res := e.capture("")
	if res.Saved != 0 || len(res.Failed) != 2 || hasRow(m, "tool.py") || hasRow(m, "plan.md") {
		t.Fatalf("result = %+v, rows %+v; want two failures and no row", res, m.Files)
	}
	if text := fmt.Sprint(res.Failed); !strings.Contains(text, "tool.py") || !strings.Contains(text, "plan.md") {
		t.Errorf("failures name no file: %s", text)
	}
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	if _, res := e.capture(""); res.Saved != 2 || len(res.Failed) != 0 {
		t.Errorf("the next pass = %+v, want both saved", res)
	}
}

// Documents come first in a pass, and scripts never take the half of the cap
// that a later document may need.
func TestCapture_DocumentsKeepPriorityOverScripts(t *testing.T) {
	e := newEnv(t)
	e.lim.maxSession = 1000
	for i := range 10 {
		e.write(fmt.Sprintf("a%d.py", i), strings.Repeat(fmt.Sprint(i), 100))
	}
	e.write("sub/z.md", strings.Repeat("z", 400))
	m, _ := e.capture("")
	if !row(t, m, "sub/z.md").Saved {
		t.Error("scripts used up the cap before the document")
	}
	if r := row(t, m, "a9.py"); r.Saved || r.SkipReason != SkipSessionCap {
		t.Errorf("a9.py = %+v, want over the scripts' share", r)
	}
	if n := savedOf(m, KindScript); n != 5 {
		t.Errorf("%d scripts saved, want 5", n)
	}
	e.write("later.md", strings.Repeat("y", 100))
	if m, _ = e.capture(""); !row(t, m, "later.md").Saved {
		t.Error("a later document found the cap used up")
	}
}

// Scripts are read after the walk, so a pass that runs out of time leaves them
// for the next one.
func TestCapture_ScriptsWaitForTheNextPassWhenTimeIsUp(t *testing.T) {
	e := newEnv(t)
	e.write("a.py", "print(1)\n")
	e.write("z.md", "doc\n")
	start := time.Now()
	e.lim.now = func() time.Time {
		if e.hasCopy("z.md") {
			return start.Add(time.Hour)
		}
		return start
	}
	m, res := e.capture("")
	e.wantSkipped(m, "a.py", KindScript, SkipBudget)
	if res.StoppedEarly != StopTimeBudget {
		t.Errorf("stopped early = %q", res.StoppedEarly)
	}
	e.lim.now = time.Now
	if m, _ = e.capture(""); !row(t, m, "a.py").Saved {
		t.Error("the next pass did not save the script")
	}
}

func savedOf(m Manifest, kind string) (n int) {
	for _, r := range m.Files {
		if r.Saved && r.Kind == kind {
			n++
		}
	}
	return n
}
