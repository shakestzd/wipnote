package config

import (
	"errors"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// discover lists every settings file, sorted by path.
func (c Config) discover() ([]Entry, error) {
	d := discovery{c, map[string]Entry{}}
	for _, src := range sources {
		if c.root(src.scope).real != "" {
			d.scan(src)
		}
	}
	d.imports()
	entries := make([]Entry, 0, len(d.entries))
	for _, e := range d.entries {
		if e.Scope == projectScope && e.rel == localSettings {
			e.Writer = localWriter(c.project)
		}
		entries = append(entries, e)
	}
	slices.SortFunc(entries, func(a, b Entry) int { return strings.Compare(a.Path, b.Path) })
	return entries, markTracked(entries)
}

func importable(rel string) bool {
	switch path.Ext(rel) {
	case ".md", ".json", ".txt":
		return true
	}
	return false
}

// imports follows the @path words of the user's instructions.
func (d discovery) imports() {
	p := d.c.home.place()
	for pending := []string{memoryFile}; len(pending) > 0; pending = pending[1:] {
		data, err := p.read(pending[0])
		if err != nil {
			continue // its own entry has the error
		}
		for _, word := range strings.Fields(string(data)) {
			target, ok := strings.CutPrefix(word, "@")
			target = strings.TrimRight(target, ",.;)")
			if !ok || !importable(target) {
				continue
			}
			if below, ok := strings.CutPrefix(target, "~/"); ok {
				target = filepath.Join(d.c.home.given, below)
			} else if !filepath.IsAbs(target) {
				target = filepath.Join(d.c.home.given, path.Dir(pending[0]), target)
			}
			if _, seen := d.entries[filepath.Clean(target)]; seen {
				continue
			}
			rel := d.c.home.rel(filepath.Clean(target))
			if rel == "" {
				continue // outside the home folder: not a file for wipnote to read
			}
			d.add(source{scope: userScope, kind: importKind, writer: "person"}, rel, p.stat(rel))
			if path.Ext(rel) == ".md" {
				pending = append(pending, rel)
			}
		}
	}
}

func (c Config) read(e Entry) ([]byte, error) { return c.root(e.Scope).place().read(e.rel) }

// safe is what may be shown and stored of e's live content.
func (c Config) safe(e Entry, live []byte) ([]byte, error) {
	out, err := c.lens(e.Scope).live(e.src, live)
	return out, e.wrap(err)
}

func (c Config) readSafe(e Entry) ([]byte, error) {
	if e.Error != "" {
		return nil, fileError{e.Path, 0, e.Error}
	}
	live, err := c.read(e)
	if err != nil {
		return nil, e.wrap(err)
	}
	return c.safe(e, live)
}

// List names every settings file. A file that cannot be shown has an Error,
// except a hook script, which is never shown.
func (c Config) List() ([]Entry, error) {
	entries, err := c.discover()
	for i, e := range entries {
		var reason fileError
		if _, readErr := c.readSafe(e); e.Error == "" && errors.As(readErr, &reason) && e.Kind != hookKind {
			entries[i].Error = reason.reason()
		}
	}
	return entries, err
}

// find is the entry that arg names, when the file exists.
func (c Config) find(arg string) (Entry, error) {
	src, rel, err := c.locate(arg)
	if err != nil {
		return Entry{}, err
	}
	want := c.entry(src, rel).Path
	entries, err := c.discover()
	if err != nil {
		return Entry{}, err
	}
	for _, e := range entries {
		if e.Path == want {
			if e.Error != "" {
				return Entry{}, fileError{e.Path, 0, e.Error}
			}
			return e, nil
		}
	}
	return Entry{}, errNoEntry
}

var errNoEntry = errors.New("no settings file at this path (see wipnote config list)")

// Show returns one settings file with the unsafe values hidden.
func (c Config) Show(arg string) ([]byte, error) {
	e, err := c.find(arg)
	if err != nil {
		return nil, err
	}
	return c.readSafe(e)
}
