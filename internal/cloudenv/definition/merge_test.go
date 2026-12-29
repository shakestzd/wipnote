package definition

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func names(commands []Command) string {
	var out []string
	for _, c := range commands {
		out = append(out, c.Name)
	}
	return strings.Join(out, " ")
}

// written is the file after a first run on an empty store.
func written(t *testing.T, derived Definition) File {
	t.Helper()
	f, _ := Merge(File{}, derived)
	return f
}

func TestMergeFirstRunTakesEverythingAndSaysSo(t *testing.T) {
	f, changes := Merge(File{}, valid())
	if !reflect.DeepEqual(f, File{Definition: valid(), Generated: valid()}) {
		t.Errorf("got %+v", f)
	}
	for _, want := range []string{`set name to "app"`, `set network to "limited"`, "added host npm.acme.dev", "added variable MODE", "added step go-mod-core", "added check apt"} {
		if !slices.Contains(changes, want) {
			t.Errorf("changes %q are missing %q", changes, want)
		}
	}
}

func TestMergeSecondRunChangesNothing(t *testing.T) {
	first := written(t, valid())
	f, changes := Merge(first, valid())
	if len(changes) > 0 || !reflect.DeepEqual(f, first) {
		t.Errorf("changes = %q, file = %+v", changes, f)
	}
}

func TestMergeKeepsWhatAPersonEdited(t *testing.T) {
	f := written(t, valid())
	f.Name, f.Network = "mine", "full"
	f.Hosts = append(f.Hosts, "extra.dev")
	f.Variables = map[string]string{"MODE": "debug", "NOTE": "a # b", "MINE": "1"} // EMPTY deleted
	f.Steps = []Command{{Name: "first", Run: "true"}, f.Steps[0], {Name: "go-mod-core", Dir: "core", Run: "go mod download -x"}}
	f.Checks = nil
	person := f.Definition

	got, changes := Merge(f, valid())
	if len(changes) > 0 || !reflect.DeepEqual(got.Definition, person) {
		t.Errorf("changes = %q\ngot  %+v\nwant %+v", changes, got.Definition, person)
	}
}

func TestMergeFollowsTheProjectAndSaysWhatChanged(t *testing.T) {
	f := written(t, valid())
	f.Steps = append(f.Steps, Command{Name: "mine", Run: "true"})
	f.Variables["MODE"] = "debug"

	next := valid()
	next.Hosts = next.Hosts[:1]
	next.Variables = map[string]string{"MODE": "strict", "NOTE": "c"}
	next.Steps = []Command{next.Steps[0], {Name: "clone", Run: "git clone x"}, {Name: "go-mod-core", Dir: "core", Run: "go mod download -v"}}

	got, changes := Merge(f, next)
	want := []string{
		"removed host *.acme.io",
		"removed variable EMPTY",
		"kept your variable MODE; the project now asks for another value, see generated",
		"changed variable NOTE",
		"changed step go-mod-core",
		"added step clone",
	}
	if !reflect.DeepEqual(changes, want) {
		t.Errorf("changes = %q\nwant      %q", changes, want)
	}
	if got.Variables["MODE"] != "debug" || got.Generated.Variables["MODE"] != "strict" {
		t.Errorf("MODE = %q, generated %q", got.Variables["MODE"], got.Generated.Variables["MODE"])
	}
	if order := names(got.Steps); order != "apt clone go-mod-core mine" {
		t.Errorf("steps = %q", order)
	}
	if _, again := Merge(got, next); len(again) > 0 {
		t.Errorf("a repeat reports %q", again)
	}
}
