package scratch

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// listed writes the manifest an older release left for a session.
func (e *env) listed(session, pad string, rows ...Row) {
	e.t.Helper()
	err := Update(e.store, session, func(m *Manifest) error {
		m.Version, m.SessionID, m.ScratchpadDir, m.Files = ManifestVersion, session, pad, rows
		return nil
	})
	if err != nil {
		e.t.Fatal(err)
	}
}

func TestImport_SavesOnceAndDryRunWritesNothing(t *testing.T) {
	e := newEnv(t)
	e.listed("s1", e.sessionPad("s1", "tool.py", "print(1)\n", "creds.sh", "ghp_abcdefghijklmnopqrstuvwxyz0123\n", "a.png", "x"))
	e.listed("s2", e.sessionPad("s2", "copy.py", "print(1)\n", "plan.md", "plan\n"))
	e.listed("s3", filepath.Join(e.pad, "gone"))
	e.listed("s4", "")
	want := []SessionImport{
		{SessionID: "s1", Saved: 1, Skipped: map[string]int{SkipSecret: 1, SkipNotAuthored: 1}},
		{SessionID: "s2", Saved: 2, Skipped: map[string]int{}},
		{SessionID: "s3", Gone: true},
		{SessionID: "s4", Gone: true},
	}
	before := snapshot(t, e.store)
	got, err := Import(e.store, true)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("dry run = %+v, %v\nwant %+v", got, err, want)
	}
	if after := snapshot(t, e.store); fmt.Sprint(before) != fmt.Sprint(after) {
		t.Errorf("a dry run changed the store:\n%v\n%v", before, after)
	}

	if got, err = Import(e.store, false); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("import = %+v, %v\nwant %+v", got, err, want)
	}
	if data, err := os.ReadFile(filepath.Join(e.store, "scratch", "s1", "files", "tool.py")); err != nil || string(data) != "print(1)\n" {
		t.Errorf("saved copy = %q, %v", data, err)
	}

	before = snapshot(t, e.store)
	want[0].Saved, want[1].Saved = 0, 0
	if got, err = Import(e.store, false); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("second import = %+v, %v\nwant %+v", got, err, want)
	}
	if after := snapshot(t, e.store); fmt.Sprint(before) != fmt.Sprint(after) {
		t.Error("a second import changed the store")
	}
}

// The file-count limit of a Stop pass does not hold for an import.
func TestImport_HasNoFileCountLimit(t *testing.T) {
	e := newEnv(t)
	for i := range MaxWalkFiles + 1 {
		e.write(fmt.Sprintf("a%04d.png", i), "")
	}
	e.write("z.py", "print(1)\n")
	e.listed(testSession, e.pad, e.rowOf("z.py"))
	if got, err := Import(e.store, false); err != nil || len(got) != 1 || got[0].Saved != 1 {
		t.Errorf("import = %+v, %v; want z.py saved", got, err)
	}
}

func TestImport_NoStoreYet(t *testing.T) {
	if got, err := Import(filepath.Join(t.TempDir(), ".wipnote"), false); err != nil || len(got) != 0 {
		t.Errorf("import = %+v, %v", got, err)
	}
}

// One broken manifest is reported and does not stop the others.
func TestImport_BrokenManifest(t *testing.T) {
	e := newEnv(t)
	e.listed("s2", e.sessionPad("s2", "tool.py", "print(1)\n"))
	dir := filepath.Join(e.store, "scratch", "s1")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ManifestPath(dir), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Import(e.store, false)
	if err == nil || len(got) != 1 || got[0].SessionID != "s2" || got[0].Saved != 1 {
		t.Errorf("import = %+v, %v; want s2 saved and s1 reported", got, err)
	}
}

// rowOf is the row an older release wrote for a script in e.pad.
func (e *env) rowOf(rel string) Row {
	e.t.Helper()
	info, err := os.Lstat(filepath.Join(e.pad, rel))
	if err != nil {
		e.t.Fatal(err)
	}
	return Row{Path: rel, Kind: KindScript, Size: info.Size(), MTime: stamp(info.ModTime()), SkipReason: SkipNotAuthored, State: StatePresent}
}

// A manifest is a file on disk, so the folder it names must show that the
// session used it. Otherwise nothing is copied from it.
func TestImport_NeedsProofThatTheFolderIsTheSessions(t *testing.T) {
	changed := func(r Row) Row { r.MTime = "2020-01-01T00:00:00Z"; return r }
	for name, c := range map[string]struct {
		session string
		pad     func(e *env) string
		rows    func(e *env) []Row
		proven  bool
	}{
		"id in the path":        {"s1", func(e *env) string { return e.sessionPad("s1", "tool.py", "x") }, nil, true},
		"recorded file":         {"s1", nil, func(e *env) []Row { return []Row{e.rowOf("tool.py")} }, true},
		"nothing recorded":      {"s1", nil, nil, false},
		"recorded file changed": {"s1", nil, func(e *env) []Row { return []Row{changed(e.rowOf("tool.py"))} }, false},
		"part of another id":    {"s1", func(e *env) string { return e.sessionPad("s10", "tool.py", "x") }, nil, false},
		"recorded file outside": {"s1", nil, func(e *env) []Row {
			outside := filepath.Join(filepath.Dir(e.pad), "outside.py")
			if err := os.WriteFile(outside, []byte("x"), 0o644); err != nil {
				e.t.Fatal(err)
			}
			return []Row{e.rowOf("../outside.py")}
		}, false},
		"recorded link": {"s1", nil, func(e *env) []Row {
			if err := os.Symlink("tool.py", filepath.Join(e.pad, "link.py")); err != nil {
				e.t.Fatal(err)
			}
			return []Row{e.rowOf("link.py")}
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.write("tool.py", "print(1)\n")
			pad, rows := e.pad, []Row(nil)
			if c.pad != nil {
				pad = c.pad(e)
			}
			if c.rows != nil {
				rows = c.rows(e)
			}
			e.listed(c.session, pad, rows...)
			before := snapshot(t, e.store)
			got, err := Import(e.store, false)
			if err != nil || len(got) != 1 || got[0].Unproven == c.proven || (got[0].Saved > 0) != c.proven {
				t.Fatalf("import = %+v, %v; want proven %v", got, err, c.proven)
			}
			if !c.proven && fmt.Sprint(before) != fmt.Sprint(snapshot(t, e.store)) {
				t.Error("an unproven folder changed the store")
			}
		})
	}
}

func TestImport_ReportsAFailedWrite(t *testing.T) {
	e := newEnv(t)
	e.listed("s1", e.sessionPad("s1", "tool.py", "print(1)\n"))
	if err := os.WriteFile(filepath.Join(e.store, "scratch", "s1", "files"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Import(e.store, false)
	if err != nil || len(got) != 1 || got[0].Saved != 0 || len(got[0].Failed) != 1 {
		t.Errorf("import = %+v, %v; want one failed file", got, err)
	}
}
