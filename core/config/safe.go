package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Marks stand for what is not shown. A mark that starts with hiddenStart has
// lost its value: only the live file has it. The two path marks are reversible.
const (
	hiddenStart = "<hidden: "
	markStart   = "<wipnote:"
	homeMark    = markStart + "home>"
	projectMark = markStart + "project>"
	urlMark     = hiddenStart + "url part>"
	rulesMark   = hiddenStart + "rule arguments>"
)

var valueMark = regexp.MustCompile(`^<hidden: (?:string|number|boolean|null|array, \d{1,6} items|object, \d{1,6} keys)>$`)

// safe is the one decision on what may be shown and stored. Show, list, diff
// and the history all call it. Applied to its own result it changes nothing,
// which is how the history checks what it is given.
func (l lens) safe(src source, data []byte) ([]byte, error) {
	if src.kind == hookKind {
		return nil, errHookScript
	}
	l = l.forFile(src)
	if !src.json() {
		return l.document(data)
	}
	value, err := decodeJSON(data)
	if err != nil {
		return nil, err
	}
	if src.kind == "state" {
		if value, err = stateOnly(value); err != nil {
			return nil, err
		}
	}
	known, ok := safeKeys[src.kind]
	if !ok {
		known = fields(nil) // key names only
	}
	return encodeJSON(l.value(known, value))
}

var errHookScript = errors.New("is a hook script; wipnote lists it and never shows or stores its content")

// live is safe for the content of a settings file. A file that already holds
// one of the marks is refused, because a rollback would replace the mark.
func (l lens) live(src source, data []byte) ([]byte, error) {
	if src.json() {
		if value, err := decodeJSON(data); err == nil && holdsMark(value, hiddenStart, markStart) {
			return nil, errors.New("holds a mark that wipnote uses for hidden values")
		}
	} else if line := lineOf(string(data), func(s string) bool { return containsAny(s, hiddenStart, markStart) }); line > 0 {
		return nil, unsafeLine{line, "holds a mark that wipnote uses for hidden values"}
	}
	return l.safe(src, data)
}

func stateOnly(value any) (any, error) {
	object, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("expected a JSON object")
	}
	part := map[string]any{}
	if v, ok := object[stateKey]; ok {
		part[stateKey] = v
	}
	return part, nil
}

func (l lens) value(r rule, value any) any {
	switch v := value.(type) {
	case bool:
		if r.how == flag {
			return v
		}
	case json.Number:
		if r.how == number {
			return v
		}
	case string:
		return l.str(r, v)
	case []any:
		if r.how == list {
			out := make([]any, len(v))
			for i, item := range v {
				out[i] = l.value(*r.each, item)
			}
			return out
		}
	case map[string]any:
		if r.how == object || r.how == dictionary {
			return l.object(r, v)
		}
	}
	return mark(value)
}

func (l lens) object(r rule, v map[string]any) any {
	out := make(map[string]any, len(v))
	for key, item := range v {
		sub, known := r.fields[key]
		if !known && !l.name(key) {
			return mark(v) // the key name itself is not safe
		}
		if r.how == dictionary {
			sub = *r.each
		}
		out[key] = l.value(sub, item)
	}
	return out
}

func (l lens) str(r rule, v string) any {
	if pattern, ok := patterns[r.how]; ok && l.passes(pattern, v) {
		return v
	}
	switch r.how {
	case link:
		if text, ok := l.link(v); ok {
			return text
		}
	case permission:
		return l.permission(v)
	}
	return mark(v)
}

// patterns are for the kinds of text that is shown whole or not at all.
var patterns = map[how]*regexp.Regexp{word: safeWord, matcher: safeMatcher, moment: safeTime}

func mark(value any) string {
	switch v := value.(type) {
	case string:
		if valueMark.MatchString(v) {
			return v
		}
		return hiddenStart + "string>"
	case json.Number:
		return hiddenStart + "number>"
	case bool:
		return hiddenStart + "boolean>"
	case []any:
		return fmt.Sprintf("%sarray, %d items>", hiddenStart, len(v))
	case map[string]any:
		return fmt.Sprintf("%sobject, %d keys>", hiddenStart, len(v))
	}
	return hiddenStart + "null>"
}

// holdsMark reports a string or a key name in value that contains a mark.
func holdsMark(value any, marks ...string) bool {
	switch v := value.(type) {
	case string:
		return containsAny(v, marks...)
	case []any:
		for _, item := range v {
			if holdsMark(item, marks...) {
				return true
			}
		}
	case map[string]any:
		for key, item := range v {
			if containsAny(key, marks...) || holdsMark(item, marks...) {
				return true
			}
		}
	}
	return false
}

func containsAny(s string, parts ...string) bool {
	for _, part := range parts {
		if strings.Contains(s, part) {
			return true
		}
	}
	return false
}
