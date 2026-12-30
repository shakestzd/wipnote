package config

import (
	"errors"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/core/claudesettings"
)

// discover lists every settings file, sorted by path.
func (c Config) discover() ([]Entry, error) {
	d := discovery{c, map[string]Entry{}}
	for _, src := range sources {
		if src.scope == userScope || c.project.real != "" {
			d.scan(src)
		}
	}
	d.imports()
	entries := make([]Entry, 0, len(d.entries))
	for _, e := range d.entries {
		if e.Scope == projectScope && e.src.path == claudesettings.LocalFile {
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

// imports follows the @path words of the user's instructions, each file once,
// whether or not another source lists it.
func (d discovery) imports() {
	memory, _ := sourceFor(userScope, memoryFile)
	start := d.c.entry(memory, memoryFile)
	followed := map[string]bool{start.Path: true}
	for pending := []Entry{start}; len(pending) > 0; pending = pending[1:] {
		data, err := pending[0].read()
		if err != nil {
			continue // its own entry has the error
		}
		for _, word := range strings.Fields(string(data)) {
			target, ok := d.c.importTarget(filepath.Dir(pending[0].Path), word)
			rel := d.c.home.rel(target)
			if !ok || rel == "" {
				continue // a file outside the home folder is not for wipnote to read
			}
			e := d.c.entry(importSource, rel)
			if followed[e.Path] {
				continue
			}
			followed[e.Path] = true
			d.add(importSource, rel)
			if path.Ext(rel) == ".md" {
				pending = append(pending, e)
			}
		}
	}
}

// importTarget is the file that word names in a file of dir.
func (c Config) importTarget(dir, word string) (string, bool) {
	target, ok := strings.CutPrefix(word, "@")
	target = strings.TrimRight(target, ",.;)")
	if !ok || !importable(target) {
		return "", false
	}
	if below, ok := strings.CutPrefix(target, "~/"); ok {
		return filepath.Join(c.home.given, below), true
	}
	if filepath.IsAbs(target) {
		return filepath.Clean(target), true
	}
	return filepath.Join(dir, target), true
}

func (e Entry) read() ([]byte, error) { return e.root.place().read(e.name) }

// safe is what may be shown and stored of e's live content.
func (c Config) safe(e Entry, live []byte) ([]byte, error) {
	out, err := c.lens(e.Scope).live(e.src, live)
	return out, e.wrap(err)
}

func (c Config) readSafe(e Entry) ([]byte, error) {
	if e.Error != "" {
		return nil, fileError{e.Path, 0, e.Error}
	}
	if e.Kind == hookKind {
		return nil, e.wrap(errHookScript)
	}
	live, err := e.read()
	if err != nil {
		return nil, e.wrap(err)
	}
	return c.safe(e, live)
}

// List names every settings file. A file that cannot be shown has an Error,
// except a hook script, which is never shown and so not read.
func (c Config) List() ([]Entry, error) {
	entries, err := c.discover()
	for i, e := range entries {
		if e.Kind == hookKind {
			continue
		}
		var reason fileError
		if _, readErr := c.readSafe(e); e.Error == "" && errors.As(readErr, &reason) {
			entries[i].Error = reason.reason()
		}
	}
	return entries, err
}

// find is the entry that arg names, when the file exists. It looks at no other
// file, except that an import counts only when the instructions name it.
func (c Config) find(arg string) (Entry, error) {
	src, rel, err := c.locate(arg)
	if err != nil {
		return Entry{}, err
	}
	d := discovery{c, map[string]Entry{}}
	if src.kind == importKind {
		d.imports()
	} else {
		d.add(src, rel)
	}
	e, exists := d.entries[c.entry(src, rel).Path]
	switch {
	case !exists:
		return Entry{}, errNoEntry
	case e.Error != "":
		return Entry{}, fileError{e.Path, 0, e.Error}
	}
	return e, nil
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
