package scratch

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// locEnv is a store that knows sessions and a temp root that holds folders.
type locEnv struct {
	*env
	temp string
}

func newLocEnv(t *testing.T, known ...string) *locEnv {
	e := &locEnv{env: newEnv(t)}
	e.temp = filepath.Join(filepath.Dir(e.store), "temp")
	for _, id := range known {
		if err := os.MkdirAll(filepath.Join(e.store, "sessions", id), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

// makePad makes the scratchpad of session under the project folder name.
func (e *locEnv) makePad(folder, session string) string {
	e.t.Helper()
	dir := filepath.Join(e.temp, "claude-501", folder, session, "scratchpad")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.t.Fatal(err)
	}
	return dir
}

func (e *locEnv) locate() map[string]Location {
	e.t.Helper()
	locs, err := Locate(LocateRequest{StoreDir: e.store, TempRoot: e.temp, UID: 501, Folders: []string{"/w/app"}})
	if err != nil {
		e.t.Fatal(err)
	}
	out := map[string]Location{}
	for _, l := range locs {
		out[l.SessionID] = l
	}
	return out
}

func TestLocate_ProjectAndWorktreeFolders(t *testing.T) {
	e := newLocEnv(t, "s-main", "s-tree", "s-gone", "s-other")
	main := e.makePad("-w-app", "s-main")
	tree := e.makePad("-w-app--claude-worktrees-x", "s-tree")
	e.makePad("-w-app", "s-unknown")
	e.makePad("-w-application", "s-other")
	e.makePad("-v-w-app", "s-other")
	if err := os.WriteFile(filepath.Join(e.store, "sessions", "s-page.html"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	got := e.locate()

	want := map[string]string{"s-main": main, "s-tree": tree, "s-gone": "", "s-other": "", "s-page": ""}
	if len(got) != len(want) {
		t.Errorf("located %v, want the sessions %v", got, want)
	}
	for id, dir := range want {
		if got[id].Dir != dir {
			t.Errorf("%s: dir = %q, want %q", id, got[id].Dir, dir)
		}
	}
}

func TestLocate_ManifestPathWins(t *testing.T) {
	e := newLocEnv(t, "s-1")
	e.makePad("-w-app", "s-1")
	e.put("s-1")
	if got := e.locate()["s-1"].Dir; got != e.pad {
		t.Errorf("dir = %q, want the recorded %q", got, e.pad)
	}
	if err := os.Remove(e.pad); err != nil {
		t.Fatal(err)
	}
	if got := e.locate()["s-1"].Dir; got != "" {
		t.Errorf("dir = %q, want none once the recorded scratchpad is gone", got)
	}
}

// A session with two scratchpads gets the newer one, and names the other.
func TestLocate_TwoScratchpads(t *testing.T) {
	e := newLocEnv(t, "s-1")
	older, newer := e.makePad("-w-app", "s-1"), e.makePad("-w-app-tree", "s-1")
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(older, past, past); err != nil {
		t.Fatal(err)
	}
	if got := e.locate()["s-1"]; got.Dir != newer || !reflect.DeepEqual(got.Others, []string{older}) {
		t.Errorf("location = %+v, want %q and the other %q", got, newer, older)
	}
}

func TestLocate_RefusesLinks(t *testing.T) {
	e := newLocEnv(t, "s-1", "s-2")
	e.write("draft.md", "elsewhere\n")
	base := filepath.Dir(e.makePad("-w-app", "s-2"))
	if err := os.Remove(filepath.Join(base, "scratchpad")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(e.pad, filepath.Join(base, "scratchpad")); err != nil {
		t.Fatal(err)
	}
	other := filepath.Dir(filepath.Dir(e.makePad("-elsewhere", "s-1")))
	if err := os.Symlink(other, filepath.Join(filepath.Dir(other), "-w-app-link")); err != nil {
		t.Fatal(err)
	}
	for id, l := range e.locate() {
		if l.Dir != "" {
			t.Errorf("%s: followed a link to %q", id, l.Dir)
		}
	}
}

func TestTempRoot(t *testing.T) {
	t.Setenv("CLAUDE_CODE_TMPDIR", "/custom/tmp")
	if got := TempRoot(); got != "/custom/tmp" {
		t.Errorf("temp root = %q, want CLAUDE_CODE_TMPDIR", got)
	}
	t.Setenv("CLAUDE_CODE_TMPDIR", "")
	if got := TempRoot(); got != "/tmp" && got != "/private/tmp" {
		t.Errorf("default temp root = %q", got)
	}
}

func (e *env) request() Request {
	return Request{StoreDir: e.store, SessionID: testSession, ScratchpadDir: e.pad}
}

// Import has no file-count budget, and keeps the guards of a capture pass.
func TestImport_WalksPastTheFileBudgetWithTheSameGuards(t *testing.T) {
	e := newEnv(t)
	for i := range MaxWalkFiles + 5 {
		e.write(fmt.Sprintf("a%04d.log", i), "")
	}
	e.write("z-last.md", "draft\n")
	e.write("secret.md", "API_TOKEN=abcdef1234567890\n")
	e.write("run.sh", "x\n")

	res, err := Import(e.request())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.Drafts, []string{"z-last.md"}) || res.Saved != 1 || res.StoppedEarly != "" {
		t.Errorf("result = %+v, want z-last.md saved by a full walk", res)
	}
	if res.Skipped != MaxWalkFiles+5+2 {
		t.Errorf("skipped = %d, want %d", res.Skipped, MaxWalkFiles+7)
	}
	if e.hasCopy("secret.md") || !e.hasCopy("z-last.md") {
		t.Error("import did not apply the capture guards")
	}
	before := snapshot(t, e.store)
	if res, err := Import(e.request()); err != nil || res.Saved != 0 || res.Wrote {
		t.Errorf("second import = %+v, %v, want nothing new", res, err)
	}
	if !reflect.DeepEqual(before, snapshot(t, e.store)) {
		t.Error("the second import changed the store")
	}
}

func TestPreview_ListsAndWritesNothing(t *testing.T) {
	e := newEnv(t)
	e.write("draft.md", "x\n")
	e.write("run.sh", "x\n")
	before := snapshot(t, e.store)
	res, err := Preview(e.request())
	if err != nil || res.Saved != 1 || res.Skipped != 1 || res.Wrote || !reflect.DeepEqual(res.Drafts, []string{"draft.md"}) {
		t.Errorf("preview = %+v, %v", res, err)
	}
	if !reflect.DeepEqual(before, snapshot(t, e.store)) {
		t.Error("preview changed the store")
	}
}
