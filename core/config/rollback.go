package config

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// Rollback writes the content that version holds for one file. The history
// has no hidden value, so each of them stays as it is in the live file. When
// that is not possible the rollback refuses and names the place.
func (c Config) Rollback(version, arg string, dryRun bool) (Change, error) {
	unlock, err := c.lockUnless(dryRun)
	if err != nil {
		return Change{}, err
	}
	defer unlock()
	h, err := c.openHistory(false)
	if err != nil {
		return Change{}, err
	}
	e, err := c.findTracked(arg)
	if errors.Is(err, errNoEntry) {
		e, err = c.newFile(arg, false)
	}
	if err == nil && e.Tracked {
		err = e.wrap(errors.New("a git repository tracks this file, so use git to go back"))
	}
	if err != nil {
		return Change{}, err
	}
	name := c.storedName(e.src, e.src.path)
	old, err := h.get(version, name)
	if err != nil {
		return Change{}, err
	}
	var live []byte
	if err := e.root.place().stat(e.name); err == nil {
		if live, err = e.read(); err != nil {
			return Change{}, e.wrap(err)
		}
	} else if !missing(err) {
		return Change{}, e.wrap(err)
	}
	next, err := c.restore(e, old, live)
	if err != nil {
		return Change{}, e.wrap(err)
	}
	return c.change(e, "rollback "+name, live, next, dryRun)
}

// restore builds the content from the saved one and the live one, which is nil
// when the file is gone.
func (c Config) restore(e Entry, old, live []byte) ([]byte, error) {
	l := c.lens(e.Scope)
	if e.Format != "json" {
		return l.restoreText(string(old), string(live))
	}
	if live == nil {
		was, err := decodeJSON(old)
		if err != nil {
			return nil, err
		}
		return l.restoreWhole(e, was)
	}
	safe, err := c.safe(e, live)
	if err != nil {
		return nil, err
	}
	var parts [3]map[string]any
	for i, data := range [][]byte{old, safe, live} {
		value, err := decodeJSON(data)
		if err != nil {
			return nil, err
		}
		object, ok := value.(map[string]any)
		if !ok {
			return nil, errors.New("only a JSON object can be rolled back")
		}
		parts[i] = object
	}
	restored, err := l.restoreObject(parts[0], parts[1], parts[2], "")
	if err != nil {
		return nil, err
	}
	// A key that the version does not cover, as in the state file, stays.
	want := maps.Clone(parts[2])
	maps.DeleteFunc(want, func(key string, _ any) bool { _, covered := parts[1][key]; return covered })
	maps.Copy(want, restored)
	return patchJSON(live, parts[2], want)
}

// restoreWhole is for a file that is gone. Only a complete version can come
// back, because nothing else has the hidden values.
func (l lens) restoreWhole(e Entry, was any) ([]byte, error) {
	if e.Kind == "state" {
		return nil, errors.New("the file is gone, and a version holds only its " + stateKey)
	}
	if hidden := hiddenKeys(was, ""); len(hidden) > 0 {
		return nil, fmt.Errorf("the file is gone, and these values were never saved: %s", strings.Join(hidden, ", "))
	}
	return encodeJSON(l.expandValue(was))
}

// hiddenKeys names each key in value that holds a mark, in order.
func hiddenKeys(value any, at string) []string {
	object, ok := value.(map[string]any)
	if !ok {
		if holdsMark(value, hiddenStart) {
			return []string{cmp.Or(at, "the whole content")}
		}
		return nil
	}
	var found []string
	for _, key := range slices.Sorted(maps.Keys(object)) {
		found = append(found, hiddenKeys(object[key], strings.TrimPrefix(at+"."+key, "."))...)
	}
	return found
}

// destinations say where a server or a hook sends its hidden values.
var destinations = []string{"type", "command", "args", "url"}

// restoreObject builds the saved object out of its three views: old from the
// history, shown and raw from the live file. A hidden value is taken from raw.
func (l lens) restoreObject(old, shown, raw map[string]any, at string) (map[string]any, error) {
	if holdsMark(shown, hiddenStart) {
		for _, key := range destinations {
			if at != "" && !reflect.DeepEqual(old[key], shown[key]) {
				return nil, fmt.Errorf("%s.%s changed, and the hidden values beside it belong to the present one; change it by hand", at, key)
			}
		}
	}
	keys := maps.Clone(shown)
	maps.Copy(keys, old)
	out := map[string]any{}
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		place := strings.TrimPrefix(at+"."+key, ".")
		was, saved := old[key]
		now, exists := shown[key]
		switch {
		case saved && exists:
			value, err := l.restoreValue(was, now, raw[key], place)
			if err != nil {
				return nil, err
			}
			out[key] = value
		case saved && holdsMark(was, hiddenStart):
			return nil, fmt.Errorf("the value of %s was never saved, and the live file does not have it", place)
		case saved:
			out[key] = l.expandValue(was)
		case holdsMark(now, hiddenStart):
			return nil, fmt.Errorf("the live file has a hidden value at %s that this version does not; remove the key first", place)
		}
	}
	return out, nil
}

func (l lens) restoreValue(old, shown, raw any, at string) (any, error) {
	if reflect.DeepEqual(old, shown) {
		return raw, nil
	}
	a, isObject := old.(map[string]any)
	b, alsoObject := shown.(map[string]any)
	if isObject && alsoObject {
		live, _ := raw.(map[string]any)
		return l.restoreObject(a, b, live, at)
	}
	if holdsMark(old, hiddenStart) || holdsMark(shown, hiddenStart) {
		return nil, fmt.Errorf("%s differs and holds a hidden value; change it by hand", at)
	}
	return l.expandValue(old), nil
}

func (l lens) expandValue(value any) any {
	switch v := value.(type) {
	case string:
		return l.expand(v)
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = l.expandValue(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			out[key] = l.expandValue(item)
		}
		return out
	}
	return value
}

// restoreText gives back the saved text, never a mix with the live one. Only
// the project folder was replaced in a way that is exact. Any other part that
// the save took out makes the version incomplete, and a part that the filter
// hides in the live text would be lost, so both refuse.
func (l lens) restoreText(old, live string) ([]byte, error) {
	now, _ := l.text(live)
	if lines := hiddenLines(now); lines != "" {
		first, _, _ := strings.Cut(lines, ",")
		at, _ := strconv.Atoi(first)
		return nil, unsafeLine{at, "has a part that is never saved, so a rollback would lose it (all such places: " + lineWord(lines) + ")"}
	}
	if lines := hiddenLines(old); lines != "" {
		return nil, fmt.Errorf("the version is not complete: a part of %s was never saved", lineWord(lines))
	}
	return []byte(l.expand(old)), nil
}

// hiddenLines are the numbers of the lines with a mark other than the project's.
func hiddenLines(s string) string {
	var found []string
	for i, line := range strings.Split(s, "\n") {
		if containsAny(line, hiddenStart, homeMark) {
			found = append(found, strconv.Itoa(i+1))
		}
	}
	return strings.Join(found, ", ")
}

func lineWord(lines string) string {
	if strings.Contains(lines, ",") {
		return "lines " + lines
	}
	return "line " + lines
}
