package scratch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadAll_OneBadManifestDoesNotHideTheOthers(t *testing.T) {
	e := newEnv(t)
	e.write("plan.md", "plan\n")
	e.capture("")
	bad := filepath.Join(e.store, "scratch", "sess-bad")
	if err := os.MkdirAll(bad, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ManifestPath(bad), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}

	all, err := LoadAll(e.store)

	if err == nil || !strings.Contains(err.Error(), "sess-bad") {
		t.Errorf("err = %v, want it to name the bad session", err)
	}
	if len(all) != 1 || all[0].SessionID != testSession {
		t.Errorf("manifests = %+v, want the good one", all)
	}
}

func TestLoadAll_NoScratchFolder(t *testing.T) {
	e := newEnv(t)
	if all, err := LoadAll(e.store); err != nil || len(all) != 0 {
		t.Errorf("LoadAll = %v, %v, want nothing and no error", all, err)
	}
}

func TestDrafts_NewestFirstAcrossFractions(t *testing.T) {
	// As text "…00Z" sorts after "…00.5Z"; as a time it is older.
	ds := []Draft{
		{Row: Row{Path: "old.md", MTime: "2026-12-01T10:00:00Z"}},
		{Row: Row{Path: "new.md", MTime: "2026-12-01T10:00:00.5Z"}},
	}
	SortNewest(ds)
	if ds[0].Path != "new.md" {
		t.Errorf("order = %v, want new.md first", ds)
	}
}

func TestCopyPath_RefusesAPathOutsideTheSessionFolder(t *testing.T) {
	e := newEnv(t)
	for _, rel := range []string{"../x.md", "/etc/passwd", "a/../../x.md", ""} {
		if p, err := CopyPath(e.store, testSession, rel); err == nil {
			t.Errorf("CopyPath(%q) = %q, want an error", rel, p)
		}
	}
}

func TestKeep_SavesASkippedFileAndPinsIt(t *testing.T) {
	e := newEnv(t)
	for _, rel := range []string{"probe.py", "clone/notes/draft.md"} {
		e.write("clone/go.mod", "module x\n")
		path := e.write(rel, "text of "+rel+"\n")
		e.capture("")
		if e.hasCopy(rel) {
			t.Fatalf("%s: capture saved it, so the test proves nothing", rel)
		}

		d, err := Keep(e.store, path)
		if err != nil {
			t.Fatalf("Keep(%s): %v", rel, err)
		}
		if d.SessionID != testSession || d.Path != rel || d.StorePath != e.copyPath(rel) {
			t.Errorf("draft = %+v", d)
		}
		// A later pass leaves the copy and the pin alone.
		e.touch(rel)
		m, _ := e.capture("")
		if r := row(t, m, rel); !r.Saved || !r.Pinned || r.State != StatePresent {
			t.Errorf("row = %+v, want saved, pinned and present", r)
		}
		if got, _ := os.ReadFile(e.copyPath(rel)); string(got) != "text of "+rel+"\n" {
			t.Errorf("copy = %q", got)
		}
	}
}

func TestKeep_PinsAFileCaptureAlreadySaved(t *testing.T) {
	e := newEnv(t)
	path := e.write("plan.md", "plan\n")
	e.capture("item-1")
	if _, err := Keep(e.store, path); err != nil {
		t.Fatal(err)
	}
	m, _ := e.capture("")
	r := row(t, m, "plan.md")
	if !r.Pinned || len(r.WorkItems) != 1 || len(m.Files) != 1 {
		t.Errorf("row = %+v, want one pinned row that keeps its item", r)
	}
}

// refusal runs Keep, and asserts that it fails with want in the message and
// changes nothing in the store.
func (e *env) refusal(path, want string) {
	e.t.Helper()
	before := snapshot(e.t, e.store)
	_, err := Keep(e.store, path)
	if err == nil || !strings.Contains(err.Error(), want) {
		e.t.Errorf("Keep(%s) = %v, want an error with %q", path, err, want)
	}
	after := snapshot(e.t, e.store)
	for p := range after {
		if _, ok := before[p]; !ok && !strings.HasSuffix(p, ".lock") {
			e.t.Errorf("refused keep wrote %s", p)
		}
	}
}

func TestKeep_Refusals(t *testing.T) {
	e := newEnv(t)
	e.write("plan.md", "plan\n")
	e.capture("")
	outside := filepath.Join(filepath.Dir(e.pad), "outside.md")
	if err := os.WriteFile(outside, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(e.pad, "link.md")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(e.pad), filepath.Join(e.pad, "up")); err != nil {
		t.Fatal(err)
	}

	e.refusal("plan.md", "absolute")
	e.refusal(outside, "retry after the turn ends")
	e.refusal(filepath.Join(e.pad, "..", "outside.md"), "not inside")
	e.refusal(filepath.Join(e.pad, "up", "outside.md"), "not inside")
	e.refusal(link, "regular file")
	e.refusal(e.pad, "regular file")
	e.refusal(filepath.Join(e.pad, "none.md"), "no such file")
	e.refusal(e.write("env.sh", "export DB_PASSWORD=hunter2hunter2\n"), "secret")
	e.refusal(e.write("shot.png", "\x00\x01"), "binary")
	e.refusal(e.write("big.txt", strings.Repeat("a", MaxFileBytes+1)), "larger than")
}

func TestKeep_RefusesPastTheSessionCap(t *testing.T) {
	e := newEnv(t)
	e.write("plan.md", "plan\n")
	e.capture("")
	err := Update(e.store, testSession, func(m *Manifest) error {
		m.Files = append(m.Files, Row{Path: "full.md", Saved: true, State: StateGone, Size: MaxSessionBytes})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	e.refusal(e.write("probe.py", "print()\n"), "session")
}

func TestRowModTime(t *testing.T) {
	want := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	if got := (Row{MTime: stamp(want)}).ModTime(); !got.Equal(want) {
		t.Errorf("ModTime = %v, want %v", got, want)
	}
	if got := (Row{MTime: "soon"}).ModTime(); !got.IsZero() {
		t.Errorf("ModTime of a bad stamp = %v, want the zero time", got)
	}
}
