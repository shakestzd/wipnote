package scratch

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

var pruneNow = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

func daysAgo(n int) time.Time { return pruneNow.AddDate(0, 0, -n) }

// doneDates answers DoneAt from a map; an item it does not hold is not done.
func doneDates(dates map[string]time.Time) func(string) (time.Time, bool) {
	return func(id string) (time.Time, bool) {
		at, ok := dates[id]
		return at, ok
	}
}

// saveRow puts a saved copy and its row in the store.
func (e *env) saveRow(session string, r Row) string {
	e.t.Helper()
	r.Saved, r.Kind, r.State = true, KindDocument, StateGone
	r.SHA256 = hashOf([]byte(r.Path))
	dir, _ := SessionDir(e.store, session)
	if err := writeCopy(dir, r.Path, []byte(r.Path)); err != nil {
		e.t.Fatal(err)
	}
	if err := Update(e.store, session, func(m *Manifest) error {
		m.Version, m.SessionID, m.ScratchpadDir = ManifestVersion, session, e.pad
		m.Files = append(m.Files, r)
		return nil
	}); err != nil {
		e.t.Fatal(err)
	}
	path, _ := copyPath(dir, r.Path)
	return path
}

func TestPrune_Rule(t *testing.T) {
	old, recent := stamp(daysAgo(90)), stamp(daysAgo(2))
	dates := map[string]time.Time{"done-old": daysAgo(31), "done-new": daysAgo(29), "undated": {}}
	for name, c := range map[string]struct {
		row  Row
		gone bool
	}{
		"item done past retention":   {Row{MTime: recent, WorkItems: []string{"done-old"}}, true},
		"item done within retention": {Row{MTime: old, WorkItems: []string{"done-new"}}, false},
		"item open or reopened":      {Row{MTime: old, WorkItems: []string{"open"}}, false},
		"one of two items open":      {Row{MTime: old, WorkItems: []string{"done-old", "open"}}, false},
		"one of two items recent":    {Row{MTime: old, WorkItems: []string{"done-old", "done-new"}}, false},
		"item done with no date":     {Row{MTime: old, WorkItems: []string{"undated"}}, false},
		"pinned with done item":      {Row{MTime: old, WorkItems: []string{"done-old"}, Pinned: true}, false},
		"no item and old":            {Row{MTime: old}, true},
		"no item and recent":         {Row{MTime: recent}, false},
		"no item and pinned":         {Row{MTime: old, Pinned: true}, false},
		"no item and no date":        {Row{}, false},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			c.row.Path = "sub/draft.md"
			path := e.saveRow(testSession, c.row)
			got, err := Prune(PruneRequest{StoreDir: e.store, Now: pruneNow, Retention: Retention, DoneAt: doneDates(dates)})
			if err != nil {
				t.Fatal(err)
			}
			if (len(got) == 1) != c.gone || e.hasCopy("sub/draft.md") == c.gone {
				t.Errorf("pruned %v, copy kept %v, want gone = %v", got, e.hasCopy("sub/draft.md"), c.gone)
			}
			if c.gone && got[0].CopyPath != path {
				t.Errorf("removed path = %q, want %q", got[0].CopyPath, path)
			}
			m, err := Load(e.store, testSession)
			if err != nil {
				t.Fatal(err)
			}
			r := row(t, m, "sub/draft.md")
			if (r.State == StateExpired) != c.gone || r.Saved == c.gone {
				t.Errorf("row = %+v, want expired = %v", r, c.gone)
			}
		})
	}
}

func TestPrune_KeepsManifestAfterLastCopy(t *testing.T) {
	e := newEnv(t)
	e.saveRow(testSession, Row{Path: "a/b/draft.md", MTime: stamp(daysAgo(90))})
	if _, err := Prune(PruneRequest{StoreDir: e.store, Now: pruneNow, Retention: Retention, DoneAt: doneDates(nil)}); err != nil {
		t.Fatal(err)
	}
	m, err := Load(e.store, testSession)
	if err != nil || !hasRow(m, "a/b/draft.md") {
		t.Errorf("manifest = %+v, %v, want the row to survive", m, err)
	}
	if _, err := os.Lstat(filepath.Join(e.sessionDir(), "files")); err == nil {
		t.Error("the empty files folder stayed")
	}
}

func TestPrune_DryRunChangesNothing(t *testing.T) {
	e := newEnv(t)
	e.saveRow(testSession, Row{Path: "draft.md", MTime: stamp(daysAgo(90))})
	before := snapshot(t, e.store)
	got, err := Prune(PruneRequest{StoreDir: e.store, Now: pruneNow, Retention: Retention, DoneAt: doneDates(nil), DryRun: true})
	if err != nil || len(got) != 1 {
		t.Errorf("dry run = %v, %v, want the one draft", got, err)
	}
	if after := snapshot(t, e.store); !reflect.DeepEqual(before, after) {
		t.Errorf("dry run changed the store:\nbefore %v\nafter  %v", before, after)
	}
}

// The scratchpad file stays, and the next pass does not save it again.
func TestPrune_LeavesScratchpadAndStaysExpired(t *testing.T) {
	e := newEnv(t)
	file := e.write("draft.md", "x\n")
	e.capture("")
	got, err := Prune(PruneRequest{StoreDir: e.store, Now: time.Now().AddDate(0, 0, 31), Retention: Retention, DoneAt: doneDates(nil)})
	if err != nil || len(got) != 1 {
		t.Fatalf("prune = %v, %v", got, err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Error("prune removed the scratchpad file")
	}
	if m, res := e.capture(""); res.Saved != 0 || row(t, m, "draft.md").State != StateExpired {
		t.Errorf("the next pass saved the draft again: %+v", res)
	}
}

// A copy that a cut-off prune already removed is not an error.
func TestPrune_FinishesACutOffPrune(t *testing.T) {
	e := newEnv(t)
	if err := os.Remove(e.saveRow(testSession, Row{Path: "draft.md", MTime: stamp(daysAgo(90))})); err != nil {
		t.Fatal(err)
	}
	got, err := Prune(PruneRequest{StoreDir: e.store, Now: pruneNow, Retention: Retention, DoneAt: doneDates(nil)})
	if err != nil || len(got) != 1 {
		t.Errorf("prune = %v, %v, want the row expired", got, err)
	}
}
