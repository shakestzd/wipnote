package scratch

import (
	"os"
	"reflect"
	"testing"
	"time"
)

const day = 24 * time.Hour

var pruneNow = time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)

// pruneEnv saves one draft per name, each with the named items, and then asks
// prune about the items in done.
type pruneEnv struct {
	*env
	done map[string]time.Time
}

func newPruneEnv(t *testing.T) *pruneEnv {
	return &pruneEnv{env: newEnv(t), done: map[string]time.Time{}}
}

func (e *pruneEnv) draft(rel string, age time.Duration, items ...string) {
	e.t.Helper()
	path := e.write(rel, "text of "+rel+"\n")
	when := pruneNow.Add(-age)
	if err := os.Chtimes(path, when, when); err != nil {
		e.t.Fatal(err)
	}
	e.capture("")
	e.edit(rel, func(r *Row) { r.WorkItems = items })
}

func (e *pruneEnv) edit(rel string, fn func(*Row)) {
	e.t.Helper()
	err := Update(e.store, testSession, func(m *Manifest) error {
		for i := range m.Files {
			if m.Files[i].Path == rel {
				fn(&m.Files[i])
			}
		}
		return nil
	})
	if err != nil {
		e.t.Fatal(err)
	}
}

func (e *pruneEnv) prune(dryRun bool) []string {
	e.t.Helper()
	gone, err := Prune(PruneRequest{
		StoreDir: e.store, Now: pruneNow, DryRun: dryRun,
		Completed: func(id string) (time.Time, bool) { at, ok := e.done[id]; return at, ok },
	})
	if err != nil {
		e.t.Fatal(err)
	}
	paths := []string{}
	for _, d := range gone {
		paths = append(paths, d.Path)
	}
	return paths
}

func TestPrune_Rule(t *testing.T) {
	e := newPruneEnv(t)
	e.done["old"] = pruneNow.Add(-31 * day)
	e.done["recent"] = pruneNow.Add(-29 * day)
	e.draft("done-old.md", 60*day, "old")
	e.draft("done-recent.md", 60*day, "recent")
	e.draft("one-open.md", 60*day, "old", "open")
	e.draft("one-recent.md", 60*day, "old", "recent")
	e.draft("no-item-old.md", 31*day)
	e.draft("no-item-new.md", 29*day)
	e.draft("no-item-undated.md", 60*day)
	e.draft("pinned.md", 60*day, "old")
	e.edit("pinned.md", func(r *Row) { r.Pinned = true })
	// Last, because each draft above runs a pass that restores the date.
	e.edit("no-item-undated.md", func(r *Row) { r.MTime = "soon" })

	want := []string{"done-old.md", "no-item-old.md"}
	if got := e.prune(false); !reflect.DeepEqual(got, want) {
		t.Errorf("removed %v, want %v", got, want)
	}

	m, err := Load(e.store, testSession)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range m.Files {
		expired := r.Path == want[0] || r.Path == want[1]
		if (r.State == StateExpired) != expired || r.Saved == expired || e.hasCopy(r.Path) == expired {
			t.Errorf("row %+v, copy %v: want expired = %v", r, e.hasCopy(r.Path), expired)
		}
	}
	if got := e.prune(false); len(got) != 0 {
		t.Errorf("a second prune removed %v", got)
	}
}

func TestPrune_DryRunChangesNothing(t *testing.T) {
	e := newPruneEnv(t)
	e.draft("sub/old.md", 31*day)
	before := snapshot(t, e.store)
	if got := e.prune(true); !reflect.DeepEqual(got, []string{"sub/old.md"}) {
		t.Errorf("dry run lists %v", got)
	}
	if after := snapshot(t, e.store); !reflect.DeepEqual(before, after) {
		t.Errorf("dry run changed the store:\n%v\n%v", before, after)
	}
}

func TestPrune_ManifestOutlivesTheLastCopy(t *testing.T) {
	e := newPruneEnv(t)
	e.draft("sub/old.md", 31*day)
	e.prune(false)
	m, err := Load(e.store, testSession)
	if err != nil || !hasRow(m, "sub/old.md") {
		t.Errorf("manifest = %+v, %v, want the expired row", m, err)
	}
	if _, err := os.Stat(e.copyPath("sub")); !os.IsNotExist(err) {
		t.Errorf("the empty folder of the copy is still there: %v", err)
	}
	// The file is still in the scratchpad: the next pass must not bring it back.
	e.capture("")
	if e.hasCopy("sub/old.md") {
		t.Error("capture saved an expired draft again")
	}
}

// A copy that is already missing must not stop prune from marking its row.
func TestPrune_MissingCopyIsStillMarked(t *testing.T) {
	e := newPruneEnv(t)
	e.draft("old.md", 31*day)
	if err := os.Remove(e.copyPath("old.md")); err != nil {
		t.Fatal(err)
	}
	e.prune(false)
	m, _ := Load(e.store, testSession)
	if r := row(t, m, "old.md"); r.State != StateExpired {
		t.Errorf("row = %+v, want it expired", r)
	}
}

// Two drafts can hold the same text. When one expires, a touch of the other
// must not drop its copy or its pin.
func TestPrune_SameTextInAKeptDraftStaysSaved(t *testing.T) {
	e := newPruneEnv(t)
	e.draft("a.md", 31*day)
	e.draft("b.md", 31*day)
	for _, rel := range []string{"a.md", "b.md"} {
		e.write(rel, "same\n")
	}
	e.capture("")
	e.edit("a.md", func(r *Row) { r.MTime = stamp(pruneNow.Add(-31 * day)) })
	e.edit("b.md", func(r *Row) { r.Pinned = true })
	e.prune(false)

	e.touch("b.md")
	m, _ := e.capture("")
	if r := row(t, m, "b.md"); !r.Saved || !r.Pinned || r.State != StatePresent {
		t.Errorf("row = %+v, want it saved and pinned", r)
	}
}
