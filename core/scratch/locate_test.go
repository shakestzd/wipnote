package scratch

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestClaudeTempDir(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ClaudeTempDir(base, 501), filepath.Join(base, "claude-501"); got != want {
		t.Errorf("with an override = %q, want %q", got, want)
	}
	tmp, err := filepath.EvalSymlinks("/tmp")
	if err != nil {
		t.Skip("no /tmp here")
	}
	if got, want := ClaudeTempDir("", 501), filepath.Join(tmp, "claude-501"); got != want {
		t.Errorf("default = %q, want %q", got, want)
	}
}

func TestProjectFoldersAndLocate(t *testing.T) {
	temp := t.TempDir()
	mk := func(rel string) string {
		p := filepath.Join(temp, filepath.FromSlash(rel))
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	pad := mk("-w-my-app/s1/scratchpad")
	treePad := mk("-w-my-app--claude-worktrees-x/s2/scratchpad")
	mk("-w-my-app--claude-worktrees-x/s1/scratchpad") // empty twin of s1
	linked := mk("-w-side-tree/s3/scratchpad")
	mk("-w-my-apple/s4/scratchpad")
	mk("-w-other/s5/scratchpad")
	if err := os.WriteFile(filepath.Join(pad, "a.md"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}

	folders, err := ProjectFolders(temp, "/w/my.app", []string{"/w/side tree"})
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string][]string{
		"s1": {pad}, "s2": {treePad}, "s3": {linked}, "s4": nil, "s5": nil, "../-w-other/s5": nil,
	} {
		if got := Locate(folders, id); !reflect.DeepEqual(got, want) {
			t.Errorf("Locate(%s) = %v, want %v", id, got, want)
		}
	}

	if got, err := ProjectFolders(filepath.Join(temp, "none"), "/w/my.app", nil); err != nil || got != nil {
		t.Errorf("a missing temp folder = %v, %v, want nothing and no error", got, err)
	}
}

func TestImport_HasNoBudgetAndKeepsTheGuards(t *testing.T) {
	e := newEnv(t)
	for i := range MaxWalkFiles + 50 {
		e.write(filepath.Join("bulk", fmt.Sprintf("f%d.log", i)), "x")
	}
	e.write("zz/last.md", "last\n")
	e.write("key.md", "export DB_PASSWORD=hunter2hunter2\n")

	res, err := Import(Request{StoreDir: e.store, SessionID: testSession, ScratchpadDir: e.pad})
	if err != nil {
		t.Fatal(err)
	}
	if res.StoppedEarly != "" || !reflect.DeepEqual(res.Drafts, []string{"zz/last.md"}) {
		t.Errorf("result = %+v, want the last draft and a full walk", res)
	}
	m, _ := Load(e.store, testSession)
	e.wantSkipped(m, "key.md", KindDocument, SkipSecret)
	if res.Skipped != MaxWalkFiles+51 {
		t.Errorf("skipped = %d, want %d", res.Skipped, MaxWalkFiles+51)
	}
}

func TestImport_DryRunWritesNothing(t *testing.T) {
	e := newEnv(t)
	e.write("plan.md", "plan\n")
	before := snapshot(t, e.store)
	req := Request{StoreDir: e.store, SessionID: testSession, ScratchpadDir: e.pad, DryRun: true}
	res, err := Import(req)
	if err != nil || !reflect.DeepEqual(res.Drafts, []string{"plan.md"}) || res.Wrote {
		t.Errorf("dry run = %+v, %v", res, err)
	}
	if after := snapshot(t, e.store); !reflect.DeepEqual(before, after) {
		t.Errorf("dry run changed the store: %v", after)
	}
}
