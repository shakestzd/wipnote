package config

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

type Writer struct {
	Versions
	DryRun, Tracked bool
}

type Change struct{ Diff, Backup string }

func (w Writer) Set(path, key, jsonValue string) (Change, error) {
	return w.write("set", path, key, jsonValue)
}
func (w Writer) Unset(path, key string) (Change, error) { return w.write("unset", path, key, "") }
func (w Writer) Add(path, key, jsonValue string) (Change, error) {
	return w.write("add", path, key, jsonValue)
}
func (w Writer) Remove(path, key, jsonValue string) (Change, error) {
	return w.write("remove", path, key, jsonValue)
}
func (w Writer) Create(path, content string) (Change, error) {
	return w.write("create", path, "", content)
}
func (w Writer) Replace(path, content string) (Change, error) {
	return w.write("replace", path, "", content)
}
func (w Writer) Delete(path string) (Change, error) { return w.write("delete", path, "", "") }

func (w Writer) target(path string, create bool) (Entry, error) {
	entries, err := inventory(w.Home, w.Project)
	if err != nil {
		return Entry{}, err
	}
	for _, e := range entries {
		if e.Path == path {
			if create {
				return Entry{}, errors.New("file already exists")
			}
			return e, nil
		}
	}
	if create {
		for scope, root := range map[string]string{"user": w.Home, "project": w.Project} {
			rel, _ := filepath.Rel(filepath.Join(root, ".claude"), path)
			parts := strings.Split(filepath.ToSlash(rel), "/")
			if !filepath.IsLocal(rel) || len(parts) < 2 || filepath.Ext(path) != ".md" {
				continue
			}
			dir := parts[0]
			if scope == "project" && dir == "rules" || scope == "user" && (dir == "agents" || dir == "commands") || dir == "skills" && len(parts) == 3 && parts[2] == "SKILL.md" {
				if err := checkPath(root, path); err != nil {
					return Entry{}, err
				}
				tracked, err := trackedFile(path)
				return Entry{root: root, Path: path, Scope: scope, Kind: dir, Format: "markdown", Tracked: tracked}, err
			}
		}
	}
	return Entry{}, errors.New("path outside writable config inventory")
}

func (w Writer) validate(e Entry, verb, key string) error {
	if e.Tracked && !w.Tracked {
		return errors.New("tracked file requires --tracked")
	}
	if err := checkPath(e.root, e.Path); err != nil {
		return err
	}
	switch verb {
	case "replace", "delete", "create":
		if e.Format == "json" || e.Kind == "hook" {
			return errors.New("expected text config file")
		}
	default:
		if e.Kind != "settings" && e.Kind != "mcp" && e.Kind != "state" {
			return errors.New("expected JSON settings file")
		}
		if e.Kind == "state" {
			keys, err := keyPath(key)
			if err != nil || keys[0] != "mcpServers" {
				return errors.New("only mcpServers can be edited")
			}
		}
	}
	return nil
}

func (w Writer) write(verb, path, key, value string) (Change, error) {
	path = w.absolute(path)
	e, err := w.target(path, verb == "create")
	if err != nil {
		return Change{}, err
	}
	if err = w.validate(e, verb, key); err != nil {
		return Change{}, err
	}
	var live []byte
	if verb != "create" {
		live, err = e.raw()
		if err != nil {
			return Change{}, err
		}
	}
	next := []byte(value)
	var msg string
	if e.Format == "json" {
		next, msg, err = editJSON(live, verb, key, value)
		if err != nil {
			return Change{}, err
		}
	} else if hasMarker(value) {
		return Change{}, errors.New("refusing secret marker")
	}
	if msg != "" {
		return Change{Diff: msg + "\n"}, nil
	}
	if verb != "create" && verb != "delete" && bytes.Equal(live, next) {
		return Change{Diff: "unchanged\n"}, nil
	}
	before, err := e.filtered(live)
	if err != nil {
		return Change{}, err
	}
	after, err := e.filtered(next)
	if err != nil {
		return Change{}, err
	}
	change := Change{Diff: writeDiff(path, before, after)}
	if w.DryRun {
		return change, nil
	}
	return w.persist(change, e, verb, key, live, next)
}

func (w Writer) persist(change Change, e Entry, verb, key string, live, next []byte) (Change, error) {
	path := e.Path
	var err error
	if w.Store == nil {
		w.Store, err = Open(filepath.Join(w.Home, ".wipnote", "config"))
		if err != nil {
			return Change{}, err
		}
	}
	if verb != "create" {
		change.Backup, err = w.backup(live)
		if err != nil {
			return Change{}, err
		}
	}
	message := strings.TrimSpace(verb + " " + w.name(path, e.Scope) + " " + key)
	if _, err = w.record(e, "Before "+message, "external", live); err != nil {
		return change, err
	}
	if err = e.apply(verb, live, next); err != nil {
		return change, err
	}
	changed, err := w.record(e, message, "wipnote", next)
	if err == nil && !changed {
		_, err = w.git(nil, "commit", "--allow-empty", "--no-gpg-sign", "-q", "-m", message+"\n\nSource: wipnote")
	}
	return change, err
}

// Explicit tracked edits include the selected file alongside its untracked peers.
func (w Writer) record(e Entry, message, source string, data []byte) (bool, error) {
	if !e.Tracked {
		return w.snapshot(message, source, map[string][]byte{e.Path: data})
	}
	entries, err := inventory(w.Home, w.Project)
	if err != nil {
		return false, err
	}
	scope, err := storeScope(w.name(e.Path, e.Scope))
	if err != nil {
		return false, err
	}
	var files []StoreEntry
	for _, item := range entries {
		if item.Scope != e.Scope || item.Tracked && item.Path != e.Path {
			continue
		}
		var b []byte
		if item.Path == e.Path {
			b, err = item.filtered(data)
		} else {
			b, err = item.read()
		}
		if err != nil {
			return false, err
		}
		files = append(files, StoreEntry{w.name(item.Path, item.Scope), b})
	}
	return w.SaveScope(scope, files, message, source)
}

func writeDiff(path string, before, after []byte) string {
	lines := func(b []byte) []string {
		if len(b) == 0 {
			return nil
		}
		rows := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
		if b[len(b)-1] != '\n' {
			rows[len(rows)-1] += "\n\\ No newline at end of file"
		}
		return rows
	}
	a, b := lines(before), lines(after)
	start := 1
	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		a, b = a[1:], b[1:]
		start++
	}
	for len(a) > 0 && len(b) > 0 && a[len(a)-1] == b[len(b)-1] {
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	var out strings.Builder
	fmt.Fprintf(&out, "--- %s\n+++ %s\n", path, path)
	if len(a)+len(b) == 0 {
		return out.String() + "No visible change after filtering.\n"
	}
	offset := func(n int) int {
		if n == 0 {
			return start - 1
		}
		return start
	}
	fmt.Fprintf(&out, "@@ -%d,%d +%d,%d @@\n", offset(len(a)), len(a), offset(len(b)), len(b))
	for _, s := range a {
		fmt.Fprintln(&out, "-"+s)
	}
	for _, s := range b {
		fmt.Fprintln(&out, "+"+s)
	}
	return out.String()
}
