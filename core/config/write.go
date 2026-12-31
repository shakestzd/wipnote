package config

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"path"
	"strings"
)

// Edit is one change to one settings file.
type Edit struct {
	Verb    string // set, unset, add, remove, create, replace or delete
	Path    string
	Key     string // with set, unset, add and remove
	Value   string // JSON with set, add and remove; the text with create and replace
	From    string // a file in the project or the home folder that gives Value
	Tracked bool   // allow a file that a git repository tracks
	Act
}

// Act says whether a change is written. Preview is what a dry run named: with
// it, the write refuses when it would no longer do what that dry run showed.
type Act struct {
	DryRun  bool
	Preview string
}

// Change is what a write did. Backup is a full copy of the file before it, or
// "" for a new file. Undo is the name that Undo takes. Preview is set by a dry
// run and names what it showed.
type Change struct{ Diff, Backup, Undo, Preview string }

// Write makes one change: under the lock, after a backup, and only when the
// file still holds what was read.
func (c Config) Write(edit Edit) (Change, error) {
	unlock, err := c.lockUnless(edit.DryRun)
	if err != nil {
		return Change{}, err
	}
	defer unlock()
	e, err := c.target(edit)
	if err != nil {
		return Change{}, err
	}
	var live []byte
	if edit.Verb != "create" {
		if live, err = e.read(); err != nil {
			return Change{}, e.wrap(err)
		}
	}
	if edit.From != "" {
		if edit.Value, err = c.input(edit.From); err != nil {
			return Change{}, err
		}
	}
	next, nothing, err := edit.apply(e, live)
	if err != nil {
		return Change{}, e.wrap(err)
	}
	if nothing != "" {
		return Change{Diff: nothing + "\n"}, nil
	}
	return c.change(e, edit.title(c.storedName(e.src, e.src.path), e.Kind), live, next, edit.Act)
}

// title is the version message. It names a key only when the safe list has
// every part of it, because any other name is the person's own text.
func (edit Edit) title(name, kind string) string {
	title := edit.Verb + " " + name
	if edit.Key == "" {
		return title
	}
	keys, _ := keyPath(edit.Key) // apply has checked it
	r := safeKeys[kind]
	for _, key := range keys {
		sub, known := r.fields[key]
		if !known {
			return title + ": one hidden key"
		}
		r = sub
	}
	return title + " " + strings.Join(keys, ".")
}

// input reads the file for --from. It goes through place like every other
// file, so a link and a path outside the two folders are refused.
func (c Config) input(from string) (string, error) {
	arg := c.absolute(from)
	for _, f := range []folder{c.project, c.home} {
		if rel := f.rel(arg); rel != "" {
			data, err := f.place().read(rel)
			if err != nil {
				return "", fileError{arg, 0, errorText(err)}
			}
			return string(data), nil
		}
	}
	return "", fileError{arg, 0, "the content must come from a file in the project or the home folder"}
}

func (c Config) lockUnless(dryRun bool) (func(), error) {
	if dryRun {
		return func() {}, c.usualFolder()
	}
	return c.lock()
}

// target finds the file and refuses a verb that does not fit it.
func (c Config) target(edit Edit) (Entry, error) {
	if edit.Verb == "create" {
		e, err := c.newFile(edit.Path, edit.Tracked)
		if err == nil && (!e.src.creatable || path.Ext(e.src.path) != ".md") {
			err = errors.New("a new file must be a rule, a skill, an agent or a command")
		}
		return e, err
	}
	e, err := c.findTracked(edit.Path)
	if err != nil {
		return Entry{}, err
	}
	switch edit.Verb {
	case "replace", "delete":
		if e.Format == "json" || e.Kind == hookKind {
			return Entry{}, e.wrap(errors.New("only a text file such as a rule or a skill can be replaced or deleted"))
		}
	case "set", "unset", "add", "remove":
		if e.Kind != "settings" && e.Kind != "mcp" && e.Kind != "state" {
			return Entry{}, e.wrap(errors.New("is not a JSON settings file"))
		}
		if keys, err := keyPath(edit.Key); e.Kind == "state" && (err != nil || keys[0] != stateKey) {
			return Entry{}, e.wrap(errors.New("only " + stateKey + " can be edited here"))
		}
	default:
		return Entry{}, fmt.Errorf("unknown change %q", edit.Verb)
	}
	return e, e.refuseTracked(edit.Tracked)
}

