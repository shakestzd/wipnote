package config

import (
	"bytes"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"
)

// patch turns the value have, spelled b, into want. It writes only the parts
// that differ, so every other part keeps its order and its formatting.
type patch struct{ indent, line string }

func patchJSON(live []byte, have, want any) ([]byte, error) {
	body, start, indent, line := layout(live)
	next, err := patch{indent, line}.value(body, have, want)
	return splice(live, start, start+len(body), string(next)), err
}

func (p patch) value(b []byte, have, want any) ([]byte, error) {
	if reflect.DeepEqual(have, want) {
		return b, nil
	}
	switch now := have.(type) {
	case map[string]any:
		if next, ok := want.(map[string]any); ok {
			return p.object(b, now, next)
		}
	case []any:
		if next, ok := want.([]any); ok {
			return p.array(b, now, next)
		}
	}
	return p.encode(want, "")
}

// encode spells a new value. prefix is the indent of the line it starts on.
func (p patch) encode(value any, prefix string) ([]byte, error) {
	text, err := encodeJSON(value)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if p.line == "" {
		err = json.Compact(&out, text)
	} else {
		err = json.Indent(&out, bytes.TrimSpace(text), prefix, p.indent)
	}
	return bytes.ReplaceAll(out.Bytes(), []byte("\n"), []byte(p.line)), err
}

// itemPrefix is the indent of the members of b, or of the one to be added.
func (p patch) itemPrefix(b []byte, items []member) string {
	gap := ""
	if len(items) > 0 {
		gap = separator(b, items)
	} else if i := bytes.LastIndexByte(b, '\n'); i >= 0 {
		return string(b[i+1:len(b)-1]) + p.indent
	}
	return gap[strings.LastIndexByte(gap, '\n')+1:]
}

func (p patch) object(b []byte, have, want map[string]any) ([]byte, error) {
	items, err := members(b)
	if err != nil {
		return nil, err
	}
	// From the end, so the earlier positions stay right.
	for _, m := range slices.Backward(items) {
		next, keep := want[m.key]
		if !keep {
			continue
		}
		text, err := p.value(b[m.value:m.end], have[m.key], next)
		if err != nil {
			return nil, err
		}
		b = splice(b, m.value, m.end, string(text))
	}
	for _, key := range slices.Sorted(maps.Keys(have)) {
		if _, keep := want[key]; !keep {
			if b, err = dropWhere(b, func(_ int, m member) bool { return m.key == key }); err != nil {
				return nil, err
			}
		}
	}
	for _, key := range slices.Sorted(maps.Keys(want)) {
		if _, exists := have[key]; exists {
			continue
		}
		if items, err = members(b); err != nil {
			return nil, err
		}
		text, err := p.encode(want[key], p.itemPrefix(b, items))
		if err != nil {
			return nil, err
		}
		b = insertMember(b, items, key, string(text), p.indent)
	}
	return b, nil
}

func dropWhere(b []byte, match func(int, member) bool) ([]byte, error) {
	items, err := members(b)
	for i, m := range items {
		if match(i, m) {
			return dropMember(b, items, i), nil
		}
	}
	return b, err
}

// array changes the items between the equal start and the equal end.
func (p patch) array(b []byte, have, want []any) ([]byte, error) {
	start := 0
	for start < len(have) && start < len(want) && reflect.DeepEqual(have[start], want[start]) {
		start++
	}
	oldEnd, newEnd := len(have), len(want)
	for oldEnd > start && newEnd > start && reflect.DeepEqual(have[oldEnd-1], want[newEnd-1]) {
		oldEnd, newEnd = oldEnd-1, newEnd-1
	}
	items, err := members(b)
	if err != nil {
		return nil, err
	}
	both := min(oldEnd, newEnd)
	for i := both - 1; i >= start; i-- {
		text, err := p.value(b[items[i].value:items[i].end], have[i], want[i])
		if err != nil {
			return nil, err
		}
		b = splice(b, items[i].value, items[i].end, string(text))
	}
	for i := oldEnd - 1; i >= both; i-- {
		if b, err = dropWhere(b, func(at int, _ member) bool { return at == i }); err != nil {
			return nil, err
		}
	}
	for i := both; i < newEnd; i++ {
		if b, err = p.insertItem(b, i, want[i]); err != nil {
			return nil, err
		}
	}
	return b, nil
}

func (p patch) insertItem(b []byte, at int, value any) ([]byte, error) {
	items, err := members(b)
	if err != nil {
		return nil, err
	}
	text, err := p.encode(value, p.itemPrefix(b, items))
	if err != nil {
		return nil, err
	}
	if at >= len(items) {
		return insertMember(b, items, "", string(text), p.indent), nil
	}
	gap := separator(b, items)
	if len(items) == 1 && gap == "" {
		gap = " "
	}
	return splice(b, items[at].start, items[at].start, string(text)+","+gap), nil
}
