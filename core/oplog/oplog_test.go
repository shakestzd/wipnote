package oplog

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func edge(target, title string) map[string]any {
	return map[string]any{"target_id": target, "title": title}
}

func item(status string, props map[string]any, edges ...any) map[string]any {
	m := map[string]any{"id": "feat-1", "status": status}
	if props != nil {
		m["properties"] = props
	}
	if len(edges) > 0 {
		m["edges"] = map[string]any{"committed_in": edges}
	}
	return m
}

func TestDiff_ApplyGivesTheNewState(t *testing.T) {
	cases := map[string][2]map[string]any{
		"create":        {nil, item("todo", map[string]any{"a": "1"}, edge("c1", "one"))},
		"field":         {item("todo", nil), item("done", nil)},
		"unset field":   {map[string]any{"id": "x", "track_id": "t"}, map[string]any{"id": "x"}},
		"property keys": {item("todo", map[string]any{"a": "1", "b": "2"}), item("todo", map[string]any{"b": "3", "c": "4"})},
		"last property": {item("todo", map[string]any{"a": "1"}), item("todo", nil)},
		"edge add":      {item("todo", nil, edge("c1", "one")), item("todo", nil, edge("c1", "one"), edge("c2", "two"))},
		"edge del":      {item("todo", nil, edge("c1", "one"), edge("c2", "two")), item("todo", nil, edge("c2", "two"))},
		"edge change":   {item("todo", nil, edge("c1", "one"), edge("c2", "two")), item("todo", nil, edge("c1", "uno"), edge("c2", "two"))},
		"last edge":     {item("todo", nil, edge("c1", "one")), item("todo", nil)},
		"edge reorder":  {item("todo", nil, edge("c1", "one"), edge("c2", "two")), item("todo", nil, edge("c2", "two"), edge("c1", "one"))},
		"repeated edge": {item("todo", nil, edge("c1", "one")), item("todo", nil, edge("c1", "one"), edge("c1", "one"))},
		"delete":        {item("todo", nil), nil},
		"same":          {item("todo", nil, edge("c1", "one")), item("todo", nil, edge("c1", "one"))},
	}
	for name, c := range cases {
		ops := Diff(c[0], c[1])
		if got := Apply(c[0], ops); !reflect.DeepEqual(got, c[1]) {
			t.Errorf("%s: apply gave %v, want %v (ops %+v)", name, got, c[1], ops)
		}
		if name == "same" && len(ops) != 0 {
			t.Errorf("same: want no ops, got %+v", ops)
		}
	}
}

func TestDiff_UsesPerKeyAndPerEdgeOps(t *testing.T) {
	ops := Diff(item("todo", map[string]any{"a": "1", "b": "2"}, edge("c1", "one")),
		item("todo", map[string]any{"a": "1", "b": "3"}, edge("c1", "one"), edge("c2", "two")))
	if len(ops) != 2 {
		t.Fatalf("want 2 ops, got %+v", ops)
	}
	if ops[0].Kind != KindEdgeAdd || ops[0].Field != "committed_in" || ops[0].Key != "c2" {
		t.Errorf("edge op = %+v", ops[0])
	}
	if ops[1].Kind != KindSet || ops[1].Field != "properties" || ops[1].Key != "b" {
		t.Errorf("property op = %+v", ops[1])
	}
}

func TestRecord_ReplayFollowsEveryWrite(t *testing.T) {
	store := t.TempDir()
	states := []map[string]any{
		item("todo", nil),
		item("in-progress", map[string]any{"a": "1"}),
		item("in-progress", map[string]any{"a": "1"}, edge("c1", "one")),
		item("done", nil, edge("c2", "two")),
	}
	for i, s := range states {
		if n, err := Record(store, "feat-1", s); err != nil || n == 0 {
			t.Fatalf("write %d: n=%d err=%v", i, n, err)
		}
		if ok, err := Check(store, "feat-1", s); err != nil || !ok {
			t.Fatalf("write %d: check ok=%v err=%v", i, ok, err)
		}
	}
	if n, err := Record(store, "feat-1", states[3]); err != nil || n != 0 {
		t.Errorf("an unchanged state wrote %d op(s), err=%v", n, err)
	}
	changes, err := Load(store, "feat-1")
	if err != nil || len(changes) != len(states) {
		t.Fatalf("want %d changes, got %d (err=%v)", len(states), len(changes), err)
	}
	for i := 1; i < len(changes); i++ {
		if changes[i].Clock <= changes[i-1].Clock {
			t.Errorf("clock %q does not follow %q", changes[i].Clock, changes[i-1].Clock)
		}
		if changes[i].Replica != changes[0].Replica {
			t.Errorf("replica changed between writes")
		}
	}
	if _, err := Record(store, "feat-1", nil); err != nil {
		t.Fatal(err)
	}
	if changes, _ = Load(store, "feat-1"); Replay(changes) != nil {
		t.Errorf("a deleted record still replays to a state")
	}
}

// Two copies of a store that change different parts of one record keep both
// changes once each holds the other's files.
func TestReplay_MergesChangesFromTwoCopies(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	base := item("todo", map[string]any{"a": "1"})
	if _, err := Record(a, "feat-1", base); err != nil {
		t.Fatal(err)
	}
	copyChanges(t, a, b)
	if _, err := Record(a, "feat-1", item("done", map[string]any{"a": "1"})); err != nil {
		t.Fatal(err)
	}
	if _, err := Record(b, "feat-1", item("todo", map[string]any{"a": "1", "b": "2"}, edge("c1", "one"))); err != nil {
		t.Fatal(err)
	}
	copyChanges(t, a, b)
	copyChanges(t, b, a)
	want := item("done", map[string]any{"a": "1", "b": "2"}, edge("c1", "one"))
	for name, store := range map[string]string{"a": a, "b": b} {
		changes, err := Load(store, "feat-1")
		if err != nil || len(changes) != 3 {
			t.Fatalf("%s: want 3 changes, got %d (err=%v)", name, len(changes), err)
		}
		if got := Replay(changes); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: replay = %v, want %v", name, got, want)
		}
	}
}

func copyChanges(t *testing.T, from, to string) {
	t.Helper()
	src, dst := Dir(from, "feat-1"), Dir(to, "feat-1")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, e.Name()), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNextClock_NeverGoesBack(t *testing.T) {
	now := time.UnixMilli(1_700_000_000_000)
	first := nextClock("", now)
	if first != "1700000000000-0000" {
		t.Fatalf("first = %q", first)
	}
	same := nextClock(first, now)
	behind := nextClock(same, now.Add(-time.Hour))
	ahead := nextClock(behind, now.Add(time.Second))
	if !(first < same && same < behind && behind < ahead) {
		t.Errorf("clocks out of order: %q %q %q %q", first, same, behind, ahead)
	}
}