// findTracked is find for a file that may change, so it asks git about it.
func (c Config) findTracked(arg string) (Entry, error) {
	e, err := c.find(arg)
	if err != nil {
		return Entry{}, err
	}
	return e.askGit()
}

func (e Entry) askGit() (Entry, error) {
	one := []Entry{e}
	err := markTracked(one)
	return one[0], err
}

func (e Entry) refuseTracked(allowed bool) error {
	if e.Tracked && !allowed {
		return e.wrap(errors.New("a git repository tracks this file; add --tracked to change it"))
	}
	return nil
}

// newFile is the entry for a file that does not exist yet.
func (c Config) newFile(arg string, tracked bool) (Entry, error) {
	src, rel, err := c.locate(arg)
	if err != nil {
		return Entry{}, err
	}
	e := c.entry(src, rel)
	if err := e.root.place().stat(e.name); err == nil {
		return Entry{}, e.wrap(errors.New("already exists"))
	} else if !missing(err) {
		return Entry{}, e.wrap(err)
	}
	if e, err = e.askGit(); err != nil {
		return Entry{}, err
	}
	return e, e.refuseTracked(tracked)
}

// apply computes the new content. A nil content deletes the file.
func (edit Edit) apply(e Entry, live []byte) (next []byte, nothing string, err error) {
	switch {
	case edit.Verb == "delete":
		return nil, "", nil
	case e.Format == "json":
		return editJSON(live, edit.Verb, edit.Key, edit.Value)
	}
	return []byte(edit.Value), "", nil
}

// change is the only way to write a settings file. A nil live creates it, and
// a nil next deletes it. Content that cannot be shown is not written either,
// because nobody could see what changed.
func (c Config) change(e Entry, title string, live, next []byte, act Act) (Change, error) {
	before, after, err := c.safePair(e, live, next)
	if err != nil {
		return Change{}, err
	}
	if (live == nil) == (next == nil) && bytes.Equal(live, next) {
		return Change{Diff: "unchanged\n"}, nil
	}
	name := c.storedName(e.src, e.src.path)
	if err := c.checkVersion(map[string][]byte{name: after}, title); err != nil {
		return Change{}, e.wrap(fmt.Errorf("no version can hold this change, so nothing was written: %w", err))
	}
	done := Change{Diff: lineDiff(e.Path, before, after)}
	preview := previewID(e, live, done.Diff)
	if act.DryRun {
		done.Preview = preview
		return done, nil
	}
	if err := act.agrees(preview); err != nil {
		return Change{}, e.wrap(err)
	}
	h, err := c.openHistory(true)
	if err != nil {
		return Change{}, err
	}
	if done.Undo, done.Backup, err = c.backup(e, live, next); err != nil {
		return Change{}, fmt.Errorf("no backup, so nothing was written: %w", err)
	}
	if live != nil {
		if _, err = h.commit(map[string][]byte{name: before}, "Before "+title, "external", false); err != nil {
			done.Undo = ""
			return done, err
		}
	}
	if err := e.root.place().put(e, live, next); err != nil {
		done.Undo = ""
		return done, e.wrap(err)
	}
	if _, err = h.commit(map[string][]byte{name: after}, title, "wipnote", true); err != nil {
		return done, fmt.Errorf("the file was changed, but the version was not saved: %w", err)
	}
	return done, nil
}

// safePair is what may be shown of both contents. A nil one stays nil.
func (c Config) safePair(e Entry, live, next []byte) (before, after []byte, err error) {
	if live != nil {
		if before, err = c.safe(e, live); err != nil {
			return nil, nil, err
		}
	}
	if next != nil {
		if after, err = c.safe(e, next); err != nil {
			return nil, nil, fmt.Errorf("the new content: %w", err)
		}
	}
	return before, after, nil
}

func (act Act) agrees(preview string) error {
	if act.Preview == "" || act.Preview == preview {
		return nil
	}
	return errors.New("the file changed after the preview, so nothing was written; preview the change again")
}

// previewID names what a dry run showed. An edit of another part of a JSON file
// leaves the name as it is, because Claude Code writes its own state at any
// time. A text file is written whole, so there each edit counts.
func previewID(e Entry, live []byte, diff string) string {
	if e.Format == "json" {
		return hash(diff)
	}
	return hash(diff + string(live))
}

func (p place) put(e Entry, live, next []byte) error {
	switch {
	case live == nil:
		return p.create(e.name, next, cmp.Or(e.mode, privateMode))
	case next == nil:
		return p.remove(e.name, live)
	}
	return p.replace(e.name, live, next)
}
