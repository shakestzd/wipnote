package config

import (
	"errors"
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
// file.
func (c Config) find(arg string) (Entry, error) {
	src, rel, err := c.locate(arg)
	if err != nil {
		return Entry{}, err
	}
	d := discovery{c, map[string]Entry{}}
	d.add(src, rel)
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
