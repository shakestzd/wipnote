package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"unicode/utf8"
)

type member struct {
	key               string
	start, value, end int
}

// Decode raw values so offsets refer to the original spelling and whitespace.
func members(b []byte) ([]member, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	opener, err := d.Token()
	if err != nil || opener != json.Delim('{') && opener != json.Delim('[') {
		return nil, errors.New("expected JSON container")
	}
	var items []member
	seen := map[string]bool{}
	for d.More() {
		m := member{start: int(d.InputOffset())}
		if len(items) > 0 {
			m.start = skipSpace(b, m.start+1)
		}
		if opener == json.Delim('{') {
			k, _ := d.Token()
			m.key = k.(string)
			if seen[m.key] {
				return nil, errors.New("duplicate JSON key")
			}
			seen[m.key] = true
		}
		var raw json.RawMessage
		if err := d.Decode(&raw); err != nil {
			return nil, errors.New("invalid JSON value")
		}
		m.end = int(d.InputOffset())
		m.value = m.end - len(raw)
		items = append(items, m)
	}
	return items, nil
}

func skipSpace(b []byte, i int) int {
	for i < len(b) && strings.ContainsRune(" \t\r\n", rune(b[i])) {
		i++
	}
	return i
}

func splice(b []byte, start, end int, value string) []byte {
	return []byte(string(b[:start]) + value + string(b[end:]))
}

func dropMember(b []byte, items []member, i int) []byte {
	start, end := items[i].start, items[i].end
	if i > 0 {
		start = items[i-1].end
	} else if len(items) > 1 {
		end = items[1].start
	}
	return splice(b, start, end, "")
}

func insertMember(b []byte, items []member, key, value, indent string) []byte {
	pos, gap, colon := 1, "", ":"
	if len(items) > 0 {
		first := items[0]
		pos = items[len(items)-1].end
		gap = string(b[1:first.start])
		if len(items) > 1 {
			gap = string(b[bytes.IndexByte(b[first.end:], ',')+first.end+1 : items[1].start])
		}
		if b[0] == '{' {
			field := b[first.start:first.value]
			colon = string(field[bytes.LastIndexByte(field, '"')+1:])
		}
		gap = "," + gap
	} else if bytes.Contains(b, []byte("\n")) {
		gap = string(b[1:len(b)-1]) + indent
		colon = ": "
	} else if len(b) > 2 {
		gap = " "
		colon = ": "
	}
	if b[0] == '{' {
		name, _ := json.Marshal(key)
		value = string(name) + colon + value
	}
	return splice(b, pos, pos, gap+value)
}

func jsonInput(raw string) (any, error) {
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	var value any
	if !utf8.ValidString(raw) || !json.Valid([]byte(raw)) || d.Decode(&value) != nil {
		return nil, errors.New("invalid JSON value")
	}
	return value, nil
}

func checkValue(raw string) error {
	if !utf8.ValidString(raw) || !json.Valid([]byte(raw)) {
		return errors.New("invalid JSON value")
	}
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	for {
		tok, err := d.Token()
		if err != nil {
			return nil
		}
		if s, ok := tok.(string); ok && hasMarker(s) {
			return errors.New("refusing secret marker")
		}
	}
}

type jsonEdit struct{ verb, value, indent, line string }

func (op jsonEdit) array(b []byte) ([]byte, string, error) {
	if b[0] != '[' {
		return nil, "", errors.New("expected an array")
	}
	items, err := members(b)
	if err != nil {
		return nil, "", err
	}
	want, _ := jsonInput(op.value)
	for i, m := range items {
		current, _ := jsonInput(string(b[m.value:m.end]))
		if reflect.DeepEqual(current, want) {
			if op.verb == "add" {
				return b, "value already present", nil
			}
			return dropMember(b, items, i), "", nil
		}
	}
	if op.verb == "remove" {
		return b, "value absent", nil
	}
	return insertMember(b, items, "", op.value, op.indent), "", nil
}

func (op jsonEdit) object(b []byte, keys []string) ([]byte, string, error) {
	if b[0] != '{' {
		return nil, "", errors.New("expected an object")
	}
	items, err := members(b)
	if err != nil {
		return nil, "", err
	}
	for i, m := range items {
		if m.key != keys[0] {
			continue
		}
		part := b[m.value:m.end]
		var result []byte
		var msg string
		switch {
		case len(keys) > 1:
			if op.line != "" {
				op.line += op.indent
			}
			result, msg, err = op.object(part, keys[1:])
		case op.verb == "unset":
			return dropMember(b, items, i), "", nil
		case op.verb == "set":
			result = []byte(op.value)
		default:
			result, msg, err = op.array(part)
		}
		return splice(b, m.value, m.end, string(result)), msg, err
	}
	if op.verb == "unset" || op.verb == "remove" {
		return b, "key absent", nil
	}
	value := op.value
	if op.verb == "add" {
		value = "[" + value + "]"
	}
	for i := len(keys) - 1; i > 0; i-- {
		base := "{}"
		if op.line != "" {
			base = "{" + op.line + strings.Repeat(op.indent, i) + "}"
		}
		value = string(insertMember([]byte(base), nil, keys[i], value, op.indent))
	}
	if len(b) == 2 && op.line != "" {
		b = []byte("{" + op.line + "}")
	}
	return insertMember(b, items, keys[0], value, op.indent), "", nil
}

func editJSON(live []byte, verb, key, value string) ([]byte, string, error) {
	if !utf8.Valid(live) || !json.Valid(live) {
		return nil, "", errors.New("invalid JSON file")
	}
	if verb != "unset" {
		if err := checkValue(value); err != nil {
			return nil, "", err
		}
	}
	keys, err := keyPath(key)
	if err != nil {
		return nil, "", err
	}
	body := bytes.TrimSpace(live)
	start := bytes.Index(live, body)
	indent := "  "
	if i := bytes.IndexByte(body, '\n'); i >= 0 && skipSpace(body, i+1) > i+1 {
		indent = string(body[i+1 : skipSpace(body, i+1)])
	}
	op := jsonEdit{verb: verb, value: strings.TrimSpace(value), indent: indent}
	if bytes.Contains(body, []byte("\n")) {
		op.line = "\n"
	}
	if bytes.Contains(body, []byte("\r\n")) {
		op.line = "\r\n"
	}
	next, msg, err := op.object(body, keys)
	return splice(live, start, start+len(body), string(next)), msg, err
}

func keyPath(key string) ([]string, error) {
	pointer := strings.HasPrefix(key, "/")
	keys := strings.Split(key, ".")
	if pointer {
		keys = strings.Split(key[1:], "/")
	}
	for i, k := range keys {
		if !utf8.ValidString(k) || (!pointer && k == "") || hasMarker(k) {
			return nil, errors.New("invalid key path")
		}
		if pointer {
			for j := 0; j < len(k); j++ {
				if k[j] == '~' && (j+1 == len(k) || k[j+1] != '0' && k[j+1] != '1') {
					return nil, errors.New("invalid JSON pointer escape")
				}
			}
			keys[i] = strings.ReplaceAll(strings.ReplaceAll(k, "~1", "/"), "~0", "~")
		}
	}
	return keys, nil
}
