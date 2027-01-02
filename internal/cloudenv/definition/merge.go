package definition

import (
	"fmt"
	"maps"
	"slices"
)

// Merge brings a stored file up to date with derived, what the project's
// files call for now. A part the person changed, added or deleted stays as
// they left it; every other part follows the project. It returns the new file
// and one line for each change.
func Merge(stored File, derived Definition) (File, []string) {
	mine, base := stored.Definition, stored.Generated
	var m merger
	out := Definition{
		Name:      m.scalar("name", mine.Name, base.Name, derived.Name),
		Network:   m.scalar("network", mine.Network, base.Network, derived.Network),
		Hosts:     fromEntries(m.entries("host", hostEntries(mine), hostEntries(base), hostEntries(derived)), entryName),
		Variables: map[string]string{},
	}
	for _, v := range m.entries("variable", variableEntries(mine), variableEntries(base), variableEntries(derived)) {
		out.Variables[v.name] = v.value.Run
	}
	out.Steps = fromEntries(m.entries("step", commandEntries(mine.Steps), commandEntries(base.Steps), commandEntries(derived.Steps)), entryValue)
	out.Checks = fromEntries(m.entries("check", commandEntries(mine.Checks), commandEntries(base.Checks), commandEntries(derived.Checks)), entryValue)
	stored.Definition, stored.Generated = out, derived
	return stored, m.changes
}

// entry is one named part of a definition. A variable keeps its value in Run
// and a host is all name.
type entry struct {
	name  string
	value Command
}

func entryName(e entry) string   { return e.name }
func entryValue(e entry) Command { return e.value }

func hostEntries(d Definition) []entry {
	var out []entry
	for _, host := range d.Hosts {
		out = append(out, entry{name: host})
	}
	return out
}

func variableEntries(d Definition) []entry {
	var out []entry
	for _, name := range slices.Sorted(maps.Keys(d.Variables)) {
		out = append(out, entry{name, Command{Run: d.Variables[name]}})
	}
	return out
}

func commandEntries(commands []Command) []entry {
	var out []entry
	for _, c := range commands {
		out = append(out, entry{c.Name, c})
	}
	return out
}

func fromEntries[T any](entries []entry, get func(entry) T) []T {
	var out []T
	for _, e := range entries {
		out = append(out, get(e))
	}
	return out
}

// find returns the place of the entry called name, or -1.
func find(entries []entry, name string) int {
	return slices.IndexFunc(entries, func(e entry) bool { return e.name == name })
}

// merger collects the change lines.
type merger struct{ changes []string }

func (m *merger) say(format string, args ...any) {
	m.changes = append(m.changes, fmt.Sprintf(format, args...))
}

func (m *merger) keep(what string) {
	m.say("kept your %s; the project now asks for another value, see generated", what)
}

func (m *merger) scalar(what, mine, base, derived string) string {
	switch {
	case mine == derived:
		return mine
	case mine == base:
		m.say("set %s to %q", what, derived)
		return derived
	case base != derived:
		m.keep(what)
	}
	return mine
}

// entries merges one list. The person's order stands, and a new entry goes
// after the entry it follows in derived.
func (m *merger) entries(kind string, mine, base, derived []entry) []entry {
	var out []entry
	for _, e := range mine {
		b, d := find(base, e.name), find(derived, e.name)
		untouched := b >= 0 && base[b] == e
		what := kind + " " + e.name
		switch {
		case untouched && d < 0:
			m.say("removed %s", what)
			continue
		case untouched && derived[d] != e:
			m.say("changed %s", what)
			e = derived[d]
		case !untouched && b >= 0 && d >= 0 && derived[d] != base[b] && derived[d] != e:
			m.keep(what)
		}
		out = append(out, e)
	}
	for i, e := range derived {
		if find(out, e.name) >= 0 || find(base, e.name) >= 0 {
			continue // there already, or deleted by the person
		}
		at := 0
		for _, before := range derived[:i] {
			at = max(at, find(out, before.name)+1)
		}
		out = slices.Insert(out, at, e)
		m.say("added %s %s", kind, e.name)
	}
	return out
}
