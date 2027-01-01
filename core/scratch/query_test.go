package scratch

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// put writes a manifest for session holding rows.
func (e *env) put(session string, rows ...Row) {
	e.t.Helper()
	err := Update(e.store, session, func(m *Manifest) error {
		m.Version, m.SessionID, m.ScratchpadDir, m.Files = ManifestVersion, session, e.pad, rows
		return nil
	})
	if err != nil {
		e.t.Fatal(err)
	}
}

func at(day int) string { return stamp(time.Date(2026, 11, day, 9, 0, 0, 0, time.UTC)) }

func TestDrafts_NewestFirstAcrossSessions(t *testing.T) {
	e := newEnv(t)
	e.put("sess-a", Row{Path: "old.md", Saved: true, MTime: at(1)}, Row{Path: "new.md", Saved: true, MTime: at(9)})
	e.put("sess-b", Row{Path: "mid.md", Saved: true, MTime: at(5)}, Row{Path: "run.sh", MTime: at(2)})

	got, err := Drafts(e.store, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"sess-a/new.md", "sess-b/mid.md", "sess-b/run.sh", "sess-a/old.md"}
	if len(got) != len(want) {
		t.Fatalf("drafts = %+v, want %v", got, want)
	}
	for i, d := range got {
		if d.SessionID+"/"+d.Path != want[i] {
			t.Errorf("draft %d = %s/%s, want %s", i, d.SessionID, d.Path, want[i])
		}
	}
	if want := filepath.Join(e.store, "scratch", "sess-a", "files", "new.md"); got[0].CopyPath != want {
		t.Errorf("copy path = %q, want %q", got[0].CopyPath, want)
	}
	if got[2].CopyPath != "" || got[2].Original() != filepath.Join(e.pad, "run.sh") {
		t.Errorf("unsaved row = %+v, want no copy path and the original under the scratchpad", got[2])
	}
}

func TestDrafts_FiltersBySessionAndItem(t *testing.T) {
	e := newEnv(t)
	e.put("sess-a", Row{Path: "a.md", WorkItems: []string{"item-1", "item-2"}}, Row{Path: "b.md"})
	e.put("sess-b", Row{Path: "c.md", WorkItems: []string{"item-1"}})
	for name, c := range map[string]struct {
		f    Filter
		want int
	}{
		"item":    {Filter{WorkItem: "item-1"}, 2},
		"session": {Filter{SessionID: "sess-a"}, 2},
		"both":    {Filter{SessionID: "sess-a", WorkItem: "item-1"}, 1},
		"none":    {Filter{WorkItem: "item-9"}, 0},
	} {
		if got, err := Drafts(e.store, c.f); err != nil || len(got) != c.want {
			t.Errorf("%s: %d drafts, %v, want %d", name, len(got), err, c.want)
		}
	}
}

func TestDrafts_NoStoreFolderIsEmpty(t *testing.T) {
	e := newEnv(t)
	if got, err := Drafts(e.store, Filter{}); err != nil || len(got) != 0 {
		t.Errorf("drafts = %v, %v, want none", got, err)
	}
	if _, err := os.Lstat(filepath.Join(e.store, "scratch")); err == nil {
		t.Error("a read made the scratch folder")
	}
}

// One damaged manifest is reported and does not hide the other sessions. A
// row that points outside the session's folder is never given a copy path.
func TestDrafts_DamagedManifestAndRow(t *testing.T) {
	e := newEnv(t)
	e.put("sess-a", Row{Path: "a.md", Saved: true}, Row{Path: "../../escape.md", Saved: true})
	e.put("sess-b", Row{Path: "b.md", Saved: true})
	if err := os.WriteFile(filepath.Join(e.store, "scratch", "sess-b", "manifest.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Drafts(e.store, Filter{})
	if err == nil {
		t.Error("want an error that names the damage")
	}
	if len(got) != 1 || got[0].Path != "a.md" {
		t.Errorf("drafts = %+v, want only a.md", got)
	}
}
